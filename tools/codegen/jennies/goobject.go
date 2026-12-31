package jennies

import (
	"bytes"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"golang.org/x/tools/imports"

	"github.com/grafana/codejen"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/templates"
)

// GoObjectGenerator completes the kinds whose types are written in Go: it writes the methods and
// types a kind needs that the author's package does not declare. A version whose types are in another
// package gets aliases of them.
type GoObjectGenerator struct {
	// OpenAPINamer names the OpenAPI model of each type.
	OpenAPINamer func(OpenAPINamerInfo) string
	// PackagePath returns the import path of a version's generated package.
	PackagePath func(shortGroup, version string) string
	// OpenAPIDefinitions writes GetOpenAPIDefinitions, which Grafana's API server reads for the
	// groups it serves itself, for each version whose kinds are all written in Go.
	OpenAPIDefinitions bool
}

func (*GoObjectGenerator) JennyName() string { return "GoObjectGenerator" }

func (g *GoObjectGenerator) Generate(api *codegen.GroupDefinition) (codejen.Files, error) {
	// The kinds that generate completes in the package that declares them.
	completed := map[string]bool{}
	for version, kind := range codegen.VersionedKinds(api) {
		if kind.Go != nil && kind.Go.PackagePath == g.PackagePath(api.Group, version.Name) {
			completed[kind.Go.PackagePath+"."+kind.Kind] = true
		}
	}
	openAPI := map[string]bool{}
	for _, version := range api.SortedVersions() {
		openAPI[version.Name] = g.OpenAPIDefinitions
		for _, kind := range version.Kinds {
			openAPI[version.Name] = openAPI[version.Name] && kind.Go != nil
		}
	}
	var files codejen.Files
	packages := map[string]*codegen.GoPackage{} // by version
	kinds := map[string][]codegen.GoPackageKind{}
	written := map[string]bool{} // by version and type: kinds can share a type
	for version, kind := range codegen.VersionedKinds(api) {
		t := kind.Go
		if t == nil {
			continue
		}
		first := func(name string) bool {
			key := version.Name + "/" + name
			seen := written[key]
			written[key] = true
			return !seen
		}
		md := templates.GoObjectMetadata{
			Package: ToPackageName(version.Name), Kind: kind.Kind, Declared: t.Declared,
		}
		if spec, ok := t.Field("spec"); ok {
			md.SpecType = spec.Type
		}
		_, md.HasStatus = t.Field("status")
		md.SecureMap = len(kind.SecureValues) > 0
		if t.PackagePath == g.PackagePath(api.Group, version.Name) {
			if !t.Copyable {
				md.Copied = []string{"", "List"}
			}
			models := append([]string{kind.Kind, kind.Kind + "List"}, t.Models...)
			if openAPI[version.Name] {
				models = append(models, t.Package.Tagged...)
			}
			packages[version.Name] = t.Package
			kinds[version.Name] = append(kinds[version.Name], codegen.GoPackageKind{Kind: kind.Kind, SecureMap: md.SecureMap})
			for _, name := range models {
				if first(name) && !t.Declared[name+".OpenAPIModelName"] {
					md.Models = append(md.Models, templates.GoObjectModel{Type: name, Name: g.OpenAPINamer(OpenAPINamerInfo{
						TypeName: name, ShortGroup: api.Group, Version: version.Name, Kind: kind.Kind,
					})})
				}
			}
		} else {
			if !completed[t.PackagePath+"."+kind.Kind] {
				for _, name := range []string{"", ".DeepCopyObject", "List", "List.DeepCopyObject", "List.GetItems", "List.SetItems"} {
					if !t.Declared[kind.Kind+name] {
						return nil, fmt.Errorf("kind %s in version %s: %s does not declare %s%s, and generate writes to %s: declare it, or add a version generated beside the types",
							kind.Kind, version.Name, t.PackagePath, kind.Kind, name, g.PackagePath(api.Group, version.Name))
					}
				}
			}
			md.TypesPackage = t.PackagePath
			for _, name := range append([]string{kind.Kind, kind.Kind + "List"}, t.Models...) {
				if first(name) {
					md.Aliases = append(md.Aliases, name)
				}
			}
		}
		var b bytes.Buffer
		if err := templates.WriteGoObject(md, &b); err != nil {
			return nil, err
		}
		// Which imports the file needs depends on what the package declares.
		data, err := imports.Process("", b.Bytes(), &imports.Options{Comments: true, TabIndent: true, TabWidth: 8})
		if err != nil {
			return nil, err
		}
		files = append(files, codejen.File{
			RelativePath: filepath.Join(GetGeneratedGoTypePath(api.Group, version.Name), kind.MachineName+"_object_gen.go"),
			Data:         data,
			From:         []codejen.NamedJenny{g},
		})
	}
	for _, version := range slices.Sorted(maps.Keys(packages)) {
		generated, err := packages[version].Files(kinds[version], openAPI[version])
		if err != nil {
			return nil, err
		}
		for _, name := range slices.Sorted(maps.Keys(generated)) {
			files = append(files, codejen.File{
				RelativePath: filepath.Join(GetGeneratedGoTypePath(api.Group, version), name),
				Data:         generated[name],
				From:         []codejen.NamedJenny{g},
			})
		}
	}
	return files, nil
}
