package jennies

import (
	"context"
	"fmt"
	"go/format"
	"path"
	"strings"

	"cuelang.org/go/cue"

	"github.com/grafana/codejen"
	"github.com/grafana/cog"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/templates"
)

const GoTypesMaxDepth = 5

// GoTypes is a Jenny for turning a codegen.GroupDefinition into go types according to its codegen settings.
type GoTypes struct {
	// GenerateOnlyCurrent should be set to true if you only want to generate code for the preferred version.
	// This will affect the package and path(s) of the generated file(s).
	GenerateOnlyCurrent bool

	// Depth represents the tree depth for creating go types from fields. A Depth of 0 will return one go type
	// (plus any definitions used by that type), a Depth of 1 will return a file with a go type for each top-level field
	// (plus any definitions encompassed by each type), etc. Note that types are _not_ generated for fields above the Depth
	// level--i.e. a Depth of 1 will generate go types for each field within the VersionedKind.Schema, but not a type for the
	// Schema itself. Because Depth results in recursive calls, the highest value is bound to a max of GoTypesMaxDepth.
	Depth int

	// NamingDepth determines how types are named in relation to Depth. If Depth <= NamingDepth, the go types are named
	// using the field name of the type. Otherwise, Names used are prefixed by field names between Depth and NamingDepth.
	// Typically, a value of 0 is "safest" for NamingDepth, as it prevents overlapping names for types.
	// However, if you know that your fields have unique names up to a certain depth, you may configure this to be higher.
	NamingDepth int

	// AnyAsInterface determines whether to use `interface{}` instead of `any` in generated go code.
	// If true, `interface{}` will be used instead of `any`.
	AnyAsInterface bool

	// ExcludeFields will exclude fields with the provided name at the provided Depth value from having types generated for them.
	// This only applies to fields at the Depth where types will be generated, and will not be applied to field names
	// within a type already having a go type generated for it. This only applies at Depth > 0, as at Depth = 0,
	// only one type is generated for the entire CUE object.
	// Practically, since current implementation is to generate one go file per field at Depth, this excludes
	// a go file for the type from being generated.
	// ex:
	//
	//  {
	//     Foo: string
	//     Bar: string
	//  }
	// With an ExcludeFields of `Bar` will only generate a file and go type for `Foo`.
	ExcludeFields []string

	// OpenAPINamer will be called on each generated type's name to create an OpenAPIModelName() function
	// for the type to implement k8s.io/kube-openapi/pkg/util/OpenAPIModelNamer.
	// If nil, types will not implement OpenAPIModelNamer, which will cause problems with
	// apiservers if using the default apiserver.AppInstaller.
	OpenAPINamer func(OpenAPINamerInfo) string
}

type OpenAPINamerInfo struct {
	TypeName   string
	FullGroup  string
	ShortGroup string
	Version    string
	Kind       string
}

func (*GoTypes) JennyName() string {
	return "GoTypes"
}

func (g *GoTypes) Generate(appManifest *codegen.GroupDefinition) (codejen.Files, error) {
	files := make(codejen.Files, 0, 1)
	for version, kind := range codegen.VersionedKinds(appManifest) {
		if g.GenerateOnlyCurrent && appManifest.PreferredVersion != version.Name {
			continue
		}
		if kind.Go != nil {
			continue // its types are written in Go
		}

		genCfg := goTypesGenerateFilesConfig{
			VersionName:   version.Name,
			KindName:      kind.Kind,
			MachineName:   kind.MachineName,
			Group:         appManifest.Group,
			PackageName:   ToPackageName(version.Name),
			PathPrefix:    GetGeneratedGoTypePath(appManifest.Group, version.Name),
			ExcludeFields: g.ExcludeFields,
		}
		if g.Depth > 0 {
			genCfg.NamePrefix = exportField(kind.Kind)
			generated, err := g.generateFilesAtDepth(kind.Schema, kind.Schema.Path(), 0, genCfg)
			if err != nil {
				return nil, err
			}
			files = append(files, generated...)
			continue
		}

		codegenPipeline := cog.TypesFromSchema().
			CUEValue(genCfg.PackageName, kind.Schema, cog.ForceEnvelope(kind.Kind)).
			Golang(cog.GoConfig{
				AnyAsInterface: g.AnyAsInterface,
			})

		generated, err := codegenPipeline.Run(context.Background())
		if err != nil {
			return nil, err
		}

		if len(generated) != 1 {
			return nil, fmt.Errorf("expected one file to be generated, got %d", len(generated))
		}

		data := generated[0].Data
		formatted, err := format.Source(data)
		if err != nil {
			return nil, err
		}

		files = append(files, codejen.File{
			Data:         formatted,
			RelativePath: fmt.Sprintf(path.Join(genCfg.PathPrefix, "%s_gen.go"), strings.ToLower(genCfg.MachineName)),
			From:         []codejen.NamedJenny{g},
		})
	}
	return files, nil
}

