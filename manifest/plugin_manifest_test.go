package manifest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// testSettingsKind is the minimal Settings kind an app plugin declares in its own group.
func testSettingsKind() VersionedKindDefinition {
	return VersionedKindDefinition{
		Health: &Health{Endpoint: new(true)},
	}
}

// testSettingsAPI returns the group named group with the Settings kind.
func testSettingsAPI(group string) GroupDefinition {
	return GroupDefinition{Kinds: map[string]KindDefinition{"Settings": {Versions: map[string]VersionedKindDefinition{"v0alpha1": testSettingsKind()}, Resource: "app"}}, Group: group, Versions: []VersionDefinition{{
		Name: "v0alpha1", Served: true,
	}}}
}

// testPluginManifest returns a manifest for id that is valid when id is: an app plugin
// declares its Settings kind, a datasource plugin declares no APIs.
func testPluginManifest(id string) PluginManifest {
	m := PluginManifest{ID: id}
	if strings.HasSuffix(id, "-app") {
		m.APIs = []GroupDefinition{testSettingsAPI(id)}
	}
	return m
}

func TestAppPluginRequiresSettings(t *testing.T) {
	const id = "example-app"
	missing := `app plugin "example-app" must declare the Settings kind (resource app, namespaced) in group "example-app"`
	for _, tc := range []struct {
		name     string
		manifest func() PluginManifest
		want     string
	}{
		{"valid", func() PluginManifest { return testPluginManifest(id) }, ""},
		{"valid with other groups", func() PluginManifest {
			m := testPluginManifest(id)
			m.APIs = append(m.APIs, GroupDefinition{Group: "example.ext.grafana.app"})
			return m
		}, ""},
		{"valid in a later version", func() PluginManifest {
			m := testPluginManifest(id)
			m.APIs[0].Versions = append([]VersionDefinition{{Name: "v0", Served: true}}, m.APIs[0].Versions...)
			return m
		}, ""},
		{"no APIs", func() PluginManifest { return PluginManifest{ID: id} }, missing},
		{"own group without settings", func() PluginManifest {
			return PluginManifest{ID: id, APIs: []GroupDefinition{{Group: id, Kinds: map[string]KindDefinition{"Widget": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "widgets"}}, Versions: []VersionDefinition{{Name: "v1", Served: true}}}}}
		}, missing},
		{"settings in another group", func() PluginManifest {
			return PluginManifest{ID: id, APIs: []GroupDefinition{testSettingsAPI("example.ext.grafana.app")}}
		}, missing},
		{"settings in the datasource group", func() PluginManifest {
			return PluginManifest{ID: id, APIs: []GroupDefinition{testSettingsAPI(id + ".datasource.grafana.app")}}
		}, missing},
		{"cluster-scoped settings", func() PluginManifest {
			m := testPluginManifest(id)
			d := m.APIs[0].Kinds["Settings"]
			d.ClusterScoped = &ClusterScopedKind{}
			m.APIs[0].Kinds["Settings"] = d
			return m
		}, missing},
		{"settings with another resource", func() PluginManifest {
			m := testPluginManifest(id)
			d := m.APIs[0].Kinds["Settings"]
			d.Resource = "settings"
			m.APIs[0].Kinds["Settings"] = d
			return m
		}, missing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.manifest().Validate()
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tc.want)
		})
	}
}

func TestDatasourcePluginDoesNotRequireSettings(t *testing.T) {
	require.NoError(t, PluginManifest{ID: "example-datasource"}.Validate())
	require.NoError(t, PluginManifest{ID: "example-datasource", APIs: []GroupDefinition{{Group: "example-datasource.datasource.grafana.app"}}}.Validate())
}

func TestPluginGroups(t *testing.T) {
	const id = "example-app"
	for group, ok := range map[string]bool{
		"example.ext.grafana.app": true,
		// Groups that apps already deployed with app-sdk keep.
		"example.ext.grafana.com":            true,
		"example-app.datasource.grafana.app": true,
		"ext.grafana.com":                    false,
		"example.grafana.com":                false,
		"example.ext.grafana.net":            false,
	} {
		t.Run(group, func(t *testing.T) {
			m := testPluginManifest(id)
			m.APIs = append(m.APIs, GroupDefinition{Group: group})
			err := m.Validate()
			if ok {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "must match plugin ID")
			}
		})
	}
}

func TestStoredGroupLength(t *testing.T) {
	// 128 characters: a label of 63, a label of 48, and .ext.grafana.app.
	longest := strings.Repeat("a", 63) + "." + strings.Repeat("a", 48) + ".ext.grafana.app"
	tooLong := strings.Repeat("a", 63) + "." + strings.Repeat("a", 49) + ".ext.grafana.app"
	widgets := map[string]KindDefinition{"Widget": {Resource: "widgets", Versions: map[string]VersionedKindDefinition{"v1": {}}}}
	for _, tc := range []struct {
		name  string
		api   GroupDefinition
		error string
	}{
		{"longest group with kinds", GroupDefinition{Group: longest, Kinds: widgets, Versions: []VersionDefinition{{Name: "v1"}}}, ""},
		{"long group without kinds", GroupDefinition{Group: strings.Repeat("a.", 60) + tooLong}, ""},
		{"group with kinds too long", GroupDefinition{Group: tooLong, Kinds: widgets, Versions: []VersionDefinition{{Name: "v1"}}},
			"has kinds and is longer than 128 characters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := testPluginManifest("example-app")
			m.APIs = append(m.APIs, tc.api)
			err := m.Validate()
			if tc.error == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.error)
			}
		})
	}
}
