package manifestutil

import (
	"maps"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// LegacyRoutes is used only while decoding old AppManifest documents.
type LegacyRoutes struct {
	Namespaced map[string]spec3.PathProps
	Cluster    map[string]spec3.PathProps
	Schemas    map[string]spec.Schema
}

// NormalizeLegacyRoutes folds old wire routes into the runtime OpenAPI document.
func NormalizeLegacyRoutes(version *sdkapp.ManifestVersion, legacy LegacyRoutes, defs map[string]sdkapp.KindDefinition) {
	kindRoutes := make(map[string]map[string]spec3.PathProps, len(version.Kinds))
	for i := range version.Kinds {
		kindRoutes[i] = version.Kinds[i].Routes
		k := version.Kinds[i]
		k.Routes = nil
		version.Kinds[i] = k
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
	for i := range version.Kinds {
		kind := defs[i]
		prefix := "/" + kind.Resource + "/{name}"
		if kind.Namespaced {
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