type goTypesGenerateFilesConfig struct {
	VersionName   string
	KindName      string
	MachineName   string
	PackageName   string
	PathPrefix    string
	NamePrefix    string
	Group         string
	ExcludeFields []string
}

//nolint:goconst
func (g *GoTypes) generateFilesAtDepth(v cue.Value, schemaPath cue.Path, currDepth int, cfg goTypesGenerateFilesConfig) (codejen.Files, error) {
	if currDepth == g.Depth {
		selectors := TrimPathPrefix(v.Path(), schemaPath).Selectors()
		fieldName := make([]string, 0, len(selectors))
		for _, s := range selectors {
			fieldName = append(fieldName, s.String())
		}
		exclude := false
		for _, s := range cfg.ExcludeFields {
			// Check if the exclude name matches either the final element of the path, or the joined path
			if len(fieldName) > 0 && strings.EqualFold(fieldName[len(fieldName)-1], s) {
				exclude = true
				break
			}
			if strings.EqualFold(strings.Join(fieldName, ""), s) {
				exclude = true
				break
			}
		}
		if exclude {
			return codejen.Files{}, nil
		}

		var namerFunc func(string) string
		if g.OpenAPINamer != nil {
			namerFunc = func(name string) string {
				return g.OpenAPINamer(OpenAPINamerInfo{
					TypeName:   name,
					ShortGroup: cfg.Group,
					Version:    cfg.VersionName,
					Kind:       cfg.KindName,
				})
			}
		}

		goBytes, err := GoTypesFromCUE(v, CUEGoConfig{
			PackageName:    cfg.PackageName,
			Name:           exportField(strings.Join(fieldName, "")),
			NamePrefix:     cfg.NamePrefix,
			AnyAsInterface: g.AnyAsInterface,
		}, len(v.Path().Selectors())-(g.Depth-g.NamingDepth), namerFunc)
		if err != nil {
			return nil, fmt.Errorf("error converting schema path %s.%s to go type: %w", schemaPath.String(), fieldName, err)
		}

		return codejen.Files{codejen.File{
			Data:         goBytes,
			RelativePath: fmt.Sprintf(path.Join(cfg.PathPrefix, "%s_%s_gen.go"), strings.ToLower(cfg.MachineName), strings.Join(fieldName, "_")),
			From:         []codejen.NamedJenny{g},
		}}, nil
	}

	it, err := v.Fields()
	if err != nil {
		return nil, err
	}

	files := make(codejen.Files, 0, 1)
	for it.Next() {
		f, err := g.generateFilesAtDepth(it.Value(), schemaPath, currDepth+1, cfg)
		if err != nil {
			return nil, err
		}
		files = append(files, f...)
	}
	return files, nil
}

type CUEGoConfig struct {
	PackageName string
	Name        string

	AnyAsInterface bool

	// NamePrefix prefixes all generated types with the provided NamePrefix
	NamePrefix string
}

