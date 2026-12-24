package manifest

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCheckRegistration(t *testing.T) {
	group := func(name string, kinds ...string) GroupDefinition {
		g := GroupDefinition{Group: name, Kinds: map[string]KindDefinition{}, Versions: []VersionDefinition{{Name: "v1", Served: true}}}
		for _, kind := range kinds {
			g.Kinds[kind] = KindDefinition{Versions: map[string]VersionedKindDefinition{"v1": {}}}
		}
		return g
	}
	g := group("example.grafana.app", "Widget", "StatusReport")
	require.NoError(t, g.CheckRegistration())

	g = group("example.grafana.app", "Status", "WatchEvent", "Widget", "WidgetList")
	err := g.CheckRegistration()
	require.ErrorContains(t, err, "kind Status: Grafana's API server registers a type named Status in every group")
	require.ErrorContains(t, err, "kind WatchEvent: Grafana's API server registers")
	require.ErrorContains(t, err, "kind Widget: its list type WidgetList is also a kind")

	// The list type collides with a kind of another version, in Grafana's internal version.
	g = group("example.grafana.app", "Widget")
	g.Versions = append(g.Versions, VersionDefinition{Name: "v2", Served: true})
	g.Kinds["WidgetList"] = KindDefinition{Versions: map[string]VersionedKindDefinition{"v2": {}}}
	require.ErrorContains(t, g.CheckRegistration(), "its list type WidgetList is also a kind")

	settings := func(name string) GroupDefinition {
		g := group(name, "Settings")
		k := g.Kinds["Settings"]
		k.Resource = "app"
		g.Kinds["Settings"] = k
		return g
	}
	g = settings("example-app")
	require.NoError(t, g.CheckRegistration(), "the plugin's own Settings")
	for _, name := range []string{"example.ext.grafana.app", "example-app.datasource.grafana.app"} {
		g = settings(name)
		require.ErrorContains(t, g.CheckRegistration(), "resource app is the plugin's Settings", name)
	}
}
