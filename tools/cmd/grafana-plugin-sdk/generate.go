package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/grafana/codejen"
	"github.com/spf13/cobra"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/config"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/gotypes"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/jennies"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/restfulgen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/templates"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck"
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

	if format != FormatCUE {
		return fmt.Errorf("unknown format %q", format)
	}
	source, err := cuekind.LoadCue(os.DirFS(sourcePath))
	if err != nil {
		return err
	}
	cfg, err := config.Load(source, configSelector)
	if err != nil {
		return err
	}

	if pluginDir != "" {
		if cfg.Codegen.CoreApp {
			return fmt.Errorf("--%s does not apply to codegen.coreApp: core apps have no plugin.json", pluginDirFlag)
		}
		if !cfg.Definitions.GenManifest {
			return fmt.Errorf("--%s requires definitions.genManifest: true", pluginDirFlag)
		}
		cfg.Definitions.PluginManifestPath = filepath.Join(pluginDir, "plugin.api.json")
	}

	goTypes := gotypes.Loader(cmd.Context())
	newParser := func(goRestful restfulLoader) (*cuekind.Parser, error) {
		parser, err := cuekind.NewParser(source)
		if err != nil {
			return nil, err
		}
		parser.GoRestful = goRestful
		parser.GoTypes = goTypes
		parser.GoGenPath = cfg.Codegen.GoGenPath
		return parser, nil
	}
	files, err := generateWithServices(newParser, restfulgen.Loader(cmd.Context()), cfg, writeFile, cmd.ErrOrStderr())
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
	return removeStaleGeneratedFiles(files, cfg)
}

// noRoutes stands in for a goRestful package's routes while generate writes the Go code the
// package needs to build.
var noRoutes = []byte(`{"openapi":"3.0.0","info":{"title":"generate","version":"0"},"paths":{}}`)

// restfulLoader returns the OpenAPI of a goRestful package's services.
type restfulLoader = func(pkg, group, version string) ([]byte, error)

// generateWithServices generates with the goRestful packages' services. A goRestful package
// that uses the generated code may not build until the code is regenerated, such as after an SDK
// update or on the first run. Then generateWithServices writes the generated Go code without the
// package's routes, and generates again.
func generateWithServices(newParser func(restfulLoader) (*cuekind.Parser, error), load restfulLoader, cfg *config.Config,
	write func(string, []byte) error, log io.Writer) (codejen.Files, error) {
	parser, err := newParser(load)
	if err != nil {
		return nil, err
	}
	files, loadErr := generateKindsCue(parser, cfg)
	var buildErr *restfulgen.BuildError
	if !errors.As(loadErr, &buildErr) || !cfg.Codegen.GoEnabled {
		return files, loadErr
	}
	_, _ = fmt.Fprintf(log, "goRestful package %s does not build, so generate writes the Go code without its routes first: %v\n",
		buildErr.Package, buildErr.Err)
	parser, err = newParser(func(string, string, string) ([]byte, error) { return noRoutes, nil })
	if err != nil {
		return nil, err
	}
	code, err := generateKindsCue(parser, cfg)
	if err != nil {
		return nil, errors.Join(loadErr, err)
	}
	for _, f := range code {
		if filepath.Ext(f.RelativePath) == ".go" {
			if err := write(f.RelativePath, f.Data); err != nil {
				return nil, err
			}
		}
	}
	if parser, err = newParser(load); err != nil {
		return nil, err
	}
	files, err = generateKindsCue(parser, cfg)
	if err != nil {
		return nil, fmt.Errorf("with the Go code regenerated, which has no routes of %s until the package builds and generate runs again: %w",
			buildErr.Package, err)
	}
	return files, nil
}

func generationInputs(parser *cuekind.Parser, cfg *config.Config) ([]*codegen.GroupDefinition, []byte, error) {
	if cfg.Codegen.CoreApp {
		if cfg.Codegen.TypesOnly {
			return nil, nil, fmt.Errorf("codegen.coreApp generates a Go manifest and codegen.typesOnly generates none: set one")
		}
		apis, err := parser.ParseCoreApp()
		return apis, nil, err
	}
	if cfg.Codegen.TypesOnly {
		if cfg.Definitions.GenManifest {
			return nil, nil, fmt.Errorf("codegen.typesOnly requires definitions.genManifest: false")
		}
		apis, err := parser.ParseTypes()
		return apis, nil, err
	}
	return parser.ParsePlugin(cfg.Definitions.ManifestSchemas)
}

