package config

import (
	"os"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/jennies"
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
	assert.Equal(t, "yaml", cfg.Definitions.Encoding)
	assert.Equal(t, "custom/defs", cfg.Definitions.Path)
	assert.Equal(t, jennies.VersionV1Alpha1, cfg.Definitions.ManifestVersion)
	assert.Equal(t, "custom-manifest.yaml", cfg.Definitions.ManifestFileName)

	assert.False(t, cfg.Codegen.GoEnabled)
	assert.Equal(t, "github.com/example/module", cfg.Codegen.GoModule)
	assert.Equal(t, "internal/mod", cfg.Codegen.GoModGenPath)
	assert.Equal(t, "alt/pkg/", cfg.Codegen.GoGenPath)
	assert.Equal(t, "alt/ts/", cfg.Codegen.TsGenPath)
	assert.True(t, cfg.Codegen.EnableK8sPostProcessing)
	assert.False(t, cfg.Codegen.EnableOperatorStatusGeneration)
}

func TestParseConfigDefaultFallback(t *testing.T) {
	val, err := cuekind.LoadCue(os.DirFS("testing"))
	require.NoError(t, err)
	cfg, err := Load(val, "configB")
	require.NoError(t, err)

	assert.Equal(t, "kind", cfg.Kinds.Grouping)

	assert.True(t, cfg.Definitions.ManifestSchemas)
	assert.Equal(t, "json", cfg.Definitions.Encoding)
	assert.Equal(t, "definitions", cfg.Definitions.Path)
	assert.Equal(t, jennies.VersionV1Alpha2, cfg.Definitions.ManifestVersion)
	assert.Empty(t, cfg.Definitions.ManifestFileName)

	assert.True(t, cfg.Codegen.GoEnabled)
	assert.Equal(t, "pkg/generated/", cfg.Codegen.GoGenPath)
	assert.Equal(t, "plugin/src/generated/", cfg.Codegen.TsGenPath)
	assert.False(t, cfg.Codegen.EnableK8sPostProcessing)
	assert.True(t, cfg.Codegen.EnableOperatorStatusGeneration)

	assert.Equal(t, "github.com/example/module", cfg.Codegen.GoModule)
	assert.Equal(t, "", cfg.Codegen.GoModGenPath)
}
