package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cuelang.org/go/cue/cuecontext"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/config"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
)

// testConfig returns a config equivalent to the `configJson` selector in
// codegen/cuekind/testing/config.cue, with go codegen enabled or disabled.
func testConfig(goEnabled bool) *config.Config {
	return &config.Config{
		Kinds: &config.KindsConfig{Grouping: config.KindGroupingGroup},
		Definitions: &config.DefinitionsConfig{
			GenManifest:     true,
			ManifestSchemas: true,
			Encoding:        "json",
			Path:            "definitions",
		},
		Codegen: &config.CodegenConfig{
			GoEnabled:    goEnabled,
			TsEnabled:    true,
			GoModule:     "codegen-tests",
			GoModGenPath: "pkg/generated",
			GoGenPath:    "pkg/generated",
			TsGenPath:    "plugin/src/generated",
		},
		ManifestSelectors: []string{"customPlugin", "testPlugin"},
	}
}

func testParser(t *testing.T) *cuekind.Parser {
	t.Helper()
	c, err := cuekind.LoadCue(os.DirFS(filepath.Join("..", "..", "codegen", "cuekind", "testing")))
	require.NoError(t, err)
	parser, err := cuekind.NewParser(c, true)
	require.NoError(t, err)
	return parser
}

// TestGenerateKindsCueGoEnabled is the control case: with go codegen on, go files are generated
// alongside the TypeScript and definition files.
func TestGenerateKindsCueGoEnabled(t *testing.T) {
	files, err := generateKindsCue(testParser(t), testConfig(true))
	require.NoError(t, err)

	var goCount, tsCount, defCount int
	for _, f := range files {
		switch filepath.Ext(f.RelativePath) {
		case ".go":
			goCount++
		case ".ts":
			tsCount++
		case ".json":
			defCount++
		}
	}
	assert.Positive(t, goCount, "go files should be generated when goEnabled is true")
	assert.Positive(t, tsCount, "TypeScript files should be generated")
	assert.Positive(t, defCount, "manifest files should be generated")
}

// TestGenerateKindsCueGoDisabled verifies that `codegen: goEnabled: false` suppresses all go
// output, while leaving TypeScript and manifest generation untouched.
func TestGenerateKindsCueGoDisabled(t *testing.T) {
	files, err := generateKindsCue(testParser(t), testConfig(false))
	require.NoError(t, err)

	var tsCount, defCount int
	for _, f := range files {
		assert.NotEqual(t, ".go", filepath.Ext(f.RelativePath),
			"no go files should be generated when goEnabled is false, got %s", f.RelativePath)
		assert.False(t, strings.HasSuffix(f.RelativePath, "_manifest_gen.go"),
			"the go app manifest should not be generated when goEnabled is false")
		switch filepath.Ext(f.RelativePath) {
		case ".ts":
			tsCount++
		case ".json":
			defCount++
		}
	}
	assert.Positive(t, tsCount, "TypeScript files should still be generated when goEnabled is false")
	assert.Positive(t, defCount, "manifest files should still be generated when goEnabled is false")
}

// TestGenerateKindsCueManifestFileNameMultipleSelectors verifies that a fixed manifest filename
// is rejected when more than one manifest would be generated, rather than silently having each
// manifest clobber the previous one.
func TestGenerateKindsCueManifestFileNameMultipleSelectors(t *testing.T) {
	cfg := testConfig(true)
	cfg.Definitions.ManifestFileName = "my-manifest.json" //nolint:staticcheck // Verify migration guidance for the legacy setting.
	require.Len(t, cfg.ManifestSelectors, 2, "this test relies on more than one manifest selector")

	_, err := generateKindsCue(testParser(t), cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "manifestFileName")
}

func TestGenerateRequiresPluginRoot(t *testing.T) {
	for _, output := range []bool{true, false} {
		cfg := testConfig(false)
		cfg.Codegen.TsEnabled = false
		cfg.Definitions.GenManifest = output
		cfg.ManifestSelectors = []string{"testManifest"}
		files, err := generateKindsCue(testParser(t), cfg)
		require.ErrorContains(t, err, "must be a PluginManifest root")
		require.Empty(t, files)
	}
}

func TestGeneratePluginConfig(t *testing.T) {
	c, err := cuekind.LoadCue(os.DirFS("../../../testapp/kinds"))
	require.NoError(t, err)
	cfg, err := config.Load(c, "")
	require.NoError(t, err)
	// Keep this test focused on TypeScript suppression and manifest generation.
	cfg.Codegen.GoEnabled = false
	parser, err := cuekind.NewParser(c, cfg.Codegen.EnableOperatorStatusGeneration)
	require.NoError(t, err)
	files, err := generateKindsCue(parser, cfg)
	require.NoError(t, err)
	require.Len(t, files, 1)
	var found bool
	for _, file := range files {
		require.Equal(t, ".json", filepath.Ext(file.RelativePath))
		if file.RelativePath == cfg.Definitions.PluginManifestPath {
			found = true
			require.Contains(t, string(file.Data), `"target": "watcher"`)
			require.Contains(t, string(file.Data), `"target": "reconciler"`)
			require.NotContains(t, string(file.Data), `"codegen"`)
		}
	}
	require.True(t, found)
}

