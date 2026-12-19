package config

import (
	"fmt"

	"cuelang.org/go/cue"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
)

const (
	DefaultConfigSelector = "config"
	KindGroupingGroup     = "group"
	KindGroupingKind      = "kind"
)

type KindsConfig struct {
	Grouping string
}

type DefinitionsConfig struct {
	GenManifest     bool
	ManifestSchemas bool
	Encoding        string
	Path            string
	// Deprecated: separate GroupDefinition files are no longer generated. Use PluginManifestPath.
	ManifestFileName string
	// PluginManifestPath is the output JSON path for a single PluginManifest.
	PluginManifestPath string
}

type CodegenConfig struct {
	GoEnabled                      bool
	TsEnabled                      bool
	GoModule                       string
	GoModGenPath                   string
	GoGenPath                      string
	TsGenPath                      string
	EnableK8sPostProcessing        bool
	EnableOperatorStatusGeneration bool
}

type Config struct {
	Kinds             *KindsConfig
	Definitions       *DefinitionsConfig
	Codegen           *CodegenConfig
	ManifestSelectors []string
}

// Load loads configuration from the given source into a Config struct.
func Load(src any, selector string) (*Config, error) {
	if selector == "" {
		selector = DefaultConfigSelector
	}

	config := &Config{}

	var err error
	switch v := src.(type) {
	case *cuekind.Cue:
		err = config.loadFromCue(v, selector)
	default:
		// unknown source type, return baseConfig
	}
	if err != nil {
		return nil, err
	}

	return config, nil
}

// GroupKinds returns true if the config is set to group by kind
func (cfg *Config) GroupKinds() bool {
	return cfg.Kinds.Grouping == KindGroupingGroup
}

// loadFromCue loads configuration from a cuekind.Cue into the Config struct.
func (cfg *Config) loadFromCue(c *cuekind.Cue, selector string) error {
	configDef := c.Defs.LookupPath(cue.MakePath(cue.Str("Config")))
	if err := configDef.Err(); err != nil {
		return err
	}

	configVal := c.Root.LookupPath(cue.MakePath(cue.Str(selector)))
	if err := configVal.Err(); err != nil {
		_, _ = fmt.Printf("[WARN] Config selector '%s' not found in cue, using defaults\n", selector)
		// An empty config unified with the definition holds every default.
		configVal = c.Root.Context().CompileString("{}")
	}

	configVal = configVal.Unify(configDef)
	if err := configVal.Err(); err != nil {
		return err
	}

	err := configVal.Decode(cfg)
	if err != nil {
		return err
	}

	return nil
}