// checkRegistration reports the API groups that Grafana's API server cannot register, with
// sdkmanifest.GroupDefinition.CheckRegistration, before generate writes any code for them.
func checkRegistration(apis []*codegen.GroupDefinition) error {
	var errs []error
	for _, api := range apis {
		group, err := jennies.BuildGroupDefinition(api, false)
		if err != nil {
			return err
		}
		if err := group.CheckRegistration(); err != nil {
			errs = append(errs, fmt.Errorf("API group %s: %w", api.FullGroup, err))
		}
	}
	return errors.Join(errs...)
}

//nolint:funlen,goconst
func generateKindsCue(parser *cuekind.Parser, cfg *config.Config) (codejen.Files, error) {
	apis, raw, err := generationInputs(parser, cfg)
	if err != nil {
		return nil, err
	}
	if err := checkRegistration(apis); err != nil {
		return nil, err
	}
	if cfg.Codegen.GoEnabled && len(apis) > 1 {
		names := make(map[string]string, len(apis))
		for _, api := range apis {
			group := api.FullGroup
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
		resourceFiles, err = cuekind.ResourceGenerator(goModule, goModGenPath, cfg.Codegen.CoreApp).Generate(apis...)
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
		apiFiles, err := cuekind.ManifestGoGenerator(cuekind.ManifestGoGeneratorConfig{
			Package:            manifestPath,
			UniqueNames:        len(apis) > 1,
			CoreApp:            cfg.Codegen.CoreApp,
			GoServerEnabled:    cfg.Codegen.GoServerEnabled,
			IncludeSchemas:     cfg.Definitions.ManifestSchemas,
			ProjectRepo:        goModule,
			GoGenPath:          goModGenPath,
			ManifestGoFilePath: manifestPath,
		}).Generate(apis...)
		if err != nil {
			return nil, err
		}
		for i, f := range apiFiles {
			apiFiles[i].RelativePath = filepath.Join(cfg.Codegen.GoGenPath, f.RelativePath)
		}
		goManifestFiles = apiFiles

		if !cfg.Codegen.CoreApp {
			pluginFiles, err := generatePluginManifestGo(parser, cfg, raw, len(apis) > 1)
			if err != nil {
				return nil, err
			}
			goManifestFiles = append(goManifestFiles, pluginFiles...)
		}
	}

	allFiles := append(make(codejen.Files, 0), resourceFiles...)
	allFiles = append(allFiles, tsResourceFiles...)
	allFiles = append(allFiles, goManifestFiles...)
	return appendPluginManifestFiles(allFiles, raw, cfg)
}

func generateTypeScript(apis []*codegen.GroupDefinition, cfg *config.Config) (codejen.Files, error) {
	var files codejen.Files
	for _, api := range apis {
		if cfg.Codegen.TsEnabled {
			resources, err := cuekind.TypeScriptResourceGenerator().Generate(api)
			if err != nil {
				return nil, err
			}
			dir := cfg.Codegen.TsGenPath
			if len(apis) > 1 {
				dir = filepath.Join(dir, api.FullGroup)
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

func appendPluginManifestFiles(allFiles codejen.Files, raw []byte, cfg *config.Config) (codejen.Files, error) {
	if !cfg.Definitions.GenManifest || cfg.Codegen.CoreApp {
		return allFiles, nil
	}

	output := cfg.Definitions.PluginManifestPath
	if output == "" {
		output = filepath.Join(cfg.Definitions.Path, "plugin.api.json")
	}
	for _, file := range allFiles {
		if filepath.Clean(file.RelativePath) == filepath.Clean(output) {
			return nil, fmt.Errorf("plugin manifest output conflicts with generated file %q", output)
		}
	}
	allFiles = append(allFiles, codejen.File{RelativePath: output, Data: raw})
	return allFiles, nil
}

// validateGeneratedPluginManifest checks compatibility before any generated files are written.
func validateGeneratedPluginManifest(pluginDir string, files codejen.Files) error {
	target := filepath.Join(pluginDir, "plugin.api.json")
	for _, file := range files {
		if filepath.Clean(file.RelativePath) != filepath.Clean(target) {
			continue
		}
		manifest, err := manifestio.Read(bytes.NewReader(file.Data), manifestio.WithStrictScripts(manifestcheck.Scripts))
		if err != nil {
			return err
		}
		legacy, err := os.Open(filepath.Join(pluginDir, "plugin.json")) // #nosec G304 -- pluginDir is the directory explicitly selected by the CLI caller.
		if err != nil {
			return err
		}
		defer legacy.Close() //nolint:errcheck
		return manifestio.ValidatePluginJSON(manifest, legacy)
	}
	return fmt.Errorf("no generated PluginManifest for %s", target)
}
