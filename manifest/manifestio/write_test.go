package manifestio

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func TestWriteOmitsDefaultSchemas(t *testing.T) {
	open := map[string]any{"type": "object", "additionalProperties": true}
	schema := func(kind string, schemas map[string]any) *manifest.RawSchema {
		s, err := manifest.RawSchemaFromMap(schemas, kind)
		require.NoError(t, err)
		return s
	}
	declared := schema("Declared", map[string]any{"Declared": map[string]any{
		"type": "object", "required": []any{"spec"},
		"properties": map[string]any{"spec": map[string]any{
			"type": "object", "properties": map[string]any{"title": map[string]any{"type": "string"}},
		}},
	}})
	versions := map[string]*manifest.RawSchema{
		"Plain":  nil,
		"Empty":  schema("Empty", map[string]any{}),
		"Pasted": schema("Pasted", map[string]any{"Pasted": map[string]any{"type": "object", "properties": map[string]any{"spec": open}}}),
		// As the generator writes it: kube-openapi values, and the spec in its own schema.
		"Generated": schema("Generated", map[string]any{
			"Generated": spec.Schema{SchemaProps: spec.SchemaProps{
				Required:   []string{"spec"},
				Properties: map[string]spec.Schema{"spec": {SchemaProps: spec.SchemaProps{Ref: spec.MustCreateRef("#/components/schemas/spec")}}},
			}},
			"spec": spec.Schema{SchemaProps: spec.SchemaProps{Type: []string{"object"}, AdditionalProperties: &spec.SchemaOrBool{Allows: true}}},
		}),
		"Declared": declared,
	}
	kinds := map[string]manifest.KindDefinition{"Settings": {Versions: map[string]manifest.VersionedKindDefinition{"v1": settingsKind()}, Resource: "app", Plural: "Settings"}}
	for name, s := range versions {
		kinds[name] = manifest.KindDefinition{Resource: strings.ToLower(name) + "s", Plural: name + "s", Versions: map[string]manifest.VersionedKindDefinition{"v1": {Schema: s}}}
	}
	m := manifest.PluginManifest{ID: "sample-app", APIs: []manifest.GroupDefinition{{Group: "sample-app", Kinds: kinds, Versions: []manifest.VersionDefinition{{Name: "v1"}}}}}

	var out bytes.Buffer
	require.NoError(t, Write(&out, m))
	var doc struct {
		Spec struct {
			APIs []struct {
				Kinds map[string]struct {
					Versions map[string]map[string]jsontext.Value `json:"versions"`
				} `json:"kinds"`
			} `json:"apis"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
	written := doc.Spec.APIs[0].Kinds
	for _, name := range []string{"Settings", "Plain", "Empty", "Pasted", "Generated"} {
		require.NotContains(t, written[name].Versions["v1"], "schemas", name)
	}
	require.Contains(t, written["Declared"].Versions["v1"], "schemas")

	loaded, err := Read(bytes.NewReader(out.Bytes()))
	require.NoError(t, err)
	for name := range versions {
		version := loaded.APIs[0].Kinds[name].Versions["v1"]
		if name == "Declared" {
			require.Equal(t, declared, version.Schema)
			continue
		}
		require.Nil(t, version.Schema, name)
		require.Equal(t, manifest.DefaultSchema(name), version.SchemaOrDefault(name), name)
	}

	// Writing what was read writes the same document.
	var again bytes.Buffer
	require.NoError(t, Write(&again, loaded))
	require.Equal(t, out.String(), again.String())
}

func TestWriteRejectsKindSchemaWithoutSpec(t *testing.T) {
	s, err := manifest.RawSchemaFromMap(map[string]any{"Widget": map[string]any{"type": "object"}}, "Widget")
	require.NoError(t, err)
	m := manifest.PluginManifest{ID: "sample-app", APIs: []manifest.GroupDefinition{{Group: "sample-app", Versions: []manifest.VersionDefinition{{Name: "v1"}}, Kinds: map[string]manifest.KindDefinition{
		"Settings": {Versions: map[string]manifest.VersionedKindDefinition{"v1": settingsKind()}, Resource: "app", Plural: "Settings"},
		"Widget":   {Resource: "widgets", Plural: "Widgets", Versions: map[string]manifest.VersionedKindDefinition{"v1": {Schema: s}}},
	}}}}
	var out bytes.Buffer
	require.ErrorContains(t, Write(&out, m), `kind "Widget" version "v1": schema "Widget" must have a spec property`)
	require.Zero(t, out.Len())
}
