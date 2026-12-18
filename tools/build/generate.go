package build

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/magefile/mage/mg"
	"github.com/magefile/mage/sh"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/pluginjson"
)

// cliPackage is the grafana-plugin-sdk command. go run builds it at the version of the tools
// module that the plugin's go.mod requires, so that generated code matches the library.
const cliPackage = "github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk"

const defaultKindsPath = "kinds"

// Generate is the namespace of the code generation targets.
type Generate mg.Namespace

// Manifest generates the code for the plugin's kinds and, for an app plugin, writes their
// AppManifests into plugin.api.json, creating it if missing. It runs
// `grafana-plugin-sdk generate --source kinds --plugin-dir src`. Config.KindsPath and
// Config.PluginJSONPath, set in the before-build callback, select other directories.
// Build.GenerateManifestFile writes a different file, the build's go_plugin_build_manifest.
func (Generate) Manifest() error {
	cfg, err := beforeBuild(Config{})
	if err != nil {
		return err
	}
	args, err := generateArgs(cfg)
	if err != nil {
		return err
	}
	return sh.RunV("go", args...)
}

// generateArgs returns the go command's arguments for Generate.Manifest.
func generateArgs(cfg Config) ([]string, error) {
	kinds := cfg.KindsPath
	if kinds == "" {
		kinds = defaultKindsPath
	}
	if info, err := os.Stat(kinds); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("generate: no kinds directory at %q: set Config.KindsPath", kinds)
	}
	args := []string{"run", cliPackage, "generate", "--source", kinds}
	pluginDir := cfg.PluginJSONPath
	if pluginDir == "" {
		pluginDir = defaultPluginJSONPath
	}
	// plugin.api.json is derived from plugin.json for app plugins only, as in the build targets.
	if kind, err := pluginjson.GetStringValueFromJSON(filepath.Join(pluginDir, "plugin.json"), "type"); err == nil && kind == "app" {
		args = append(args, "--plugin-dir", pluginDir)
	}
	return args, nil
}
