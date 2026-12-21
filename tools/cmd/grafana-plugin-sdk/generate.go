package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/grafana/codejen"
	"github.com/spf13/cobra"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/config"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/templates"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck"
)

const (
	targetResource = "resource"
)

var generateCmd = &cobra.Command{
	Use:  "generate",
	RunE: generateCmdFunc,
}

// pluginDirFlag names the directory with plugin.json whose plugin.api.json generate updates.
const pluginDirFlag = "plugin-dir"

//nolint:goconst
func setupGenerateCmd() {
	// Don't show "usage" information when an error is returned form the command,
	// because our errors are not command-usage-based
	generateCmd.SilenceUsage = true
	generateCmd.Flags().String(pluginDirFlag, "", "Directory with plugin.json: validate compatibility and write the generated plugin.api.json")
}

//nolint:funlen,revive,gocyclo
func generateCmdFunc(cmd *cobra.Command, _ []string) error {
	// Global flags
	sourcePath, err := cmd.Flags().GetString(sourceFlag)
	if err != nil {
		return err
	}
	format, err := cmd.Flags().GetString(formatFlag)
	if err != nil {
		return err
	}
	configSelector, err := cmd.Flags().GetString(configFlag)
	if err != nil {
		return err
	}
	pluginDir, err := cmd.Flags().GetString(pluginDirFlag)
	if err != nil {
		return err
	}

	var genSrc any

	switch format {
	case FormatCUE:
		genSrc, err = cuekind.LoadCue(os.DirFS(sourcePath))
		if err != nil {
			return err
		}
	case FormatNone:
	default:
		return fmt.Errorf("unknown format '%s'", format)
	}

	// Load config
	cfg, err := config.Load(genSrc, configSelector)
	if err != nil {
		return err
	}

	if pluginDir != "" {
		if !cfg.Definitions.GenManifest {
			return fmt.Errorf("--%s requires definitions.genManifest: true", pluginDirFlag)
		}
		cfg.Definitions.PluginManifestPath = filepath.Join(pluginDir, "plugin.api.json")
	}

	switch v := genSrc.(type) {
	case *cuekind.Cue:
		parser, err := cuekind.NewParser(v,
			cfg.Codegen.EnableOperatorStatusGeneration,
		)
		if err != nil {
			return err
		}
		files, err := generateKindsCue(parser, cfg)
		if err != nil {
			return err
		}

		if pluginDir != "" {
			if err := validateGeneratedPluginManifest(pluginDir, files); err != nil {
				return err
			}
		}

		for _, f := range files {
			err = writeFile(f.RelativePath, f.Data)
			if err != nil {
				return err
			}
		}
		if pluginDir != "" {
			for _, f := range files {
				if filepath.Clean(f.RelativePath) == filepath.Clean(cfg.Definitions.PluginManifestPath) {
					if err = writeAppSDKManifest(pluginDir, f.Data); err != nil {
						return err
					}
				}
			}
		}
		if err = removeLegacyGeneratedFiles(files); err != nil {
			return err
		}
		if err = removeStaleGeneratedFiles(files, cfg); err != nil {
			return err
		}

		// Jennies that need to be run post-file-write.
		// Post-processing is go-only (it reads the generated go types off disk), so it is skipped
		// entirely when go codegen is disabled, regardless of enableK8sPostProcessing.
		if cfg.Codegen.EnableK8sPostProcessing && cfg.Codegen.GoEnabled {
			files, err = postGenerateFilesCue(parser, cfg)
			if err != nil {
				return err
			}
			for _, f := range files {
				err = writeFile(f.RelativePath, f.Data)
				if err != nil {
					return err
				}
			}
		}
	default:
		return fmt.Errorf("unsupported source type '%T'", v)
	}

	return nil
}

func generationManifestParser(parser *cuekind.Parser, cfg *config.Config) (codegen.Parser[codegen.GroupDefinition], error) {
	if cfg.Codegen.TypesOnly && cfg.Definitions.GenManifest {
		return nil, fmt.Errorf("codegen.typesOnly requires definitions.genManifest: false")
	}
	manifestParser := parser.PluginManifestParser()
	if cfg.Codegen.TypesOnly {
		manifestParser = parser.PluginTypesParser()
	}
	return manifestParser, nil
}

