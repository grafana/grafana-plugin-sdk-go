package v1alpha1

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKindNamespacedRequired(t *testing.T) {
	for _, raw := range []string{`{}`, `{"namespaced":null}`, `{"namespaced":"true"}`, `{"namespaced":true,"scope":"Cluster"}`} {
		var kind KindDefinition
		require.Error(t, json.Unmarshal([]byte(raw), &kind), raw)
	}
	for _, value := range []bool{true, false} {
		kind := KindDefinition{Namespaced: value}
		raw, err := json.Marshal(kind)
		require.NoError(t, err)
		require.Contains(t, string(raw), `"namespaced":`)
		var loaded KindDefinition
		require.NoError(t, json.Unmarshal(raw, &loaded))
		require.Equal(t, value, loaded.Namespaced)
	}
}

func TestVersionKindRejectsSharedProperties(t *testing.T) {
	for _, key := range []string{"kind", "plural", "resource", "namespaced", "userReadable", "folderScoped", "admission", "fixedNames", "namingStrategy", "conversions"} {
		var version ManifestVersionKind
		require.ErrorContains(t, json.Unmarshal([]byte(`{"`+key+`":null}`), &version), key)
	}
}

func TestLegacyKindDefinitionsMustMatch(t *testing.T) {
	var spec Spec
	raw := `{"versions":[
 {"name":"v1","kinds":[{"kind":"Widget","namespaced":true,"fixedNames":["current"]}]},
 {"name":"v2","kinds":[{"kind":"Widget","namespaced":true,"fixedNames":["other"]}]}
 ]}`
	require.ErrorContains(t, json.Unmarshal([]byte(raw), &spec), "shared properties differ")
}
