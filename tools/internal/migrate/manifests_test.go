package migrate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/manifest"
	"github.com/stretchr/testify/require"
)

func TestManifestMigrationFinding(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src")
	require.NoError(t, os.Mkdir(dir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"example-bookmark-app","type":"app"}`), 0600))
	raw, err := os.ReadFile("../appmanifest/testdata/bookmark.json")
	require.NoError(t, err)
	legacy := filepath.Join(dir, "app-sdk-manifest.json")
	require.NoError(t, os.WriteFile(legacy, raw, 0600)) // #nosec G703 -- fixed filename inside t.TempDir.

	finding := checkPluginManifest(root, "src/plugin.json", appSDK.guide)
	require.Contains(t, finding.Note, "can produce 2 API groups")
	require.Contains(t, finding.Note, `grafana-plugin-sdk manifest --plugin-dir "src" --app-manifest "src/app-sdk-manifest.json"`)
	require.NoFileExists(t, filepath.Join(dir, "plugin.api.json"))

	// The advertised command's implementation must produce a valid native file.
	require.NoError(t, manifest.Ensure(dir, legacy))
	finding = checkPluginManifest(root, "src/plugin.json", appSDK.guide)
	require.Contains(t, finding.Note, "already exists and is compatible")

	// Never recommend falling back to legacy declarations for invalid native JSON.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.api.json"), []byte(`{}`), 0600))
	finding = checkPluginManifest(root, "src/plugin.json", appSDK.guide)
	require.Contains(t, finding.Note, "existing src/plugin.api.json")
	require.Contains(t, finding.Note, "will not be replaced")
	require.NotContains(t, finding.Note, "Run `")
}

func TestManifestMigrationReportsUnsupportedPolicy(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "plugin.json"), []byte(`{"id":"test-app","type":"app"}`), 0600))
	raw := `{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"test-app","group":"example.ext.grafana.app","versions":[],"roles":{"reader":{"title":"Reader","description":"Read","routes":["getHello"]}}}}`
	require.NoError(t, os.WriteFile(filepath.Join(root, "app-sdk-manifest.json"), []byte(raw), 0600))
	project, err := scanProject(root, appSDK.guide)
	require.NoError(t, err)
	require.Len(t, project.findings, 1)
	require.Contains(t, project.findings[0].Note, `legacy role "reader" uses routes`)
	require.Contains(t, project.findings[0].Note, "declare route authz requirements")
	require.NoFileExists(t, filepath.Join(root, "plugin.api.json"))
}

func TestRemovedManifestFileName(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "config.cue"), []byte("package kinds\nconfig: definitions: {\nmanifestFileName: \"app-sdk-manifest.json\"\n}\n"), 0600))
	project, err := scanProject(root, appSDK.guide)
	require.NoError(t, err)
	require.Len(t, project.findings, 1)
	require.Equal(t, "`manifestFileName` in the codegen config", project.findings[0].Name)
	require.Contains(t, project.findings[0].Note, "pluginManifestPath")
}