//nolint:funlen,goconst
func generateKindsCue(parser *cuekind.Parser, cfg *config.Config) (codejen.Files, error) {
	manifestParser, err := generationManifestParser(parser, cfg)
	if err != nil {
		return nil, err
	}
	apis, err := manifestParser.Parse(cfg.ManifestSelectors...)
	if err != nil {
		return nil, err
	}
	generatorForManifest, err := codegen.NewGenerator(manifestParser)
	if err != nil {
		return nil, err
	}

	if cfg.Codegen.GoEnabled && len(apis) > 1 {
		names := make(map[string]string, len(apis))
		for _, api := range apis {
			group := api.Properties().FullGroup
			name := templates.ManifestNameSuffix(group)
			if previous, exists := names[name]; exists {
				return nil, fmt.Errorf("API groups %q and %q generate the same Go manifest name %q", previous, group, name)
			}
			names[name] = group
		}
	}

	// The go module path is only needed when go code is generated. A frontend-only project with
	// `codegen: goEnabled: false` may have no go.mod at all, so only resolve it if it's needed.
	goModule := cfg.Codegen.GoModule
	if goModule == "" && cfg.Codegen.GoEnabled {
		goModule, err = getGoModule("go.mod")
		if err != nil {
			return nil, fmt.Errorf("unable to load go module from ./go.mod: %w. Set config.codegen.goModule with a value", err)
		}
	}

	goModGenPath := cfg.Codegen.GoModGenPath
	if goModGenPath == "" {
		goModGenPath = cfg.Codegen.GoGenPath
	}

	// Resource
	var resourceFiles codejen.Files
	if cfg.Codegen.GoEnabled {
		resourceFiles, err = generatorForManifest.Generate(cuekind.ResourceGenerator(goModule, goModGenPath, cfg.GroupKinds()), cfg.ManifestSelectors...)
		if err != nil {
			return nil, err
		}
		for i, f := range resourceFiles {
			resourceFiles[i].RelativePath = filepath.Join(cfg.Codegen.GoGenPath, f.RelativePath)
		}
	}
	tsResourceFiles, err := generateTypeScript(apis, cfg)
	if err != nil {
		return nil, err
	}

	// Manifest
	var goManifestFiles codejen.Files
	if cfg.Codegen.GoEnabled && !cfg.Codegen.TypesOnly {
		// Backwards-compatibility for manifests written to the base generated path
		manifestPath := "manifestdata"
		if hasManifestGoFile(goModGenPath) {
			manifestPath = ""
		}

		manifestPkg := filepath.Base(manifestPath)
		if manifestPath == "" {
			manifestPkg = filepath.Base(goModGenPath)
		}

		selectors := cfg.ManifestSelectors
		if len(selectors) == 0 {
			selectors = []string{cuekind.DefaultManifestSelector}
		}
		for _, selector := range selectors {
			apiManifestPath := manifestPath
			if len(selectors) > 1 {
				apiManifestPath = filepath.Join(manifestPath, selector)
			}
			apiFiles, err := generatorForManifest.Generate(cuekind.ManifestGoGenerator(cuekind.ManifestGoGeneratorConfig{
				Package:            manifestPkg,
				UniqueNames:        len(apis) > 1,
				IncludeSchemas:     cfg.Definitions.ManifestSchemas,
				ProjectRepo:        goModule,
				GoGenPath:          goModGenPath,
				ManifestGoFilePath: apiManifestPath,
				GroupKinds:         cfg.GroupKinds(),
			}), selector)
			if err != nil {
				return nil, err
			}
			for i, f := range apiFiles {
				apiFiles[i].RelativePath = filepath.Join(cfg.Codegen.GoGenPath, f.RelativePath)
			}
			goManifestFiles = append(goManifestFiles, apiFiles...)
		}

		pluginFiles, err := generatePluginManifestGo(parser, cfg, manifestPath, manifestPkg, len(apis) > 1)
		if err != nil {
			return nil, err
		}
		goManifestFiles = append(goManifestFiles, pluginFiles...)
	}

	allFiles := append(make(codejen.Files, 0), resourceFiles...)
	allFiles = append(allFiles, tsResourceFiles...)
	allFiles = append(allFiles, goManifestFiles...)
	return appendPluginManifestFiles(allFiles, parser, cfg)
}

