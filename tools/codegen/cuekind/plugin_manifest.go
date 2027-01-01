package cuekind

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"cuelang.org/go/cue"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/jennies"
	pluginapi "github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck"
)

// PluginConfig returns the process configuration schema for one plugin.
// The value is absent when the plugin declares no configuration.
func (p *Parser) PluginConfig(selector string) cue.Value {
	return p.root.LookupPath(cue.MakePath(cue.Str(selector), cue.Str("config")))
}

// ParsePlugin validates the plugin and returns its groups and versioned JSON together.
func (p *Parser) ParsePlugin(includeSchemas bool) ([]*codegen.GroupDefinition, []byte, error) {
	document, apis, err := p.parsePluginManifest(DefaultManifestSelector)
	if err != nil {
		return nil, nil, err
	}
	raw, err := renderPluginManifest(document, apis, includeSchemas)
	if err != nil {
		return nil, nil, fmt.Errorf("plugin manifest %q: %w", DefaultManifestSelector, err)
	}
	return apis, raw, nil
}

// ParseTypes reads the plugin's API groups for type generation without requiring
// a deployable manifest. A supplied plugin ID must still be valid.
func (p *Parser) ParseTypes() ([]*codegen.GroupDefinition, error) {
	_, apis, err := p.parsePluginManifest(DefaultManifestSelector)
	if err != nil {
		return nil, err
	}
	// Check the source before unification adds the required manifest fields.
	if value := p.root.LookupPath(cue.MakePath(cue.Str(DefaultManifestSelector), cue.Str("id"))); value.Exists() {
		id, err := value.String()
		if err != nil {
			return nil, err
		}
		if err := sdkmanifest.ValidatePluginID(id); err != nil {
			return nil, err
		}
	}
	for _, api := range apis {
		// Validate group hooks and conversion coverage without emitting schemas.
		if _, err := jennies.BuildGroupDefinition(api, false); err != nil {
			return nil, err
		}
	}
	return apis, nil
}

// ParseCoreApp reads the API groups of a core app. It has no plugin manifest to hold the other
// properties of the plugin root, so they are errors.
func (p *Parser) ParseCoreApp() ([]*codegen.GroupDefinition, error) {
	fields, err := p.root.LookupPath(cue.MakePath(cue.Str(DefaultManifestSelector))).Fields()
	if err != nil {
		return nil, err
	}
	var extra []string
	for fields.Next() {
		if name := fields.Selector().Unquoted(); name != "apis" {
			extra = append(extra, name)
		}
	}
	if len(extra) > 0 {
		return nil, fmt.Errorf("%s declares %s, which only plugins have: remove them, or codegen.coreApp", DefaultManifestSelector, strings.Join(extra, ", "))
	}
	return p.ParseTypes()
}

// ParseGroups reads the plugin's API groups as Go generation names them, without validating
// hooks or conversion coverage. The migrate command uses it to find the packages that
// generation will write before the plugin's declarations are complete.
func (p *Parser) ParseGroups() ([]*codegen.GroupDefinition, error) {
	_, apis, err := p.parsePluginManifest(DefaultManifestSelector)
	return apis, err
}

// PluginManifestJSON generates a versioned PluginManifest with inline API groups.
func (p *Parser) PluginManifestJSON(selector string, includeSchemas bool) ([]byte, error) {
	document, apis, err := p.parsePluginManifest(selector)
	if err != nil {
		return nil, err
	}
	return renderPluginManifest(document, apis, includeSchemas)
}

