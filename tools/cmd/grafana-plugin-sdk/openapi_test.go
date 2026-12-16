package main

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAPICommand(t *testing.T) {
	manifest := filepath.Join("..", "..", "..", "openapi", "testdata", "served", "testapp-manifest.json")
	t.Run("stdout", func(t *testing.T) {
		cmd := newOpenAPICmd()
		var out, logs bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&logs)
		cmd.SetArgs([]string{manifest, "--api-version", "v1", "--grafana-version", "13.4.0-local"})
		require.NoError(t, cmd.Execute())
		expected, err := os.ReadFile(filepath.Join(filepath.Dir(manifest), "testapp-v1.json"))
		require.NoError(t, err)
		require.JSONEq(t, string(expected), out.String())
		require.Empty(t, logs.String())
	})
	t.Run("all versions and deterministic output", func(t *testing.T) {
		output := t.TempDir()
		before := map[string][]byte{}
		for iteration := range 2 {
			cmd := newOpenAPICmd()
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			cmd.SetArgs([]string{manifest, "-o", output})
			require.NoError(t, cmd.Execute())
			for _, version := range []string{"v1", "v1alpha1"} {
				raw, err := os.ReadFile(filepath.Join(output, "testapp.grafana.app-"+version+".json")) // #nosec G304 -- fixed names in the test output directory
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
			require.FileExists(t, filepath.Join(output, "testapp.grafana.app-"+version+".json"))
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
		cmd.SetArgs([]string{path, "--api-version", "v1"})
		require.NoError(t, cmd.Execute())
		var doc map[string]any
		require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
		info := doc["info"].(map[string]any)
		require.Equal(t, "My plugin", info["description"])
		require.Equal(t, map[string]any{"id": "plugin-id", "version": "1.2.3", "build": float64(123)}, info["x-grafana-plugin"])
	})
	for _, args := range [][]string{
		{manifest}, {manifest, "-o", "file.json"}, {manifest, "--api-version", "missing"},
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
