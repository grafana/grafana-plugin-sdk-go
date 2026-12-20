package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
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

func TestManifestCommandImportsAppSDKOutput(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"custom-app","type":"app"}`), 0600))
	source := filepath.Join("testdata", "appmanifest", "app-sdk-generated.json")
	original, err := os.ReadFile(source) // #nosec G304 -- fixed repository fixture.
	require.NoError(t, err)
	run := func(update bool) {
		t.Helper()
		cmd := newManifestCmd()
		args := []string{"--plugin-dir", dir, "--app-manifest", source}
		if update {
			args = append(args, "--update")
		}
		cmd.SetArgs(args)
		require.NoError(t, cmd.Execute())
	}
	run(false)
	target := filepath.Join(dir, "plugin.api.json")
	manifest, err := plugin.LoadPluginManifest(target)
	require.NoError(t, err)
	require.Len(t, manifest.APIs, 2) // Derived settings and the imported API.
	api := manifest.APIs[1]
	require.Equal(t, "customapp.ext.grafana.app", api.Group)
	require.NotEmpty(t, api.Versions)
	require.Contains(t, api.Versions[0].Kinds, "CustomKind")
	require.Equal(t, true, api.Kinds["CustomKind"].Namespaced)
	require.NotNil(t, api.Versions[0].Kinds["CustomKind"].Schema)
	before, err := os.ReadFile(target) // #nosec G304 -- fixed file in t.TempDir.
	require.NoError(t, err)
	run(false)
	after, err := os.ReadFile(target) // #nosec G304 -- fixed file in t.TempDir.
	require.NoError(t, err)
	require.Equal(t, before, after)
	run(true)
	updated, err := plugin.LoadPluginManifest(target)
	require.NoError(t, err)
	require.Len(t, updated.APIs, 2)
	preserved, err := os.ReadFile(source) // #nosec G304 -- fixed repository fixture.
	require.NoError(t, err)
	require.Equal(t, original, preserved)
}

func TestManifestCommandRejectsLegacyRoleRoutesAtomically(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"test-app","type":"app"}`), 0600))
	cmd := newManifestCmd()
	cmd.SetArgs([]string{"--plugin-dir", dir, "--app-manifest", filepath.Join("testdata", "appmanifest", "app-sdk-role-routes.json")})
	require.ErrorContains(t, cmd.Execute(), "declare route authz requirements and matching role kind permissions")
	require.NoFileExists(t, filepath.Join(dir, "plugin.api.json"))
}
