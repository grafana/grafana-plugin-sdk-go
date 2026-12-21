package cuekind

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"cuelang.org/go/cue"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck"
)

// PluginConfig returns the process configuration schema for one plugin.
// The value is absent when the plugin declares no configuration.
func (p *Parser) PluginConfig(selector string) cue.Value {
	return p.root.LookupPath(cue.MakePath(cue.Str(selector), cue.Str("config")))
}

// PluginManifestParser accepts only PluginManifest roots and returns their API declarations.
func (p *Parser) PluginManifestParser() codegen.Parser[codegen.GroupDefinition] {
	return &parser[codegen.GroupDefinition]{parseFunc: func(selectors ...string) ([]codegen.GroupDefinition, error) {
		if len(selectors) == 0 {
			selectors = []string{DefaultManifestSelector}
		}
		var apis []codegen.GroupDefinition
		for _, selector := range selectors {
			document, parsed, err := p.parsePluginManifest(selector)
			if err != nil {
				return nil, err
			}
			// Validate even when manifest file generation is disabled.
			if _, err := renderPluginManifest(document, parsed, true); err != nil {
				return nil, fmt.Errorf("plugin manifest %q: %w", selector, err)
			}
			apis = append(apis, parsed...)
		}
		return apis, nil
	}}
}

// PluginTypesParser reads a plugin root for resource-type generation only.
// It validates the plugin ID but does not assert ownership of the declared groups.
// Its output must not be used to emit a deployable PluginManifest.
func (p *Parser) PluginTypesParser() codegen.Parser[codegen.GroupDefinition] {
	return &parser[codegen.GroupDefinition]{parseFunc: func(selectors ...string) ([]codegen.GroupDefinition, error) {
		if len(selectors) == 0 {
			selectors = []string{DefaultManifestSelector}
		}
		var groups []codegen.GroupDefinition
		for _, selector := range selectors {
			document, apis, err := p.parsePluginManifest(selector)
			if err != nil {
				return nil, err
			}
			id, err := document.LookupPath(cue.MakePath(cue.Str("id"))).String()
			if err != nil {
				return nil, err
			}
			if err := app.ValidatePluginID(id); err != nil {
				return nil, err
			}
			for _, api := range apis {
				props := api.Properties()
				for name, h := range props.Hooks {
					if err := errors.Join(manifestcheck.Scripts(h)...); err != nil {
						return nil, fmt.Errorf("%s/%s: %w", props.FullGroup, name, err)
					}
				}
				for name, rules := range props.Conversions {
					if err := errors.Join(manifestcheck.Scripts(app.KindHooks{Conversions: rules})...); err != nil {
						return nil, fmt.Errorf("%s/%s: %w", props.FullGroup, name, err)
					}
				}
			}
			groups = append(groups, apis...)
		}
		return groups, nil
	}}
}

// PluginManifestJSON generates a versioned PluginManifest containing versioned GroupDefinition documents.
func (p *Parser) PluginManifestJSON(selector string, includeSchemas bool) ([]byte, error) {
	document, apis, err := p.parsePluginManifest(selector)
	if err != nil {
		return nil, err
	}
	return renderPluginManifest(document, apis, includeSchemas)
}

func (p *Parser) parsePluginManifest(selector string) (cue.Value, []codegen.GroupDefinition, error) {
	document := p.root.LookupPath(cue.MakePath(cue.Str(selector)))
	apiMap := document.LookupPath(cue.MakePath(cue.Str("apis")))
	if apiMap.Kind() != cue.StructKind {
		return cue.Value{}, nil, fmt.Errorf("%q must be a PluginManifest root with an apis map keyed by API group", selector)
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
	var apis []codegen.GroupDefinition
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
		// A group can contain versions directly, or an API declaration with
		// versions and group-level options such as embed and preferredVersion.
		versions := value.LookupPath(cue.MakePath(cue.Str("versions")))
		expanded := versions.Exists()
		if !expanded {
			versions = value
		}
		concrete, rewrites, err := splitVersionRewrites(versions)
		if err != nil {
			return cue.Value{}, nil, fmt.Errorf("plugin manifest %q API %q: %w", selector, group, err)
		}
		if expanded {
			value, err = replaceField(value, "versions", concrete)
			if err != nil {
				return cue.Value{}, nil, err
			}
		} else {
			value = value.Context().CompileString("{}").FillPath(cue.MakePath(cue.Str("versions")), concrete)
		}
		if !value.LookupPath(cue.MakePath(cue.Str("appName"))).Exists() {
			name := strings.TrimSuffix(group, ".ext.grafana.app")
			name = strings.TrimSuffix(name, ".grafana.app")
			name = strings.ReplaceAll(name, ".", "-")
			value = value.FillPath(cue.MakePath(cue.Str("appName")), name)
		}
		value = value.FillPath(cue.MakePath(cue.Str("groupOverride")), group)
		api, err := p.parseAPI(value)
		if err != nil {
			return cue.Value{}, nil, fmt.Errorf("plugin manifest %q API %q: %w", selector, group, err)
		}
		api.(*codegen.SimpleManifest).VersionRewrites = rewrites
		apis = append(apis, api)
	}
	// Keep existing short package paths where they are unique. A shared short
	// name uses the full group so distinct APIs do not overwrite each other's types.
	counts := make(map[string]int)
	for _, api := range apis {
		counts[api.Properties().Group]++
	}
	for _, api := range apis {
		if counts[api.Properties().Group] > 1 {
			api.(*codegen.SimpleManifest).Group = api.Properties().FullGroup
		}
	}
	if err := attachHooks(document, apis); err != nil {
		return cue.Value{}, nil, fmt.Errorf("plugin manifest %q hooks: %w", selector, err)
	}
	if err := attachConversions(document, apis); err != nil {
		return cue.Value{}, nil, fmt.Errorf("plugin manifest %q conversions: %w", selector, err)
	}
	return document, apis, nil
}

func renderPluginManifest(document cue.Value, apis []codegen.GroupDefinition, includeSchemas bool) ([]byte, error) {
	apiDocuments := make([]jsontext.Value, 0, len(apis))
	for _, api := range apis {
		// The full group is the identity, even when app names are shared.
		files, err := ManifestGenerator(ManifestGeneratorConfig{
			Extension: "json", FileName: api.Properties().FullGroup + ".json", IncludeSchemas: includeSchemas,
		}).Generate(api)
		if err != nil {
			return nil, err
		}
		apiDocuments = append(apiDocuments, jsontext.Value(files[0].Data))
	}
	apisJSON, err := json.Marshal(apiDocuments)
	if err != nil {
		return nil, err
	}
	roles, err := resolvePluginRoles(document, apiDocuments)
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
	}{"app.grafana.app/v1alpha1", "PluginManifest", spec}
	raw, err := json.Marshal(envelope, jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	if _, err := plugin.ReadPluginManifest(bytes.NewReader(raw), plugin.WithStrictScripts(manifestcheck.Scripts)); err != nil {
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
		case "config", "conversions", "hooks":
			// Settings generate Go config. Conversion rules live on the groups.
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
