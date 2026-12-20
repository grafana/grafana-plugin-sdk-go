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

// settingsGroupJSON returns the native group named by the plugin ID, with the Settings kind that
// every app plugin declares.
func settingsGroupJSON() string {
	return `{"apiVersion":"app.grafana.app/v1alpha1","kind":"GroupDefinition","spec":{"group":"example-app","versions":[{"name":"v1","served":true,"kinds":[{"kind":"Settings","plural":"Settings","resource":"app","namespaced":true,"health":{"endpoint":true},"schemas":{"Settings":{"type":"object"}}}]}]}}`
}

func pluginManifestJSON(apis ...string) []byte {
	for i := range apis {
		apis[i] = strings.ReplaceAll(strings.ReplaceAll(apis[i], "AppManifest", "GroupDefinition"), "apps.grafana.app/v1alpha2", "app.grafana.app/v1alpha1")
	}
	return []byte(`{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-app","server":true,"apis":[` + strings.Join(apis, ",") + `]}}`)
}

func TestWriteAppSDKManifest(t *testing.T) {
	pluginDir := t.TempDir()
	target := filepath.Join(pluginDir, appSDKManifestFile)
	read := func() string {
		raw, err := os.ReadFile(target) // #nosec G304 -- path is inside t.TempDir.
		require.NoError(t, err)
		return string(raw)
	}

	// A native GroupDefinition must be translated back to the temporary app-sdk format. The
	// settings group is left out: Grafana reads an app's settings from plugin.json.
	settings := settingsGroupJSON()
	require.NoError(t, writeAppSDKManifest(pluginDir, pluginManifestJSON(settings, appManifestJSON("example.ext.grafana.app", "v1"))))
	written := read()
	assert.Equal(t, "example.ext.grafana.app", appManifestGroup([]byte(written)))
	assert.True(t, strings.HasPrefix(written, "{\n  \"apiVersion\": \"apps.grafana.app/v1alpha2\","), written)
	assert.True(t, strings.HasSuffix(written, "}\n"), written)

	// Replaced by a newer AppManifest of the same group.
	require.NoError(t, writeAppSDKManifest(pluginDir, pluginManifestJSON(settingsGroupJSON(), appManifestJSON("example.ext.grafana.app", "v2"))))
	assert.Contains(t, read(), `"name": "v2"`)

	// Another group's file is kept.
	other := appManifestJSON("other.ext.grafana.app", "v1")
	require.NoError(t, os.WriteFile(target, []byte(other), 0o600))
	require.ErrorContains(t, writeAppSDKManifest(pluginDir, pluginManifestJSON(settingsGroupJSON(), appManifestJSON("example.ext.grafana.app", "v1"))), "other.ext.grafana.app")
	assert.Equal(t, other, read())

	// Nothing to write: only the settings group, no APIs, or several, since the file holds one
	// AppManifest. Only a datasource plugin may declare no APIs.
	require.NoError(t, writeAppSDKManifest(pluginDir, pluginManifestJSON(settingsGroupJSON())))
	noAPIs := strings.Replace(string(pluginManifestJSON()), `"id":"example-app"`, `"id":"example-datasource"`, 1)
	require.NoError(t, writeAppSDKManifest(pluginDir, []byte(noAPIs)))
	require.NoError(t, writeAppSDKManifest(pluginDir, pluginManifestJSON(settingsGroupJSON(),
		appManifestJSON("example.ext.grafana.app", "v1"), appManifestJSON("more.ext.grafana.app", "v1"))))
	assert.Equal(t, other, read())

	// A plugin.api.json that does not parse is an error.
	require.Error(t, writeAppSDKManifest(pluginDir, []byte(`{`)))
}

func TestWriteAppSDKManifestKeepsCustomRoutes(t *testing.T) {
	const paths = `"openapi":{"paths":{"/ping":{"get":{"operationId":"getPing"}}}},`
	settings := strings.Replace(settingsGroupJSON(), `"kinds":`, paths+`"kinds":`, 1)
	datasource := strings.Replace(appManifestJSON("example-datasource", "v1"), `"kinds":`, paths+`"kinds":`, 1)
	for _, manifest := range [][]byte{
		pluginManifestJSON(settings),
		[]byte(strings.ReplaceAll(string(pluginManifestJSON(datasource)), "example-app", "example-datasource")),
	} {
		dir := t.TempDir()
		require.NoError(t, writeAppSDKManifest(dir, manifest))
		data, err := os.ReadFile(filepath.Join(dir, appSDKManifestFile)) // #nosec G304 -- file in t.TempDir()
		require.NoError(t, err)
		require.Contains(t, string(data), "getPing")
	}
}

// The resources routes of a backend, declared as one GET operation that answers every method,
// are the settings group's defaults: the group is left out.
func TestWriteAppSDKManifestSkipsAnyMethodResources(t *testing.T) {
	const op = `{"operationId":"%s","x-grafana-any-method":true,"responses":{"default":{"description":"ok"}}}`
	paths := `"openapi":{"paths":{` +
		`"/namespaces/{namespace}/app/{name}/resources":{"get":` + strings.Replace(op, "%s", "resourcesGet", 1) + `},` +
		`"/namespaces/{namespace}/app/{name}/resources/{path:*}":{"get":` + strings.Replace(op, "%s", "resourcesGetPath", 1) + `}}},`
	settings := strings.Replace(settingsGroupJSON(), `"kinds":`, paths+`"kinds":`, 1)
	dir := t.TempDir()
	require.NoError(t, writeAppSDKManifest(dir, pluginManifestJSON(settings, appManifestJSON("example.ext.grafana.app", "v1"))))
	data, err := os.ReadFile(filepath.Join(dir, appSDKManifestFile)) // #nosec G304 -- file in t.TempDir()
	require.NoError(t, err)
	assert.Equal(t, "example.ext.grafana.app", appManifestGroup(data))
}
