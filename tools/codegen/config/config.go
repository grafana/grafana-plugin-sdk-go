package config

import (
	"fmt"

	"cuelang.org/go/cue"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
)

const DefaultConfigSelector = "config"

type DefinitionsConfig struct {
	GenManifest     bool
	ManifestSchemas bool
	Path            string
	// PluginManifestPath is the output JSON path for a single PluginManifest.
	PluginManifestPath string
}

type CodegenConfig struct {
	TypesOnly       bool
	CoreApp         bool
	GoEnabled       bool
	GoServerEnabled bool
	TsEnabled       bool
	GoModule        string
	GoModGenPath    string
	GoGenPath       string
	TsGenPath       string
	RTKGenPath      string `json:"rtkGenPath"`
}

type Config struct {
	Definitions *DefinitionsConfig
	Codegen     *CodegenConfig
}

// Load reads the selected configuration from a plugin's CUE source.
func Load(c *cuekind.Cue, selector string) (*Config, error) {
	if selector == "" {
		selector = DefaultConfigSelector
	}
	configDef := c.Defs.LookupPath(cue.MakePath(cue.Str("Config")))
	if err := configDef.Err(); err != nil {
		return nil, err
	}

	configVal := c.Root.LookupPath(cue.MakePath(cue.Str(selector)))
	if err := configVal.Err(); err != nil {
		_, _ = fmt.Printf("[WARN] Config selector '%s' not found in cue, using defaults\n", selector)
		// An empty config unified with the definition holds every default.
		configVal = c.Root.Context().CompileString("{}")
	}

	configVal = configVal.Unify(configDef)
	if err := configVal.Err(); err != nil {
		return nil, err
	}

	var cfg Config
	err := configVal.Decode(&cfg)
	if err != nil {
		return nil, err
	}

	return &cfg, nil
}
