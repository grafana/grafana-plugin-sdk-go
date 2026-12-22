package v1alpha1

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func TestKindScope(t *testing.T) {
	for _, scope := range []*PluginManifestClusterScopedKind{nil, {}, {UserReadable: true}} {
		kind := PluginManifestKindDefinition{ClusterScoped: scope}
		raw, err := json.Marshal(kind)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "namespaced")
		var loaded PluginManifestKindDefinition
		require.NoError(t, json.Unmarshal(raw, &loaded))
		require.Equal(t, scope, loaded.ClusterScoped)
	}
}

func TestWireDecodingUsesCallerOptions(t *testing.T) {
	raw := []byte(`{"resource":"widgets","extra":true}`)
	var kind PluginManifestKindDefinition
	require.NoError(t, json.Unmarshal(raw, &kind))
	require.Equal(t, "widgets", kind.Resource)
	require.ErrorContains(t, json.Unmarshal(raw, &kind, json.RejectUnknownMembers(true)), "extra")
}

func TestGroupConversionDefaultsKindSchemas(t *testing.T) {
	group := PluginManifestGroupDefinition{
		Group:    "example.ext.grafana.app",
		Versions: []PluginManifestVersionDefinition{{Name: "v1"}},
		Kinds: map[string]PluginManifestKindDefinition{
			"Widget": {Resource: "widgets", Plural: "Widgets", Versions: map[string]PluginManifestVersionedKindDefinition{"v1": {}}},
		},
	}
	converted, err := group.ToGroupDefinition()
	require.NoError(t, err)
	require.Nil(t, converted.Kinds["Widget"].Versions["v1"].Schema)
}

func TestGroupConversionKeepsDeclaredSchemas(t *testing.T) {
	declared := manifest.RawSchema{"Widget": map[string]any{"type": "object", "properties": map[string]any{
		"spec":   map[string]any{"type": "object", "additionalProperties": true},
		"status": map[string]any{"type": "object", "additionalProperties": true},
	}}}
	group := manifest.GroupDefinition{
		Group:    "example.ext.grafana.app",
		Versions: []manifest.VersionDefinition{{Name: "v1"}, {Name: "v2"}},
		Kinds: map[string]manifest.KindDefinition{"Widget": {Resource: "widgets", Plural: "Widgets", Versions: map[string]manifest.VersionedKindDefinition{
			"v1": {Schema: manifest.DefaultSchema("Widget")},
			"v2": {Schema: &declared},
		}}},
	}
	wire, err := GroupDefinitionFromManifest(group)
	require.NoError(t, err)
	require.Nil(t, wire.Kinds["Widget"].Versions["v1"].Schemas)
	require.Equal(t, PluginManifestRawSchema(declared), *wire.Kinds["Widget"].Versions["v2"].Schemas)
	back, err := wire.ToGroupDefinition()
	require.NoError(t, err)
	require.Nil(t, back.Kinds["Widget"].Versions["v1"].Schema)
	require.Equal(t, &declared, back.Kinds["Widget"].Versions["v2"].Schema)
}

func TestGroupConversionChecksKindSchemaShape(t *testing.T) {
	group := PluginManifestGroupDefinition{
		Group:    "example.ext.grafana.app",
		Versions: []PluginManifestVersionDefinition{{Name: "v1"}},
		Kinds: map[string]PluginManifestKindDefinition{"Widget": {Resource: "widgets", Plural: "Widgets", Versions: map[string]PluginManifestVersionedKindDefinition{
			"v1": {Schemas: &PluginManifestRawSchema{"Widget": map[string]any{"type": "object", "properties": map[string]any{"status": map[string]any{}}}}},
		}}},
	}
	_, err := group.ToGroupDefinition()
	require.ErrorContains(t, err, `schema "Widget" must have a spec property`)
}
