package cuekind

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"path"
	"path/filepath"
	"strings"

	"github.com/grafana/codejen"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/jennies"
)

func modelNamer(repo, genPath string) func(jennies.OpenAPINamerInfo) string {
	return func(info jennies.OpenAPINamerInfo) string {
		return ToOpenAPIName(filepath.Join(repo, genPath, jennies.GetGeneratedGoTypePath(info.ShortGroup, info.Version), info.TypeName))
	}
}

// ResourceGenerator generates Go resource types for each group and version. With openAPIDefinitions,
// versions whose kinds are written in Go also get GetOpenAPIDefinitions.
func ResourceGenerator(projectRepo, generatedAPIPath string, openAPIDefinitions bool) *codejen.JennyList[*codegen.GroupDefinition] {
	g := codejen.JennyListWithNamer(namerFuncManifest)
	namer := modelNamer(projectRepo, generatedAPIPath)
	packagePath := packagePath(projectRepo, generatedAPIPath)
	g.Append(
		&jennies.GoTypes{Depth: 1, AnyAsInterface: true, ExcludeFields: []string{"metadata"}, OpenAPINamer: namer},
		&jennies.ResourceObjectGenerator{OpenAPINamer: namer},
		&jennies.GoObjectGenerator{OpenAPINamer: namer, PackagePath: packagePath, OpenAPIDefinitions: openAPIDefinitions},
		&jennies.KindGenerator{},
		&jennies.Constants{PackagePath: packagePath},
	)
	return g
}

// packagePath returns the import path of a version's generated package.
func packagePath(projectRepo, generatedAPIPath string) func(shortGroup, version string) string {
	return func(shortGroup, version string) string {
		return path.Join(projectRepo, filepath.ToSlash(generatedAPIPath), jennies.GetGeneratedGoTypePath(shortGroup, version))
	}
}

// TypeScriptResourceGenerator returns a Generator which generates TypeScript resource code.
func TypeScriptResourceGenerator() *codejen.JennyList[*codegen.GroupDefinition] {
	g := codejen.JennyListWithNamer(namerFuncManifest)
	g.Append(&jennies.TypeScriptTypes{
		Depth: 1,
	}, &jennies.TypeScriptResourceTypes{})
	return g
}

// ManifestGoGeneratorConfig configures the ManifestGoGenerator JennyList.
type ManifestGoGeneratorConfig struct {
	// UniqueNames distinguishes manifest symbols when multiple APIs share a package.
	UniqueNames        bool
	CoreApp            bool
	GoServerEnabled    bool
	Package            string
	IncludeSchemas     bool
	ProjectRepo        string
	GoGenPath          string
	ManifestGoFilePath string

	// SkipImportsProcess skips the imports.Process calls in the generated code.
	// This is useful in tests where import resolution is unnecessary and slow.
	SkipImportsProcess bool
}

func ManifestGoGenerator(cfg ManifestGoGeneratorConfig) *codejen.JennyList[*codegen.GroupDefinition] {
	g := codejen.JennyListWithNamer(namerFuncManifest)
	g.Append(
		&jennies.ManifestGoGenerator{
			UniqueNames:        cfg.UniqueNames,
			CoreApp:            cfg.CoreApp,
			Package:            cfg.Package,
			IncludeSchemas:     cfg.IncludeSchemas,
			DestinationPath:    cfg.ManifestGoFilePath,
			SkipImportsProcess: cfg.SkipImportsProcess,
		},
		&jennies.CustomRouteGoTypesJenny{
			AnyAsInterface:     true,
			SkipImportsProcess: cfg.SkipImportsProcess,
			OpenAPINamer:       modelNamer(cfg.ProjectRepo, cfg.GoGenPath),
			PackagePath:        packagePath(cfg.ProjectRepo, cfg.GoGenPath),
		},
		&jennies.ClientJenny{SkipImportsProcess: cfg.SkipImportsProcess},
		&jennies.ServerJenny{Enabled: cfg.GoServerEnabled})
	return g
}

// ToOpenAPIName is copied from k8s.io/apimachinery/pkg/runtime/scheme.go's toOpenAPIDefinitionName
// To ensure we use the same naming definition as kubernetes expects
// TODO: @IfSentient we should start using OpenAPIModelName() on all go types generated, this will likely need to be done in grafana/cog
func ToOpenAPIName(name string) string {
	nameParts := strings.Split(name, "/")
	// Reverse first part. e.g., io.k8s... instead of k8s.io...
	if len(nameParts) > 0 && strings.Contains(nameParts[0], ".") {
		nameParts[0] = reverseParts(nameParts[0])
	}
	return strings.Join(nameParts, ".")
}

func reverseParts(dotSeparatedName string) string {
	parts := strings.Split(dotSeparatedName, ".")
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, ".")
}

func namerFuncManifest(m *codegen.GroupDefinition) string {
	if m == nil {
		return "nil"
	}
	return m.FullGroup
}

var jsonEncoder = func(v any) ([]byte, error) {
	return json.Marshal(v, jsonv1.DefaultOptionsV1(), jsontext.WithIndent("    "), json.Deterministic(true))
}