func TestGeneratePluginManifestOutputCollision(t *testing.T) {
	cfg := testConfig(false)
	cfg.ManifestSelectors = []string{"testPlugin"}
	cfg.Codegen.GoEnabled = true
	cfg.Definitions.PluginManifestPath = filepath.Join(cfg.Codegen.GoGenPath, "manifestdata", "plugin_manifest_gen.go")
	files, err := generateKindsCue(testParser(t), cfg)
	require.ErrorContains(t, err, "conflicts with generated file")
	require.Empty(t, files)
}

func TestGenerateRewriteAndLocalPluginManifest(t *testing.T) {
	c, err := cuekind.LoadCue(os.DirFS("../../../testapp/kinds"))
	require.NoError(t, err)
	cfg, err := config.Load(c, "")
	require.NoError(t, err)
	cfg.Codegen.GoModule = "github.com/grafana/grafana-plugin-sdk-go/v3"
	parser, err := cuekind.NewParser(c, cfg.Codegen.EnableOperatorStatusGeneration)
	require.NoError(t, err)
	for _, genJSON := range []bool{true, false} {
		cfg.Definitions.GenManifest = genJSON
		files, err := generateKindsCue(parser, cfg)
		require.NoError(t, err)
		var found bool
		for _, f := range files {
			require.NotContains(t, filepath.ToSlash(f.RelativePath), "/testapp/v0alpha1/")
			if strings.HasSuffix(f.RelativePath, "/plugin_manifest_gen.go") {
				found = true
				require.Contains(t, string(f.Data), "func LocalPluginManifest() plugin.Manifest")
				require.Contains(t, string(f.Data), "appManifestDataTestappApp.DeepCopy()")
				require.NotContains(t, string(f.Data), "ReadManifest")
				require.NotContains(t, string(f.Data), "localPluginManifestJSON")
			}
		}
		require.True(t, found)
	}
}

func TestGenerateGroupsWithSameShortName(t *testing.T) {
	c, err := cuekind.FromCueValue(cuecontext.New().CompileString(`
 widget: {kind: "Widget", pluralName: "Widgets", scope: "Namespaced", schema: spec: {title: string}}
 plugin: {id: "sample", server: true, apis: {
  "sample": {v1: kinds: [widget]}
  "sample.ext.grafana.app": {v1: kinds: [widget]}
 }}
 `))
	require.NoError(t, err)
	parser, err := cuekind.NewParser(c, true)
	require.NoError(t, err)
	cfg := testConfig(true)
	cfg.ManifestSelectors = []string{"plugin"}
	files, err := generateKindsCue(parser, cfg)
	require.NoError(t, err)
	paths := make(map[string]bool)
	for _, file := range files {
		require.False(t, paths[file.RelativePath], "duplicate output %s", file.RelativePath)
		paths[file.RelativePath] = true
	}
	for _, path := range []string{
		"sample/v1/widget_object_gen.go",
		"sample_ext_grafana_app/v1/widget_object_gen.go",
		"manifestdata/sample_manifest_gen.go",
		"manifestdata/sample.ext.grafana.app_manifest_gen.go",
	} {
		require.True(t, paths[filepath.Join(cfg.Codegen.GoGenPath, path)], "missing %s", path)
	}
	for _, group := range []string{"sample", "sample.ext.grafana.app"} {
		for _, name := range []string{"types.spec.gen.ts", "types.status.gen.ts", "widget_object_gen.ts"} {
			require.True(t, paths[filepath.Join(cfg.Codegen.TsGenPath, group, "widget", "v1", name)], "missing TypeScript output for %s: %s", group, name)
		}
	}
}

func TestGenerateSingleGroupTypeScriptPaths(t *testing.T) {
	cfg := testConfig(false)
	cfg.ManifestSelectors = []string{"testPlugin"}
	files, err := generateKindsCue(testParser(t), cfg)
	require.NoError(t, err)
	apis, err := testParser(t).PluginManifestParser().Parse("testPlugin")
	require.NoError(t, err)
	require.Len(t, apis, 1)
	expected, err := cuekind.TypeScriptResourceGenerator().Generate(apis...)
	require.NoError(t, err)
	require.NotEmpty(t, expected)
	actual := make(map[string][]byte)
	for _, file := range files {
		if filepath.Ext(file.RelativePath) == ".ts" {
			actual[file.RelativePath] = file.Data
		}
	}
	require.Len(t, actual, len(expected))
	for _, file := range expected {
		require.Equal(t, file.Data, actual[filepath.Join(cfg.Codegen.TsGenPath, file.RelativePath)])
	}
}
