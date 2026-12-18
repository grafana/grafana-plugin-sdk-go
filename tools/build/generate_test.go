package build

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGenerateArgs(t *testing.T) {
	dir := t.TempDir()
	kinds, src := filepath.Join(dir, "kinds"), filepath.Join(dir, "src")
	require.NoError(t, os.MkdirAll(kinds, 0o750))
	require.NoError(t, os.MkdirAll(src, 0o750))

	_, err := generateArgs(Config{KindsPath: filepath.Join(dir, "missing")})
	require.ErrorContains(t, err, "no kinds directory")

	// A data source: no plugin.api.json.
	require.NoError(t, os.WriteFile(filepath.Join(src, "plugin.json"), []byte(`{"id":"example-datasource","type":"datasource"}`), 0o600))
	args, err := generateArgs(Config{KindsPath: kinds, PluginJSONPath: src})
	require.NoError(t, err)
	require.Equal(t, []string{"run", cliPackage, "generate", "--source", kinds}, args)

	// An app: generate also updates its plugin.api.json.
	require.NoError(t, os.WriteFile(filepath.Join(src, "plugin.json"), []byte(`{"id":"example-app","type":"app"}`), 0o600))
	args, err = generateArgs(Config{KindsPath: kinds, PluginJSONPath: src})
	require.NoError(t, err)
	require.Equal(t, []string{"run", cliPackage, "generate", "--source", kinds, "--plugin-dir", src}, args)
}
