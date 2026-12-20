package manifestutil

import (
	"maps"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// NormalizeRoutes folds native kind routes into OpenAPI. Explicit OpenAPI paths
// override a kind declaration of the same path; unrelated kind routes are retained.
func NormalizeRoutes(version *sdkapp.ManifestVersion, definitions map[string]sdkapp.KindDefinition) {
	paths := maps.Clone(version.OpenAPI.Paths)
	for i := range version.Kinds {
		kind := version.Kinds[i]
		def := definitions[i]
		prefix := "/" + def.Resource + "/{name}/"
		if def.Namespaced {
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
		version.Kinds[i] = kind
	}
	version.OpenAPI.Paths = paths
}
