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
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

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
		// A group can contain versions directly, or an API declaration with
		// versions and group-level options such as roles and preferredVersion.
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
	spec, err := pluginSpecJSON(document, apisJSON)
	if err != nil {
		return nil, err
	}
	envelope := struct {
		APIVersion string         `json:"apiVersion"`
		Kind       string         `json:"kind"`
		Spec       jsontext.Value `json:"spec"`
	}{"api.grafana.app/v1alpha1", "PluginManifest", spec}
	raw, err := json.Marshal(envelope, jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	if _, err := plugin.ReadPluginManifest(bytes.NewReader(raw)); err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// pluginSpecJSON preserves CUE field order, replacing API declarations with their
// generated documents because those declarations contain non-concrete CUE types.
func pluginSpecJSON(value cue.Value, apis jsontext.Value) (jsontext.Value, error) {
	fields, err := value.Fields()
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	encoder := jsontext.NewEncoder(&output)
	if err := encoder.WriteToken(jsontext.BeginObject); err != nil {
		return nil, err
	}
	for fields.Next() {
		name := fields.Selector().Unquoted()
		raw := apis
		if name != "apis" {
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
	if err := encoder.WriteToken(jsontext.EndObject); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}
