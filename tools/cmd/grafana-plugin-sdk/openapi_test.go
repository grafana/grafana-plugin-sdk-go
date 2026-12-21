package main

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAPICommand(t *testing.T) {
	manifest := filepath.Join("..", "..", "..", "testapp", "pkg", "plugin.api.json")
	t.Run("reject standalone AppManifest", func(t *testing.T) {
		cmd := newOpenAPICmd()
		cmd.SetArgs([]string{filepath.Join("testdata", "appmanifest", "testapp.json"), "--api-version", "v1"})
		require.ErrorContains(t, cmd.Execute(), "PluginManifest")
	})
	t.Run("stdout", func(t *testing.T) {
		cmd := newOpenAPICmd()
		var out, logs bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&logs)
		cmd.SetArgs([]string{manifest, "--group", "testapp-app", "--api-version", "v1", "--grafana-version", "13.4.0-local"})
		require.NoError(t, cmd.Execute())
		var doc map[string]any
		require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
		require.Equal(t, "13.4.0-local", doc["info"].(map[string]any)["version"])
		require.NotEmpty(t, doc["paths"])
		require.Empty(t, logs.String())
	})
	t.Run("all versions and deterministic output", func(t *testing.T) {
		output := t.TempDir()
		before := map[string][]byte{}
		for iteration := range 2 {
			cmd := newOpenAPICmd()
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			cmd.SetArgs([]string{manifest, "--group", "testapp-app", "-o", output})
			require.NoError(t, cmd.Execute())
			for _, version := range []string{"v1", "v1alpha1"} {
				raw, err := os.ReadFile(filepath.Join(output, "testapp-app-"+version+".json")) // #nosec G304 -- fixed names in the test output directory
				require.NoError(t, err)
				if iteration == 0 {
					before[version] = raw
				} else {
					require.Equal(t, before[version], raw)
				}
			}
		}
		entries, err := os.ReadDir(output)
		require.NoError(t, err)
		require.Len(t, entries, 2)
		for _, version := range []string{"v1", "v1alpha1"} {
			require.FileExists(t, filepath.Join(output, "testapp-app-"+version+".json"))
		}
	})
	t.Run("plugin metadata", func(t *testing.T) {
		dir := t.TempDir()
		raw, err := os.ReadFile(manifest) // #nosec G304 -- fixed repository fixture
		require.NoError(t, err)
		path := filepath.Join(dir, "manifest.json")
		require.NoError(t, os.WriteFile(path, raw, 0600)) // #nosec G703 -- copy the fixed fixture to t.TempDir
		require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"plugin-id","info":{"description":"My plugin","version":"1.2.3","build":{"time":123}}}`), 0600))
		cmd := newOpenAPICmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs([]string{path, "--group", "testapp-app", "--api-version", "v1"})
		require.NoError(t, cmd.Execute())
		var doc map[string]any
		require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
		info := doc["info"].(map[string]any)
		require.Equal(t, "My plugin", info["description"])
		require.Equal(t, map[string]any{"id": "testapp-app", "version": "1.2.3", "build": float64(123)}, info["x-grafana-plugin"])
	})
	for _, args := range [][]string{
		{manifest}, {manifest, "--group", "testapp-app", "-o", "file.json"}, {manifest, "--group", "testapp-app", "--api-version", "missing"},
	} {
		t.Run("invalid arguments", func(t *testing.T) {
			cmd := newOpenAPICmd()
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&bytes.Buffer{})
			cmd.SetArgs(args)
			require.Error(t, cmd.Execute())
			require.Empty(t, out.String())
		})
	}
}

func TestOpenAPIAppSettings(t *testing.T) {
	// Exercise the CUE-generated test-app manifest through the public command.
	manifest := filepath.Join("..", "..", "..", "testapp", "pkg", "plugin.api.json")
	cmd := newOpenAPICmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{manifest, "--group", "testapp-app", "--api-version", "v1"})
	require.NoError(t, cmd.Execute())
	var doc struct {
		Paths      map[string]any `json:"paths"`
		Components struct {
			Schemas map[string]jsontext.Value `json:"schemas"`
		} `json:"components"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
	root := "/apis/testapp-app/v1/namespaces/{namespace}"
	require.Contains(t, doc.Paths, root+"/app/instance")
	require.Contains(t, doc.Paths, root+"/app/instance/health")
	require.Contains(t, doc.Paths, root+"/app/instance/proxy/something")
	require.Contains(t, doc.Paths, root+"/app/instance/resources/test/{path}")
	require.NotContains(t, out.String(), "x-grafana-proxy")
	manifestJSON, err := os.ReadFile(manifest) // #nosec G304 -- fixed generated test-app manifest
	require.NoError(t, err)
	require.Contains(t, string(manifestJSON), "x-grafana-proxy")
	require.Contains(t, string(manifestJSON), "{{.JsonData.endpoint}}/status")
	require.Contains(t, string(manifestJSON), "{{.SecureJsonData.apiToken}}")
	require.Contains(t, out.String(), `"apiToken"`)
	require.NotContains(t, out.String(), "{{.SecureJsonData.apiToken}}")
	require.Contains(t, doc.Paths, root+"/widgets/{name}")
	require.NotContains(t, doc.Paths, root+"/app/{name}")
	// CUE codegen can extract spec into a referenced component.
	settings := doc.Components.Schemas["SettingsSpec"]
	var ref struct {
		Ref string `json:"$ref"`
	}
	require.NoError(t, json.Unmarshal(settings, &ref))
	if ref.Ref != "" {
		settings = doc.Components.Schemas[strings.TrimPrefix(ref.Ref, "#/components/schemas/")]
	}
	require.Contains(t, string(settings), `"endpoint"`)
	require.Contains(t, string(settings), `"retries"`)
}

func TestOpenAPIPluginGroupSelection(t *testing.T) {
	raw, err := os.ReadFile("../../../testapp/pkg/plugin.api.json")
	require.NoError(t, err)
	_, _, err = readOpenAPIManifest(raw, "")
	require.ErrorContains(t, err, "--group")
	_, _, err = readOpenAPIManifest(raw, "missing")
	require.ErrorContains(t, err, "no API group")
	data, id, err := readOpenAPIManifest(raw, "testapp-app.datasource.grafana.app")
	require.NoError(t, err)
	require.Equal(t, "testapp-app", id)
	require.Equal(t, "testapp-app.datasource.grafana.app", data.Group)
}