func (p *Parser) parsePluginManifest(selector string) (cue.Value, []*codegen.GroupDefinition, error) {
	document := p.root.LookupPath(cue.MakePath(cue.Str(selector)))
	apiMap := document.LookupPath(cue.MakePath(cue.Str("apis")))
	if apiMap.Kind() != cue.StructKind {
		return cue.Value{}, nil, fmt.Errorf("%q must be a PluginManifest root with an apis map keyed by API group", selector)
	}
	if document.LookupPath(cue.MakePath(cue.Str("conversions"))).Exists() {
		return cue.Value{}, nil, fmt.Errorf("move plugin.conversions to plugin.apis.<group>.kinds.<Kind>.hooks.conversions")
	}
	document = document.Unify(p.pluginManifestDef)
	if err := document.Err(); err != nil {
		return cue.Value{}, nil, err
	}
	iter, err := apiMap.Fields()
	if err != nil {
		return cue.Value{}, nil, fmt.Errorf("plugin manifest %q APIs: %w", selector, err)
	}
	var groups []string
	for iter.Next() {
		groups = append(groups, iter.Selector().Unquoted())
	}
	slices.Sort(groups)
	var apis []*codegen.GroupDefinition
	for _, group := range groups {
		if problems := validation.IsDNS1123Subdomain(group); len(problems) > 0 {
			return cue.Value{}, nil, fmt.Errorf("invalid API group %q: %s", group, strings.Join(problems, "; "))
		}
		value := apiMap.LookupPath(cue.MakePath(cue.Str(group)))
		for _, field := range []string{"roles", "roleBindings", "extraPermissions"} {
			if value.LookupPath(cue.MakePath(cue.Str(field))).Exists() {
				return cue.Value{}, nil, fmt.Errorf("API %q: move %s to the plugin root", group, field)
			}
		}
		versions := value.LookupPath(cue.MakePath(cue.Str("versions")))
		if versions.Kind() != cue.StructKind {
			return cue.Value{}, nil, fmt.Errorf("API %q requires a versions map", group)
		}
		concrete, rewrites, err := splitVersionRewrites(versions)
		if err != nil {
			return cue.Value{}, nil, fmt.Errorf("plugin manifest %q API %q: %w", selector, group, err)
		}
		value, err = replaceVersions(value, concrete)
		if err != nil {
			return cue.Value{}, nil, err
		}
		value = value.FillPath(cue.ParsePath("group"), group)
		api, err := p.parseAPI(value)
		if err != nil {
			return cue.Value{}, nil, fmt.Errorf("plugin manifest %q API %q: %w", selector, group, err)
		}
		api.PluginID, _ = document.LookupPath(cue.ParsePath("id")).String()
		api.VersionRewrites = rewrites
		apis = append(apis, api)
	}
	// Keep existing short package paths where they are unique. A shared short
	// name uses the full group so distinct APIs do not overwrite each other's types.
	counts := make(map[string]int)
	for _, api := range apis {
		counts[api.Group]++
	}
	for _, api := range apis {
		if counts[api.Group] > 1 {
			api.Group = api.FullGroup
		}
	}
	return document, apis, nil
}

func renderPluginManifest(document cue.Value, apis []*codegen.GroupDefinition, includeSchemas bool) ([]byte, error) {
	groups := make([]sdkmanifest.GroupDefinition, 0, len(apis))
	specs := make([]pluginapi.PluginManifestGroupDefinition, 0, len(apis))
	for _, api := range apis {
		group, err := jennies.BuildGroupDefinition(api, includeSchemas)
		if err != nil {
			return nil, err
		}
		spec, err := pluginapi.GroupDefinitionFromManifest(*group)
		if err != nil {
			return nil, err
		}
		groups = append(groups, *group)
		specs = append(specs, *spec)
	}
	apisJSON, err := jsonEncoder(specs)
	if err != nil {
		return nil, err
	}
	roles, err := resolvePluginRoles(document, groups)
	if err != nil {
		return nil, err
	}
	access, err := resolvePluginAccess(document)
	if err != nil {
		return nil, err
	}
	spec, err := pluginSpecJSON(document, apisJSON, access, roles)
	if err != nil {
		return nil, err
	}
	envelope := struct {
		APIVersion string         `json:"apiVersion"`
		Kind       string         `json:"kind"`
		Spec       jsontext.Value `json:"spec"`
	}{pluginapi.GroupVersion.String(), "PluginManifest", spec}
	raw, err := json.Marshal(envelope, jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	if _, err := manifestio.Read(bytes.NewReader(raw), manifestio.WithStrictScripts(manifestcheck.Scripts)); err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// pluginSpecJSON preserves CUE field order, replacing API declarations with their
// generated documents because those declarations contain non-concrete CUE types.
func pluginSpecJSON(value cue.Value, apis, access, roles jsontext.Value) (jsontext.Value, error) {
	fields, err := value.Fields()
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	encoder := jsontext.NewEncoder(&output)
	if err := encoder.WriteToken(jsontext.BeginObject); err != nil {
		return nil, err
	}
	wroteRoles := false
	for fields.Next() {
		name := fields.Selector().Unquoted()
		var raw jsontext.Value
		switch name {
		case "config":
			// Settings generate Go config.
			continue
		case "apis":
			raw = apis
		case "access":
			raw = access
		case "roles":
			raw = roles
			wroteRoles = true
		default:
			raw, err = fields.Value().MarshalJSON()
			if err != nil {
				return nil, err
			}
		}
		if err := encoder.WriteToken(jsontext.String(name)); err != nil {
			return nil, err
		}
		if err := encoder.WriteValue(raw); err != nil {
			return nil, err
		}
	}
	if !wroteRoles && string(roles) != "{}" {
		if err := encoder.WriteToken(jsontext.String("roles")); err != nil {
			return nil, err
		}
		if err := encoder.WriteValue(roles); err != nil {
			return nil, err
		}
	}
	if err := encoder.WriteToken(jsontext.EndObject); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}
