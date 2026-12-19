package manifestutil

import (
	"maps"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// NormalizeRoutes folds native kind routes into OpenAPI. Explicit OpenAPI paths
// override a kind declaration of the same path; unrelated kind routes are retained.
func NormalizeRoutes(version *sdkapp.ManifestVersion) {
	paths := maps.Clone(version.OpenAPI.Paths)
	for i := range version.Kinds {
		kind := &version.Kinds[i]
		prefix := "/" + kind.Resource + "/{name}/"
		if kind.Scope != "Cluster" {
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
	}
	version.OpenAPI.Paths = paths
}

// LegacyRoutes is used only while decoding old AppManifest documents.
type LegacyRoutes struct {
	Namespaced map[string]spec3.PathProps
	Cluster    map[string]spec3.PathProps
	Schemas    map[string]spec.Schema
}

// NormalizeLegacyRoutes folds old wire routes into the runtime OpenAPI document.
func NormalizeLegacyRoutes(version *sdkapp.ManifestVersion, legacy LegacyRoutes) {
	kindRoutes := make([]map[string]spec3.PathProps, len(version.Kinds))
	for i := range version.Kinds {
		kindRoutes[i] = version.Kinds[i].Routes
		version.Kinds[i].Routes = nil
	}
	if len(version.OpenAPI.Paths) > 0 {
		return
	}
	paths := make(map[string]spec3.PathProps)
	add := func(prefix string, routes map[string]spec3.PathProps) {
		for path, props := range routes {
			paths[prefix+"/"+strings.TrimPrefix(path, "/")] = props
		}
	}
	add("", legacy.Cluster)
	add("/namespaces/{namespace}", legacy.Namespaced)
	for i, kind := range version.Kinds {
		prefix := "/" + kind.Resource + "/{name}"
		if kind.Scope != "Cluster" {
			prefix = "/namespaces/{namespace}" + prefix
		}
		add(prefix, kindRoutes[i])
	}
	if len(paths) > 0 {
		version.OpenAPI.Paths = paths
	}
	if len(legacy.Schemas) > 0 {
		schemas := maps.Clone(legacy.Schemas)
		maps.Copy(schemas, version.OpenAPI.Components.Schemas)
		version.OpenAPI.Components.Schemas = schemas
	}
}
