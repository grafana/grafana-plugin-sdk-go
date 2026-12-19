package manifest

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

const legacyJSON = `{"id":"example-app","type":"app","name":"Example","backend":true,"routes":[{"path":"upstream/*","url":"https://example.com","body":{"number":9007199254740993}}]}`

func setupPlugin(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(legacyJSON), 0600))
	return dir
}

func TestEnsureCreatesAndPreserves(t *testing.T) {
	dir := setupPlugin(t)
	extra := filepath.Join(dir, "app-sdk-manifest.json")
	api := []byte(`{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"extra","group":"extra.ext.grafana.app","versions":[{"name":"v1","served":true,"kinds":[]}]}}`)
	require.NoError(t, os.WriteFile(extra, api, 0600))
	require.NoError(t, Ensure(dir, extra))
	path := filepath.Join(dir, "plugin.api.json")
	original, err := os.ReadFile(path) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	require.Contains(t, string(original), "9007199254740993")
	m, err := plugin.ReadPluginManifest(bytes.NewReader(original))
	require.NoError(t, err)
	require.True(t, m.Server)
	require.Len(t, m.APIs, 2)
	require.NoError(t, plugin.ValidatePluginJSON(m, strings.NewReader(legacyJSON)))
	// Extra inputs must not be read or merged once the modern file exists.
	require.NoError(t, Ensure(dir, "missing-app-manifest.json"))
	after, err := os.ReadFile(path) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	require.Equal(t, original, after)
	old, err := os.ReadFile(extra) // #nosec G304 -- path is inside t.TempDir.
	require.NoError(t, err)
	require.Equal(t, api, old)
}

func TestEnsureRejectsExistingInvalidOrIncompatible(t *testing.T) {
	for _, mode := range []string{"invalid", "incompatible"} {
		t.Run(mode, func(t *testing.T) {
			dir := setupPlugin(t)
			path := filepath.Join(dir, "plugin.api.json")
			original := []byte("invalid JSON")
			if mode == "incompatible" {
				require.NoError(t, Ensure(dir))
				raw, err := os.ReadFile(path) // #nosec G304 -- path is inside t.TempDir.
				require.NoError(t, err)
				original = bytes.ReplaceAll(raw, []byte("https://example.com"), []byte("https://other.example.com"))
			}
			require.NoError(t, os.WriteFile(path, original, 0600)) // #nosec G703 -- rewrite only the fixture inside t.TempDir.
			require.Error(t, Ensure(dir))
			after, err := os.ReadFile(path) // #nosec G304 -- path is inside t.TempDir.
			require.NoError(t, err)
			require.Equal(t, original, after)
		})
	}
}

func TestEnsureNoPartialOutput(t *testing.T) {
	dir := setupPlugin(t)
	require.Error(t, Ensure(dir, "missing.json"))
	_, err := os.Lstat(filepath.Join(dir, "plugin.api.json"))
	require.ErrorIs(t, err, os.ErrNotExist)
	matches, err := filepath.Glob(filepath.Join(dir, ".plugin-api-*"))
	require.NoError(t, err)
	require.Empty(t, matches)
}

func TestEnsureConcurrent(t *testing.T) {
	dir := setupPlugin(t)
	var wg sync.WaitGroup
	errors := make(chan error, 4)
	for range 4 {
		wg.Go(func() { errors <- Ensure(dir) })
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		require.NoError(t, err)
	}
	_, err := plugin.LoadPluginManifest(filepath.Join(dir, "plugin.api.json"))
	require.NoError(t, err)
}
