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
