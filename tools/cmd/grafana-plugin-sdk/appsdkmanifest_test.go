package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func appSDKManifest(group, version string) []byte {
	return []byte(`{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"example","group":"` + group + `","versions":[{"name":"` + version + `","served":true,"kinds":[]}]}}`)
}

func TestWriteAppSDKManifest(t *testing.T) {
	dir := t.TempDir()
	pluginDir := filepath.Join(dir, "src")
	require.NoError(t, os.MkdirAll(pluginDir, 0o750))
	target := filepath.Join(pluginDir, appSDKManifestFile)
	api := filepath.Join(dir, "definitions", "example-manifest.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(api), 0o750))
	require.NoError(t, os.WriteFile(api, appSDKManifest("example.ext.grafana.app", "v1"), 0o600))

	// Created from the generated AppManifest.
	require.NoError(t, writeAppSDKManifest(pluginDir, []string{api}))
	raw, err := os.ReadFile(target) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	assert.Equal(t, appSDKManifest("example.ext.grafana.app", "v1"), raw)

	// Replaced by a newer AppManifest of the same group.
	require.NoError(t, os.WriteFile(api, appSDKManifest("example.ext.grafana.app", "v2"), 0o600))
	require.NoError(t, writeAppSDKManifest(pluginDir, []string{api}))
	raw, err = os.ReadFile(target) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	assert.Equal(t, appSDKManifest("example.ext.grafana.app", "v2"), raw)

	// Another group's file is kept.
	require.NoError(t, os.WriteFile(target, appSDKManifest("other.ext.grafana.app", "v1"), 0o600))
	require.ErrorContains(t, writeAppSDKManifest(pluginDir, []string{api}), "other.ext.grafana.app")
	raw, err = os.ReadFile(target) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	assert.Equal(t, appSDKManifest("other.ext.grafana.app", "v1"), raw)

	// Nothing to do: the config writes the file itself, or the run generated several AppManifests.
	require.NoError(t, writeAppSDKManifest(pluginDir, []string{target}))
	require.NoError(t, writeAppSDKManifest(pluginDir, []string{api, filepath.Join(dir, "definitions", "second-manifest.json")}))
	raw, err = os.ReadFile(target) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	assert.Equal(t, appSDKManifest("other.ext.grafana.app", "v1"), raw)
}
