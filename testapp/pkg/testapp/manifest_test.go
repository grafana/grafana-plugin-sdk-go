package testapp

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"

	appv1alpha2 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/appmanifest/v1alpha2"
)

func TestEmbeddedPluginManifest(t *testing.T) {
	config := newConfig(t)
	require.Equal(t, Name, config.Manifest.ID)
	require.True(t, config.Manifest.Server)
	require.Equal(t, []plugin.ManifestRunnable{{Target: tickerName, Description: "Log and count a tick every 30 seconds."}}, config.Manifest.Runnables)
	require.NoError(t, config.Manifest.Validate())
	require.Len(t, config.Manifest.APIs, 1)
	raw, err := os.ReadFile("../apis/definitions/testapp-manifest.json")
	require.NoError(t, err)
	var document appv1alpha2.AppManifest
	require.NoError(t, json.Unmarshal(raw, &document))
	want, err := document.Spec.ToManifestData()
	require.NoError(t, err)
	got := config.Manifest.APIs[0]
	require.Equal(t, want.Group, got.Group)
	require.Equal(t, "testapp.ext.grafana.app", got.Group)
	require.Len(t, got.Versions, len(want.Versions))
	for i, version := range want.Versions {
		require.Equal(t, version.Name, got.Versions[i].Name)
		// Generated manifests include both representations; the loader keeps
		// the authoritative OpenAPI paths and clears deprecated declarations.
		if len(version.OpenAPI.Paths) == 0 {
			require.Empty(t, version.Routes) //nolint:staticcheck // Versions without routes need no normalization.
			for _, kind := range version.Kinds {
				require.Empty(t, kind.Routes)
			}
		}
		version.Routes = app.ManifestVersionRoutes{} //nolint:staticcheck // Expected loader normalization.
		for j := range version.Kinds {
			version.Kinds[j].Routes = nil
		}
		expected, err := json.Marshal(version)
		require.NoError(t, err)
		actual, err := json.Marshal(got.Versions[i])
		require.NoError(t, err)
		require.JSONEq(t, string(expected), string(actual))
	}
}

// TestLegacyPluginManifest demonstrates explicitly configuring the same runner
// with a manifest converted from a legacy app plugin.json.
func TestLegacyPluginManifest(t *testing.T) {
	config := newConfig(t)
	legacy, err := os.ReadFile("testdata/plugin.json")
	require.NoError(t, err)
	manifest, err := plugin.DeriveManifestFromPluginJSON(bytes.NewReader(legacy))
	require.NoError(t, err)
	require.NoError(t, manifest.ValidatePluginJSON(bytes.NewReader(legacy)))
	manifest.Runnables = config.Manifest.Runnables
	config.Manifest = manifest
	require.NoError(t, config.Manifest.Validate())
	require.Equal(t, "testapp-app", config.Manifest.APIs[0].Group)
	require.Equal(t, "Settings", config.Manifest.APIs[0].Versions[0].Kinds[0].Kind)
	require.Equal(t, "app", config.Manifest.APIs[0].Versions[0].Kinds[0].Resource)
	require.Equal(t, "dashboards:read", config.Manifest.Permissions[0].Action)
}
