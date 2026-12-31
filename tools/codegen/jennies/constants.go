package jennies

import (
	"bytes"
	"go/format"
	"path/filepath"

	"github.com/grafana/codejen"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/templates"
)

// Constants is a Jenny which creates package-wide exported constants
type Constants struct {
	// PackagePath returns the import path of a version's generated package. It is needed for kinds
	// whose types are written in Go, whose package can declare the same constants.
	PackagePath func(shortGroup, version string) string
}

func (*Constants) JennyName() string {
	return "ConstantsGenerator"
}

func (c *Constants) Generate(appManifest *codegen.GroupDefinition) (codejen.Files, error) {
	files := make(codejen.Files, 0, len(appManifest.Versions))
	for _, v := range appManifest.SortedVersions() {
		if len(v.Kinds) == 0 {
			continue
		}
		declared := map[string]bool{}
		for _, kind := range v.Kinds {
			if kind.Go != nil && c.PackagePath != nil && kind.Go.PackagePath == c.PackagePath(appManifest.Group, v.Name) {
				declared = kind.Go.Declared
			}
		}
		if declared["APIGroup"] && declared["APIVersion"] && declared["GroupVersion"] {
			continue
		}
		b := bytes.Buffer{}
		err := templates.WriteConstantsFile(templates.ConstantsMetadata{
			Package:  ToPackageName(v.Name),
			Group:    appManifest.FullGroup,
			Version:  v.Name,
			Declared: declared,
		}, &b)
		if err != nil {
			return nil, err
		}
		formatted, err := format.Source(b.Bytes())
		if err != nil {
			return nil, err
		}
		files = append(files, codejen.File{
			RelativePath: filepath.Join(GetGeneratedGoTypePath(appManifest.Group, v.Name), "constants_gen.go"),
			From:         []codejen.NamedJenny{c},
			Data:         formatted,
		})
	}
	return files, nil
}