func GoTypesFromCUE(v cue.Value, cfg CUEGoConfig, maxNamingDepth int, namerFunc func(string) string) ([]byte, error) {
	// cog's forced envelope turns a root open map into an empty struct, and writes no type for
	// an undeclared one (a kind's spec: _). Preserve arbitrary JSON fields in a map instead.
	if v.IncompleteKind() == cue.TopKind || v.IncompleteKind() == cue.StructKind {
		element := v.LookupPath(cue.MakePath(cue.AnyString))
		fields, err := v.Fields(cue.Optional(true))
		open := err == nil && !fields.Next() && element.Exists() && element.IncompleteKind() == cue.TopKind
		if v.IncompleteKind() == cue.TopKind || open {
			name := cfg.NamePrefix + cfg.Name
			source := fmt.Sprintf("// Code generated by grafana-plugin-sdk. DO NOT EDIT.\n\npackage %[1]s\n\n"+
				"// %[2]s holds any JSON object.\ntype %[2]s map[string]any\n\n"+
				"// New%[2]s creates an empty %[2]s.\nfunc New%[2]s() *%[2]s {\n\tv := make(%[2]s)\n\treturn &v\n}\n",
				cfg.PackageName, name)
			if namerFunc != nil {
				source += fmt.Sprintf("\nfunc (%s) OpenAPIModelName() string {\n\treturn %q\n}\n", name, namerFunc(name))
			}
			return format.Source([]byte(source))
		}
	}

	nameFunc := func(_ cue.Value, definitionPath cue.Path) string {
		prefix := ""
		if typePrefix := getTypePrefix(v); typePrefix != "" {
			prefix = typePrefix
		}
		i := 0
		for ; i < len(definitionPath.Selectors()) && i < len(v.Path().Selectors()); i++ {
			if maxNamingDepth > 0 && i >= maxNamingDepth {
				break
			}
			if !SelEq(definitionPath.Selectors()[i], v.Path().Selectors()[i]) {
				break
			}
		}
		if i > 0 {
			definitionPath = cue.MakePath(definitionPath.Selectors()[i:]...)
		}
		name := strings.Trim(definitionPath.String(), "?#")
		if prefix != "" {
			return fmt.Sprintf("%s.%s", prefix, name)
		}
		return name
	}
	// Force CUE to evaluate the value tree without setting isData
	// This speeds up subsequent Subsume() and Equals() calls being done by cog, as otherwise this jenny's cost can become prohibitive.
	// TODO: this should probably be a fix in cog rather than here
	err := v.Validate(cue.All())
	if err != nil {
		return nil, fmt.Errorf("invalid CUE value at %s: %w", v.Path(), err)
	}
	goConfig := cog.GoConfig{AnyAsInterface: cfg.AnyAsInterface}
	if namerFunc != nil {
		goConfig.CustomTemplatesFS = templates.GetCogTemplates()
		goConfig.CustomTemplatesFuncs = map[string]any{"namerFunc": namerFunc}
	}
	codegenPipeline := cog.TypesFromSchema().
		CUEValue(cfg.PackageName, v, cog.ForceEnvelope(cfg.Name), cog.NameFunc(nameFunc)).
		SchemaTransformations(cog.PrefixObjectsNames(cfg.NamePrefix)).
		Golang(goConfig)

	files, err := codegenPipeline.Run(context.Background())
	if err != nil {
		return nil, err
	}

	if len(files) != 1 {
		return nil, fmt.Errorf("expected one file to be generated, got %d", len(files))
	}

	data := files[0].Data
	empty, err := isEmptyStruct(v)
	if err != nil {
		return nil, err
	}
	if empty {
		// cog doesn't generate an envelope type for a struct with no fields (e.g. `response: {}`),
		// but callers expect the named type to exist, so we append an empty struct type ourselves.
		data = append(data, emptyStructGoType(cfg, namerFunc)...)
	}

	formatted, err := format.Source(data)
	if err != nil {
		return nil, err
	}

	return formatted, nil
}

// isEmptyStruct returns true if v is a struct with no regular (non-definition) fields.
func isEmptyStruct(v cue.Value) (bool, error) {
	if v.IncompleteKind() != cue.StructKind {
		return false, nil
	}
	i, err := v.Fields(cue.Definitions(true), cue.Optional(true))
	if err != nil {
		return false, err
	}
	for i.Next() {
		if !i.Selector().IsDefinition() {
			return false, nil
		}
	}
	return true, nil
}

// emptyStructGoType returns the go code for an empty struct type named according to cfg,
// matching what cog would generate for a struct type with fields.
func emptyStructGoType(cfg CUEGoConfig, namerFunc func(string) string) []byte {
	name := cfg.NamePrefix + cfg.Name
	sb := strings.Builder{}
	sb.WriteString("\n")
	fmt.Fprintf(&sb, "type %s struct{}\n\n", name)
	fmt.Fprintf(&sb, "// New%s creates a new %s object.\n", name, name)
	fmt.Fprintf(&sb, "func New%s() *%s {\n\treturn &%s{}\n}\n", name, name, name)
	if namerFunc != nil {
		fmt.Fprintf(&sb, "\n// OpenAPIModelName returns the OpenAPI model name for %s.\n", name)
		fmt.Fprintf(&sb, "func (%s) OpenAPIModelName() string {\n\treturn %q\n}\n", name, namerFunc(name))
	}
	return []byte(sb.String())
}

// SanitizeLabelString strips characters from a string that are not allowed for
// use in a CUE label.
func sanitizeLabelString(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			fallthrough
		case r >= 'A' && r <= 'Z':
			fallthrough
		case r >= '0' && r <= '9':
			fallthrough
		case r == '_':
			return r
		default:
			return -1
		}
	}, s)
}

// exportField makes a field name exported
func exportField(field string) string {
	if len(field) > 0 {
		return strings.ToUpper(field[:1]) + field[1:]
	}
	return strings.ToUpper(field)
}
