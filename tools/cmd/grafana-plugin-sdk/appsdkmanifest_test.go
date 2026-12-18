package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func appManifestJSON(group, version string) string {
	return `{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"example","group":"` + group + `","versions":[{"name":"` + version + `","served":true,"kinds":[]}]}}`
}

func pluginManifestJSON(apis ...string) []byte {
	return []byte(`{"apiVersion":"plugins.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-app","server":true,"apis":[` + strings.Join(apis, ",") + `]}}`)
}

func TestWriteAppSDKManifest(t *testing.T) {
	pluginDir := t.TempDir()
	target := filepath.Join(pluginDir, appSDKManifestFile)
	read := func() string {
		raw, err := os.ReadFile(target) // #nosec G304 -- path is inside t.TempDir.
		require.NoError(t, err)
		return string(raw)
	}

	// Created from the plugin's one API, indented like plugin.api.json.
	require.NoError(t, writeAppSDKManifest(pluginDir, pluginManifestJSON(appManifestJSON("example.ext.grafana.app", "v1"))))
	written := read()
	assert.Equal(t, "example.ext.grafana.app", appManifestGroup([]byte(written)))
	assert.True(t, strings.HasPrefix(written, "{\n  \"apiVersion\": \"apps.grafana.app/v1alpha2\","), written)
	assert.True(t, strings.HasSuffix(written, "}\n"), written)

	// Replaced by a newer AppManifest of the same group.
	require.NoError(t, writeAppSDKManifest(pluginDir, pluginManifestJSON(appManifestJSON("example.ext.grafana.app", "v2"))))
	assert.Contains(t, read(), `"name": "v2"`)

	// Another group's file is kept.
	other := appManifestJSON("other.ext.grafana.app", "v1")
	require.NoError(t, os.WriteFile(target, []byte(other), 0o600))
	require.ErrorContains(t, writeAppSDKManifest(pluginDir, pluginManifestJSON(appManifestJSON("example.ext.grafana.app", "v1"))), "other.ext.grafana.app")
	assert.Equal(t, other, read())

	// Nothing to write: no APIs, or several, since the file holds one AppManifest.
	require.NoError(t, writeAppSDKManifest(pluginDir, pluginManifestJSON()))
	require.NoError(t, writeAppSDKManifest(pluginDir, pluginManifestJSON(appManifestJSON("example.ext.grafana.app", "v1"), appManifestJSON("second.ext.grafana.app", "v1"))))
	assert.Equal(t, other, read())

	// A plugin.api.json that does not parse is an error.
	require.Error(t, writeAppSDKManifest(pluginDir, []byte(`{`)))
}
