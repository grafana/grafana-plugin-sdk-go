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
	var files codejen.Files
	add := func(version, name string, data []byte) {
		files = append(files, codejen.File{
			RelativePath: filepath.Join(GetGeneratedGoTypePath(api.Group, version), name), Data: data, From: []codejen.NamedJenny{g},
		})
	}
	for _, version := range api.SortedVersions() {
		beside := version.GoPackageAt(g.PackagePath(api.Group, version.Name))
		openAPI := g.OpenAPIDefinitions && len(version.Kinds) > 0 && !slices.ContainsFunc(version.Kinds, func(k codegen.VersionedKind) bool { return k.Go == nil })
		var kinds []codegen.GoPackageKind
		written := map[string]bool{} // kinds can share a type
		for _, kind := range version.Kinds {
			if kind.Go == nil {
				continue
			}
			names := append([]string{kind.Kind, kind.Kind + "List"}, kind.Go.Models...)
			if beside != nil && openAPI {
				names = append(names, beside.Models...)
			}
			names = slices.DeleteFunc(names, func(name string) bool {
				seen := written[name]
				written[name] = true
				return seen
			})
			md := templates.GoObjectMetadata{
				Package: ToPackageName(version.Name), Kind: kind.Kind, Declared: kind.Go.Package.Declared, SecureMap: len(kind.SecureValues) > 0,
			}
			if spec, ok := kind.Go.Field("spec"); ok {
				md.SpecField = spec.Name
				md.Imports = make(map[string]string)
				md.SpecType = fieldType(spec, md.Imports)
			}
			_, md.HasStatus = kind.Go.Field("status")
			if beside != nil {
				g.completeObject(&md, api.Group, version.Name, names, kind.Go)
				kinds = append(kinds, codegen.GoPackageKind{Kind: kind.Kind, SecureMap: md.SecureMap})
			} else {
				if err := g.checkComplete(api, version.Name, kind); err != nil {
					return nil, err
				}
				md.TypesPackage, md.Aliases = kind.Go.Package.Path, names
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
			add(version.Name, kind.MachineName+"_object_gen.go", data)
		}
		if beside == nil {
			continue
		}
		generated, err := beside.Files(kinds, openAPI)
		if err != nil {
			return nil, err
		}
		for _, name := range slices.Sorted(maps.Keys(generated)) {
			add(version.Name, name, generated[name])
		}
	}
	return files, nil
}

// completeObject adds what the template writes for types in the package itself.
func (g *GoObjectGenerator) completeObject(md *templates.GoObjectMetadata, group, version string, names []string, t *codegen.GoType) {
	if !t.Copyable {
		md.Copied = []string{"", "List"}
	}
	for _, name := range names {
		if !t.Package.Declared[name+".OpenAPIModelName"] {
			md.Models = append(md.Models, templates.GoObjectModel{Type: name, Name: g.OpenAPINamer(OpenAPINamerInfo{
				TypeName: name, ShortGroup: group, Version: version, Kind: md.Kind,
			})})
		}
	}
}

// checkComplete reports a kind whose types are in another package without the methods it needs. The
// methods are there when the author wrote them, or another version is generated in that package.
func (g *GoObjectGenerator) checkComplete(api *codegen.GroupDefinition, version string, kind codegen.VersionedKind) error {
	pkg := kind.Go.Package
	for other, k := range codegen.VersionedKinds(api) {
		if k.Kind == kind.Kind && k.Go != nil && k.Go.Package.Path == pkg.Path && g.PackagePath(api.Group, other.Name) == pkg.Path {
			return nil
		}
	}
	for _, name := range []string{"", ".DeepCopyObject", "List", "List.DeepCopyObject", "List.GetItems", "List.SetItems"} {
		if !pkg.Declared[kind.Kind+name] {
			return fmt.Errorf("kind %s in version %s: its goTypes package %s does not declare %s%s, and generate can add it only in the package it writes, %s: move the types there, or declare it",
				kind.Kind, version, pkg.Path, kind.Kind, name, g.PackagePath(api.Group, version))
		}
	}
	return nil
}

// fieldType qualifies a field type using the imports of the generated file.
// Reuse the template's imports and give other packages a distinct alias per source package.
func fieldType(field codegen.GoTypeField, paths map[string]string) string {
	switch field.ImportPath {
	case "":
		return field.Type
	case "k8s.io/apimachinery/pkg/apis/meta/v1":
		return "metav1." + field.Type
	case "github.com/grafana/grafana-plugin-sdk-go/v3/resource":
		return "resource." + field.Type
	}
	alias, ok := paths[field.ImportPath]
	if !ok {
		alias = "types" + field.Name
		paths[field.ImportPath] = alias
	}
	return alias + "." + field.Type
}
