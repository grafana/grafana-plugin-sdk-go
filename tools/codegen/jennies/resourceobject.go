package jennies

import (
	"bytes"
	"fmt"
	"go/format"
	"path/filepath"
	"strings"

	"github.com/grafana/codejen"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/templates"
)

type ResourceObjectGenerator struct {
	// OpenAPINamer will be called on each generated type's name to create an OpenAPIModelName() function
	// for the type to implement k8s.io/kube-openapi/pkg/util/OpenAPIModelNamer.
	// If nil, types will not implement OpenAPIModelNamer, which will cause problems with
	// apiservers if using the default apiserver.AppInstaller.
	OpenAPINamer func(OpenAPINamerInfo) string
}

func (*ResourceObjectGenerator) JennyName() string {
	return "ResourceObjectGenerator"
}

func (r *ResourceObjectGenerator) Generate(appManifest *codegen.GroupDefinition) (codejen.Files, error) {
	files := make(codejen.Files, 0, 1)
	for version, kind := range codegen.VersionedKinds(appManifest) {
		if kind.Go != nil {
			continue // GoObjectGenerator
		}
		openAPIName := ""
		if r.OpenAPINamer != nil {
			openAPIName = r.OpenAPINamer(OpenAPINamerInfo{
				TypeName:   kind.Kind,
				ShortGroup: appManifest.Group,
				Version:    version.Name,
				Kind:       kind.Kind,
			})
		}
		b, err := r.generateObjectFile(kind, ToPackageName(version.Name), openAPIName)
		if err != nil {
			return nil, err
		}
		files = append(files, codejen.File{
			RelativePath: filepath.Join(GetGeneratedGoTypePath(appManifest.Group, version.Name), fmt.Sprintf("%s_object_gen.go", strings.ToLower(kind.MachineName))),
			Data:         b,
			From:         []codejen.NamedJenny{r},
		})
	}
	return files, nil
}

func (r *ResourceObjectGenerator) generateObjectFile(kind codegen.VersionedKind, pkg string, openAPIName string) ([]byte, error) {
	typePrefix := exportField(kind.Kind)
	md := templates.ResourceObjectTemplateMetadata{
		Package:          pkg,
		HasSecureValues:  len(kind.SecureValues) > 0,
		TypeName:         kind.Kind,
		SpecTypeName:     typePrefix + "Spec",
		ObjectTypeName:   "Object", // Package is the machine name of the object, so this makes it machinename.Object
		ObjectShortName:  "o",
		Subresources:     make([]templates.SubresourceMetadata, 0),
		OpenAPIModelName: openAPIName,
	}
	it, err := kind.Schema.Fields()
	if err != nil {
		return nil, err
	}
	for it.Next() {
		if it.Selector().String() == "spec" || it.Selector().String() == "metadata" { //nolint:goconst
			continue
		}
		fieldName := exportField(it.Selector().String())
		md.Subresources = append(md.Subresources, templates.SubresourceMetadata{
			Name:     fieldName,
			TypeName: typePrefix + fieldName,
			JSONName: it.Selector().String(),
		})
	}
	b := bytes.Buffer{}
	err = templates.WriteResourceObject(md, &b)
	if err != nil {
		return nil, err
	}
	formatted, err := format.Source(b.Bytes())
	if err != nil {
		return nil, err
	}
	return formatted, nil
}