func generateTypeScript(apis []codegen.GroupDefinition, cfg *config.Config) (codejen.Files, error) {
	var files codejen.Files
	for _, api := range apis {
		if cfg.Codegen.TsEnabled {
			resources, err := cuekind.TypeScriptResourceGenerator().Generate(api)
			if err != nil {
				return nil, err
			}
			dir := cfg.Codegen.TsGenPath
			if len(apis) > 1 {
				dir = filepath.Join(dir, api.Properties().FullGroup)
			}
			for i := range resources {
				resources[i].RelativePath = filepath.Join(dir, resources[i].RelativePath)
			}
			files = append(files, resources...)
		}
		clients, err := generateRTKClients(api, cfg.Codegen)
		if err != nil {
			return nil, err
		}
		files = append(files, clients...)
	}
	return files, nil
}

func appendPluginManifestFiles(allFiles codejen.Files, parser *cuekind.Parser, cfg *config.Config) (codejen.Files, error) {
	if !cfg.Definitions.GenManifest {
		return allFiles, nil
	}

	selectors := cfg.ManifestSelectors
	if len(selectors) == 0 {
		selectors = []string{cuekind.DefaultManifestSelector}
	}
	if cfg.Definitions.PluginManifestPath != "" && len(selectors) > 1 {
		return nil, fmt.Errorf("definitions.pluginManifestPath requires a single PluginManifest selector")
	}
	for _, selector := range selectors {
		raw, err := parser.PluginManifestJSON(selector, cfg.Definitions.ManifestSchemas)
		if err != nil {
			return nil, err
		}
		output := cfg.Definitions.PluginManifestPath
		if output == "" {
			output = filepath.Join(cfg.Definitions.Path, "plugin.api.json")
			if len(selectors) > 1 {
				output = filepath.Join(cfg.Definitions.Path, selector, "plugin.api.json")
			}
		}
		for _, file := range allFiles {
			if filepath.Clean(file.RelativePath) == filepath.Clean(output) {
				return nil, fmt.Errorf("plugin manifest output conflicts with generated file %q", output)
			}
		}
		allFiles = append(allFiles, codejen.File{RelativePath: output, Data: raw})
	}
	return allFiles, nil
}

func postGenerateFilesCue(parser *cuekind.Parser, cfg *config.Config) (codejen.Files, error) {
	repo, err := getGoModule(cfg.Codegen.GoGenPath)
	if err != nil {
		return nil, err
	}
	manifestParser := parser.PluginManifestParser()
	if cfg.Codegen.TypesOnly {
		manifestParser = parser.PluginTypesParser()
	}
	generator, err := codegen.NewGenerator[codegen.GroupDefinition](manifestParser)
	if err != nil {
		return nil, err
	}
	relativePath := cfg.Codegen.GoGenPath
	if !cfg.GroupKinds() {
		relativePath = filepath.Join(relativePath, targetResource)
	}
	return generator.Generate(cuekind.PostResourceGenerationGenerator(repo, relativePath, cfg.GroupKinds()), cfg.ManifestSelectors...)
}

// validateGeneratedPluginManifest checks compatibility before any generated files are written.
func validateGeneratedPluginManifest(pluginDir string, files codejen.Files) error {
	target := filepath.Join(pluginDir, "plugin.api.json")
	for _, file := range files {
		if filepath.Clean(file.RelativePath) != filepath.Clean(target) {
			continue
		}
		manifest, err := plugin.ReadPluginManifest(bytes.NewReader(file.Data), plugin.WithStrictScripts(manifestcheck.Scripts))
		if err != nil {
			return err
		}
		legacy, err := os.Open(filepath.Join(pluginDir, "plugin.json")) // #nosec G304 -- pluginDir is the directory explicitly selected by the CLI caller.
		if err != nil {
			return err
		}
		defer legacy.Close() //nolint:errcheck
		return plugin.ValidatePluginJSON(manifest, legacy)
	}
	return fmt.Errorf("no generated PluginManifest for %s", target)
}
