package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDiscoverySchemas(t *testing.T) {
	t.Chdir("../../../..")
	dir := t.TempDir()
	require.NoError(t, generateDiscovery(dir))
	want, err := fs.ReadFile(os.DirFS(dir), outputFile)
	require.NoError(t, err)
	got, err := os.ReadFile(filepath.Join(outputDir, outputFile))
	require.NoError(t, err)
	require.Equal(t, string(want), string(got), "run mage kinds to regenerate the discovery schemas")
}

func TestManifestSchemas(t *testing.T) {
	t.Chdir("../../../..")
	want, err := manifestSchemas()
	require.NoError(t, err)
	got, err := os.ReadFile(manifestFile)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got), "run mage kinds to regenerate the manifest schemas")
}
