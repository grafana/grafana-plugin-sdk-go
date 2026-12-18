package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestManifestCommand(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"example-app","type":"app"}`), 0600))
	cmd := newManifestCmd()
	cmd.SetArgs([]string{"--plugin-dir", dir})
	require.NoError(t, cmd.Execute())
	target := filepath.Join(dir, "plugin.api.json")
	require.FileExists(t, target)
	require.NoError(t, os.WriteFile(target, []byte("{}"), 0600))
	cmd = newManifestCmd()
	cmd.SetArgs([]string{"--plugin-dir", dir})
	require.Error(t, cmd.Execute())
}

func TestManifestCommandUpdate(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"example-app","type":"app"}`), 0600))
	api := filepath.Join(dir, "app-manifest.json")
	require.NoError(t, os.WriteFile(api, []byte(`{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"example","group":"example.ext.grafana.app","versions":[{"name":"v1","served":true,"kinds":[]}]}}`), 0600))
	cmd := newManifestCmd()
	cmd.SetArgs([]string{"--plugin-dir", dir})
	require.NoError(t, cmd.Execute())
	// Without --update, an existing file is only validated.
	cmd = newManifestCmd()
	cmd.SetArgs([]string{"--plugin-dir", dir, "--app-manifest", api})
	require.NoError(t, cmd.Execute())
	raw, err := os.ReadFile(filepath.Join(dir, "plugin.api.json")) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	require.NotContains(t, string(raw), "example.ext.grafana.app")
	cmd = newManifestCmd()
	cmd.SetArgs([]string{"--plugin-dir", dir, "--app-manifest", api, "--update"})
	require.NoError(t, cmd.Execute())
	raw, err = os.ReadFile(filepath.Join(dir, "plugin.api.json")) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	require.Contains(t, string(raw), "example.ext.grafana.app")
}
