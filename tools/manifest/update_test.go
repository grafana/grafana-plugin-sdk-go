package manifest

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

func appManifest(group, version string) []byte {
	return []byte(`{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"extra","group":"` + group + `","versions":[{"name":"` + version + `","served":true,"kinds":[]}]}}`)
}

func readManifest(t *testing.T, dir string) (sdkapp.PluginManifest, []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "plugin.api.json")) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	m, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
	require.NoError(t, err)
	return m, raw
}

func groupVersions(m sdkapp.PluginManifest) map[string]string {
	out := map[string]string{}
	for _, api := range m.APIs {
		out[api.Group] = api.Versions[0].Name
	}
	return out
}

func TestUpdateCreatesMissingFile(t *testing.T) {
	dir := setupPlugin(t)
	extra := filepath.Join(dir, "app-sdk-manifest.json")
	require.NoError(t, os.WriteFile(extra, appManifest("extra.ext.grafana.app", "v1"), 0600))
	require.NoError(t, Update(dir, extra))
	m, raw := readManifest(t, dir)
	require.Equal(t, map[string]string{"example-app": "v0alpha1", "extra.ext.grafana.app": "v1"}, groupVersions(m))
	require.Contains(t, string(raw), "9007199254740993")
}

func TestUpdateReplacesTheSameGroupAndKeepsTheRest(t *testing.T) {
	dir := setupPlugin(t)
	extra := filepath.Join(dir, "app-sdk-manifest.json")
	require.NoError(t, os.WriteFile(extra, appManifest("extra.ext.grafana.app", "v1"), 0600))
	require.NoError(t, Ensure(dir, extra))
	path := filepath.Join(dir, "plugin.api.json")
	// Declarations that only the file has, such as a runnable, are kept.
	raw, err := os.ReadFile(path) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	raw = bytes.Replace(raw, []byte(`"server": true`), []byte(`"server": true, "runnable": [{"target": "sync", "description": "Sync"}]`), 1)
	require.NoError(t, os.WriteFile(path, raw, 0600)) // #nosec G703 -- rewrite only the fixture inside t.TempDir.

	other := filepath.Join(dir, "other-manifest.json")
	require.NoError(t, os.WriteFile(extra, appManifest("extra.ext.grafana.app", "v2"), 0600))
	require.NoError(t, os.WriteFile(other, appManifest("other.ext.grafana.app", "v1"), 0600))
	require.NoError(t, Update(dir, extra, other))

	m, updated := readManifest(t, dir)
	require.Equal(t, map[string]string{"example-app": "v0alpha1", "extra.ext.grafana.app": "v2", "other.ext.grafana.app": "v1"}, groupVersions(m))
	require.Equal(t, []sdkapp.Runnable{{Target: "sync", Description: "Sync"}}, m.Runnables)
	require.Contains(t, string(updated), "9007199254740993")
	require.NotContains(t, string(updated), `"kind": "AppManifest"`)
	require.Contains(t, string(updated), `"kind": "GroupDefinition"`)

	// Nothing changed: the file is not rewritten.
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.NoError(t, Update(dir, extra, other))
	after, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, info.ModTime(), after.ModTime())
}

func TestUpdateRejectsAndKeepsTheFile(t *testing.T) {
	for name, api := range map[string][]byte{
		"a group the plugin does not own": appManifest("extra.grafana.app", "v1"),
		"YAML":                            []byte("kind: AppManifest\nspec:\n  group: extra.ext.grafana.app\n"),
		"not an AppManifest":              []byte(`{"kind":"PluginManifest","spec":{}}`),
	} {
		t.Run(name, func(t *testing.T) {
			dir := setupPlugin(t)
			require.NoError(t, Ensure(dir))
			_, original := readManifest(t, dir)
			extra := filepath.Join(dir, "app-sdk-manifest.json")
			require.NoError(t, os.WriteFile(extra, api, 0600))
			require.Error(t, Update(dir, extra))
			_, after := readManifest(t, dir)
			require.Equal(t, original, after)
			matches, err := filepath.Glob(filepath.Join(dir, ".plugin-api-*"))
			require.NoError(t, err)
			require.Empty(t, matches)
		})
	}
}
