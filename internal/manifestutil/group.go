package manifestutil

import (
	"fmt"

	pluginapi "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/pluginmanifest/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// GroupSpec prepares an independent v1alpha1 group for JSON output, including
// extension values on both version and kind routes.
func GroupSpec(api manifest.GroupDefinition) (*pluginapi.GroupDefinition, error) {
	api = api.DeepCopy()
	spec, err := pluginapi.GroupDefinitionFromManifest(api)
	if err != nil {
		return nil, err
	}
	for i, version := range api.Versions {
		if spec.Versions[i].Openapi != nil {
			RestoreOperationExtensions(spec.Versions[i].Openapi.Paths, version.OpenAPI.Paths)
		}
	}
	for name, def := range api.Kinds {
		for version, kind := range def.Versions {
			if len(kind.Routes) == 0 {
				continue
			}
			paths, err := PathsToMap(kind.Routes)
			if err != nil {
				return nil, fmt.Errorf("version %q kind %q routes: %w", version, name, err)
			}
			entry := spec.Kinds[name].Versions[version]
			entry.Routes = paths
			spec.Kinds[name].Versions[version] = entry
		}
	}
	return spec, nil
}
