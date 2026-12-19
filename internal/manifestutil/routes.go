package manifestutil

import (
	"maps"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// NormalizeRoutes follows Grafana's deprecated-route migration:
// existing OpenAPI paths are authoritative; otherwise move legacy routes and
// schemas into OpenAPI, with existing component schemas taking precedence.
func NormalizeRoutes(version *sdkapp.ManifestVersion) {
	legacy := version.Routes                        //nolint:staticcheck // Normalize deprecated input at the loader boundary.
	version.Routes = sdkapp.ManifestVersionRoutes{} //nolint:staticcheck // Clear deprecated input after conversion.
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
