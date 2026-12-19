package testapp

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	sdkapi "github.com/grafana/grafana-plugin-sdk-go/v3/api"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/manifestdata"
)

func TestEmbeddedPluginManifest(t *testing.T) {
	config := newConfig(t)
	require.Equal(t, "testapp-app", config.Manifest.ID)
	require.True(t, config.Manifest.Server)
	var targets []string
	for _, runnable := range config.Manifest.Runnables {
		targets = append(targets, runnable.Target)
		require.NotEmpty(t, runnable.Description)
	}
	require.ElementsMatch(t, []string{"watcher", "reconciler"}, targets)
	require.NoError(t, config.Manifest.Validate())
	require.Len(t, config.Runnables, len(config.Manifest.Runnables))
	for i, runner := range config.Runnables {
		require.Equal(t, config.Manifest.Runnables[i].Target, runner.Target())
	}
	require.Len(t, config.Manifest.APIs, 3)
	groups := make(map[string]bool)
	for _, got := range config.Manifest.APIs {
		groups[got.Group] = true
	}
	require.Equal(t, map[string]bool{
		"testapp-app":                        true,
		"testapp.ext.grafana.app":            true,
		"testapp-app.datasource.grafana.app": true,
	}, groups)
}

// TestLegacyPluginManifest demonstrates explicitly configuring the same runner
// with a manifest converted from a legacy app plugin.json.
func TestLegacyPluginManifest(t *testing.T) {
	config := newConfig(t)
	legacy, err := os.ReadFile("testdata/plugin.json")
	require.NoError(t, err)
	manifest, err := plugin.DeriveManifestFromPluginJSON(bytes.NewReader(legacy))
	require.NoError(t, err)
	require.NoError(t, plugin.ValidatePluginJSON(manifest, bytes.NewReader(legacy)))
	manifest.Runnables = config.Manifest.Runnables
	config.Manifest = manifest
	require.NoError(t, config.Manifest.Validate())
	require.Len(t, config.Runnables, len(config.Manifest.Runnables))
	for i, runner := range config.Runnables {
		require.Equal(t, config.Manifest.Runnables[i].Target, runner.Target())
	}
	require.Equal(t, "testapp-app", config.Manifest.APIs[0].Group)
	require.Equal(t, "Settings", config.Manifest.APIs[0].Versions[0].Kinds[0].Kind)
	require.Equal(t, "app", config.Manifest.APIs[0].Versions[0].Kinds[0].Resource)
	require.Equal(t, "dashboards:read", config.Manifest.Permissions[0].Action)
}

func TestLocalPluginManifest(t *testing.T) {
	local := manifestdata.LocalPluginManifest()
	require.NoError(t, local.Validate())
	disk, err := plugin.LoadPluginManifest("../plugin.api.json")
	require.NoError(t, err)
	localJSON, err := json.Marshal(local)
	require.NoError(t, err)
	diskJSON, err := json.Marshal(disk)
	require.NoError(t, err)
	require.JSONEq(t, string(diskJSON), string(localJSON))
	var extension int
	for i, api := range local.APIs {
		if api.Group == "testapp.ext.grafana.app" {
			extension = i
		}
	}
	require.Equal(t, "v1alpha1", local.APIs[extension].Versions[0].Rewrite)
	var imported bool
	for _, version := range local.APIs[extension].Versions {
		if version.Name == "v1alpha1" {
			schema, ok := version.OpenAPI.Components.Schemas["hello"]
			require.True(t, ok)
			require.Equal(t, []string{"lastRun"}, schema.Required)
			require.ElementsMatch(t, []string{"string"}, schema.Properties["lastRun"].Type)
			imported = true
		}
	}
	require.True(t, imported)

	require.False(t, local.APIs[extension].Versions[0].Served)
	local.APIs[extension].Versions[0].Rewrite = "changed"
	local.Runnables[0].Description = "changed"
	local.APIs[extension].Roles = map[string]sdkapi.ManifestRole{"changed": {}}
	for i := range local.APIs[extension].Versions {
		version := &local.APIs[extension].Versions[i]
		for _, path := range version.OpenAPI.Paths {
			if path.Get != nil {
				path.Get.Summary = "changed"
			}
		}
		for j := range version.Kinds {
			kind := &version.Kinds[j]
			if kind.Schema != nil {
				kind.Schema.AsOpenAPI3SchemasMap()["changed"] = true
			}
		}
	}

	again := manifestdata.LocalPluginManifest()
	require.Equal(t, "v1alpha1", again.APIs[extension].Versions[0].Rewrite)
	againJSON, err := json.Marshal(again)
	require.NoError(t, err)
	require.JSONEq(t, string(diskJSON), string(againJSON))
}

// Consumers such as search indexers can read capabilities without the full kind schema.
func TestKindCapabilities(t *testing.T) {
	manifest := manifestdata.LocalPluginManifest()
	var kinds int
	for _, group := range manifest.APIs {
		for _, version := range group.Versions {
			for _, kind := range version.Kinds {
				kinds++
				view := kind.Capabilities()
				require.Equal(t, kind.SelectableFields, view.SelectableFields)
				require.Equal(t, kind.SearchFields, view.SearchFields)
				require.Equal(t, kind.Search, view.Search)
				require.Equal(t, kind.Storage, view.Storage)
				require.Equal(t, kind.Embed, view.Embed)
				require.Equal(t, kind.Extensions, view.Extensions)
			}
		}
	}
	require.Positive(t, kinds)
}
