package v1alpha1

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKindScope(t *testing.T) {
	for _, raw := range []string{`{"namespaced":true}`, `{"userReadable":true}`, `{"scope":"Cluster"}`, `{"clusterScoped":true}`} {
		var kind KindDefinition
		require.Error(t, json.Unmarshal([]byte(raw), &kind), raw)
	}
	for _, scope := range []*ClusterScopedKind{nil, {}, {UserReadable: true}} {
		kind := KindDefinition{ClusterScoped: scope}
		raw, err := json.Marshal(kind)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "namespaced")
		var loaded KindDefinition
		require.NoError(t, json.Unmarshal(raw, &loaded))
		require.Equal(t, scope, loaded.ClusterScoped)
	}
}

func TestVersionKindRejectsSharedProperties(t *testing.T) {
	for _, key := range []string{"kind", "plural", "resource", "namespaced", "clusterScoped", "userReadable", "folderScoped", "admission", "fixedNames", "namingStrategy", "conversions", "capabilities", "search", "storage", "extensions", "provisioning", "ui"} {
		var version VersionedKindDefinition
		require.ErrorContains(t, json.Unmarshal([]byte(`{"`+key+`":null}`), &version), key)
	}
}

func TestRejectVersionKinds(t *testing.T) {
	var spec GroupDefinition
	raw := `{"versions":[
 {"name":"v1","kinds":[{"kind":"Widget","namespaced":true,"fixedNames":["current"]}]},
 {"name":"v2","kinds":[{"kind":"Widget","namespaced":true,"fixedNames":["other"]}]}
 ]}`
	require.ErrorContains(t, json.Unmarshal([]byte(raw), &spec), "kinds")
}
