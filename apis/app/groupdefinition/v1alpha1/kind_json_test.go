package v1alpha1

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKindNamespacedRequired(t *testing.T) {
	for _, raw := range []string{`{}`, `{"namespaced":null}`, `{"namespaced":"true"}`, `{"namespaced":true,"scope":"Cluster"}`} {
		var kind ManifestVersionKind
		require.Error(t, json.Unmarshal([]byte(raw), &kind), raw)
	}
	for _, value := range []bool{true, false} {
		kind := ManifestVersionKind{Kind: "Widget", Namespaced: value}
		raw, err := json.Marshal(kind)
		require.NoError(t, err)
		require.Contains(t, string(raw), `"namespaced":`)
		var loaded ManifestVersionKind
		require.NoError(t, json.Unmarshal(raw, &loaded))
		require.Equal(t, value, loaded.Namespaced)
	}
}
