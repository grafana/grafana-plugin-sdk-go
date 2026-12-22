package v1alpha1

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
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
