package manifestutil

import (
	"maps"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// NormalizeRoutes folds native kind routes into OpenAPI. Explicit OpenAPI paths
// override a kind declaration of the same path; unrelated kind routes are retained.
func NormalizeRoutes(version *sdkmanifest.VersionDefinition, definitions map[string]sdkmanifest.KindDefinition) {
	paths := maps.Clone(version.OpenAPI.Paths)
	for _, def := range definitions {
		kind := def.Versions[version.Name]
		if len(kind.Routes) == 0 {
			continue
		}
		prefix := "/" + def.Resource + "/{name}/"
		if def.ClusterScoped == nil {
			prefix = "/namespaces/{namespace}" + prefix
		}
		for path, props := range kind.Routes {
			path = prefix + strings.TrimPrefix(path, "/")
			if _, exists := paths[path]; !exists {
				if paths == nil {
					paths = make(map[string]spec3.PathProps)
				}
				paths[path] = props
			}
		}
		kind.Routes = nil
		def.Versions[version.Name] = kind
	}
	version.OpenAPI.Paths = paths
}
