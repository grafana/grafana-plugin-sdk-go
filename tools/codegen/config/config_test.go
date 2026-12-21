package config

import (
	"os"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseConfigOverridesDefaults(t *testing.T) {
	val, err := cuekind.LoadCue(os.DirFS("testing"))
	require.NoError(t, err)
	cfg, err := Load(val, "configA")
	require.NoError(t, err)

	assert.Equal(t, "group", cfg.Kinds.Grouping)

	assert.False(t, cfg.Definitions.ManifestSchemas)
	assert.Equal(t, "custom/defs", cfg.Definitions.Path)
	assert.Equal(t, "src/plugin.api.json", cfg.Definitions.PluginManifestPath)

	assert.False(t, cfg.Codegen.GoEnabled)
	assert.Equal(t, "github.com/example/module", cfg.Codegen.GoModule)
	assert.Equal(t, "internal/mod", cfg.Codegen.GoModGenPath)
	assert.Equal(t, "alt/pkg/", cfg.Codegen.GoGenPath)
	assert.Equal(t, "alt/ts/", cfg.Codegen.TsGenPath)
	assert.True(t, cfg.Codegen.EnableK8sPostProcessing)
}

func TestParseConfigDefaultFallback(t *testing.T) {
	val, err := cuekind.LoadCue(os.DirFS("testing"))
	require.NoError(t, err)
	cfg, err := Load(val, "configB")
	require.NoError(t, err)

	assert.Equal(t, "kind", cfg.Kinds.Grouping)

	assert.True(t, cfg.Definitions.ManifestSchemas)
	assert.Equal(t, "definitions", cfg.Definitions.Path)
	assert.Empty(t, cfg.Definitions.PluginManifestPath)

	assert.True(t, cfg.Codegen.GoEnabled)
	assert.Equal(t, "pkg/apis/", cfg.Codegen.GoGenPath)
	assert.Equal(t, "plugin/src/generated/", cfg.Codegen.TsGenPath)
	assert.False(t, cfg.Codegen.TsEnabled)
	assert.Empty(t, cfg.Codegen.RTKGenPath)
	assert.False(t, cfg.Codegen.EnableK8sPostProcessing)

	assert.Equal(t, "github.com/example/module", cfg.Codegen.GoModule)
	assert.Equal(t, "", cfg.Codegen.GoModGenPath)
}

func TestParseConfigMissingSelector(t *testing.T) {
	val, err := cuekind.LoadCue(os.DirFS("testing"))
	require.NoError(t, err)
	cfg, err := Load(val, "missing")
	require.NoError(t, err)

	require.NotNil(t, cfg.Kinds)
	require.NotNil(t, cfg.Definitions)
	require.NotNil(t, cfg.Codegen)
	assert.Equal(t, "kind", cfg.Kinds.Grouping)
	assert.Equal(t, "definitions", cfg.Definitions.Path)
	assert.True(t, cfg.Codegen.GoEnabled)
	assert.Equal(t, "pkg/apis/", cfg.Codegen.GoGenPath)
	assert.Equal(t, []string{"plugin"}, cfg.ManifestSelectors)
}

func TestPluginConfig(t *testing.T) {
	c, err := cuekind.LoadCue(os.DirFS("../../../testapp/kinds"))
	require.NoError(t, err)
	cfg, err := Load(c, "")
	require.NoError(t, err)
	require.Equal(t, []string{"plugin"}, cfg.ManifestSelectors)
	require.Equal(t, "testapp/pkg/apis", cfg.Codegen.GoGenPath)
	require.False(t, cfg.Codegen.TsEnabled)
	require.Equal(t, "testapp/src/generated", cfg.Codegen.RTKGenPath)
	require.True(t, cfg.Codegen.GoEnabled)
	require.Equal(t, "testapp/pkg/plugin.api.json", cfg.Definitions.PluginManifestPath)
	require.Equal(t, "group", cfg.Kinds.Grouping)
}

func TestRejectGlobalOperatorStatusGeneration(t *testing.T) {
	val, err := cuekind.LoadCue(os.DirFS("testing"))
	require.NoError(t, err)
	val.Root = val.Root.Context().CompileString(`config: codegen: enableOperatorStatusGeneration: true`)
	_, err = Load(val, "config")
	require.ErrorContains(t, err, "enableOperatorStatusGeneration: field not allowed")
}

func TestRejectRemovedDefinitions(t *testing.T) {
	val, err := cuekind.LoadCue(os.DirFS("testing"))
	require.NoError(t, err)
	for _, tc := range []struct{ field, value string }{
		{"genCRDs", "true"},
		{"genCRDs", "false"},
		{"crdEncoding", `"yaml"`},
		{"crdPath", `"crds"`},
		{"encoding", `"json"`},
		{"manifestFileName", `"old.json"`},
	} {
		t.Run(tc.field+"="+tc.value, func(t *testing.T) {
			val.Root = val.Root.Context().CompileString("config: definitions: " + tc.field + ": " + tc.value)
			_, err := Load(val, "config")
			require.ErrorContains(t, err, tc.field+": field not allowed")
		})
	}
}
