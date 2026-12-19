package app

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestManifestVersionRewrite(t *testing.T) {
	valid := APIDefinition{
		AppName: "sample", Group: "sample.ext.grafana.app", PreferredVersion: "v1",
		Versions: []ManifestVersion{{Name: "v0", Rewrite: "v1"}, {Name: "v1", Served: true}},
	}
	require.NoError(t, valid.Validate())
	raw, err := json.Marshal(valid.Versions[0])
	require.NoError(t, err)
	require.JSONEq(t, `{"name":"v0","rewrite":"v1"}`, string(raw))
	for _, change := range []func(*APIDefinition){
		func(m *APIDefinition) { m.Versions[0].Rewrite = "missing" },
		func(m *APIDefinition) { m.Versions[0].Rewrite = "v0" },
		func(m *APIDefinition) { m.Versions[1].Rewrite = "v0" },
		func(m *APIDefinition) { m.Versions[0].Served = true },
		func(m *APIDefinition) { m.PreferredVersion = "v0" },
	} {
		m := valid
		m.Versions = append([]ManifestVersion(nil), valid.Versions...)
		change(&m)
		require.Error(t, m.Validate())
	}
}
