package manifest

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestManifestVersionRewrite(t *testing.T) {
	valid := GroupDefinition{
		Group: "sample.ext.grafana.app", PreferredVersion: "v1",
		Versions: []VersionDefinition{{Name: "v0", Rewrite: "v1"}, {Name: "v1", Served: true}},
	}
	require.NoError(t, valid.Validate())
	for _, change := range []func(*GroupDefinition){
		func(m *GroupDefinition) { m.Versions[0].Rewrite = "missing" },
		func(m *GroupDefinition) { m.Versions[0].Rewrite = "v0" },
		func(m *GroupDefinition) { m.Versions[1].Rewrite = "v0" },
		func(m *GroupDefinition) { m.Versions[0].Served = true },
		func(m *GroupDefinition) { m.PreferredVersion = "v0" },
	} {
		m := valid
		m.Versions = append([]VersionDefinition(nil), valid.Versions...)
		change(&m)
		require.Error(t, m.Validate())
	}
}

func TestVersionNames(t *testing.T) {
	for _, name := range []string{"v0", "v1", "v10", "v0alpha1", "v2beta10"} {
		group := GroupDefinition{Versions: []VersionDefinition{{Name: name, Served: true}}}
		require.NoError(t, group.Validate(), name)
	}
	for _, name := range []string{"v00", "v01", "v01alpha1", "v1alpha01", "v1beta00"} {
		group := GroupDefinition{Versions: []VersionDefinition{{Name: name, Served: true}}}
		require.ErrorContains(t, group.Validate(), "invalid API version", name)
	}
	group := GroupDefinition{Versions: []VersionDefinition{{Name: "v1"}}, PreferredVersion: "v1"}
	require.ErrorContains(t, group.Validate(), "must be served")
}
