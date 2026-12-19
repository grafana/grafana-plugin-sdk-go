// Route normalization moved from grafana/grafana pkg/plugins/definition.
// Copyright Grafana Labs. Licensed under the Apache License, Version 2.0.
package openapi

import (
	"maps"
	"strings"

	sdkapi "github.com/grafana/grafana-plugin-sdk-go/v3/api"
	"k8s.io/kube-openapi/pkg/spec3"
)

const namespacedRoutePrefix = "/namespaces/{namespace}"

func migrateVersionRoutes(version *sdkapi.ManifestVersion) {
	legacy := version.Routes                        //nolint:staticcheck // SA1019: this is where the deprecated routes are migrated.
	version.Routes = sdkapi.ManifestVersionRoutes{} //nolint:staticcheck // SA1019: as above.
	kindRoutes := make([]map[string]spec3.PathProps, len(version.Kinds))
	for i := range version.Kinds {
		kindRoutes[i] = version.Kinds[i].Routes
		version.Kinds[i].Routes = nil
	}
	if len(version.OpenAPI.Paths) > 0 {
		return
	}

	paths := map[string]spec3.PathProps{}
	add := func(prefix string, routes map[string]spec3.PathProps) {
		for path, props := range routes {
			paths[prefix+"/"+strings.TrimPrefix(path, "/")] = props
		}
	}
	add("", legacy.Cluster)
	add(namespacedRoutePrefix, legacy.Namespaced)
	for i := range version.Kinds {
		kind := &version.Kinds[i]
		prefix := "/" + kind.Resource + "/{name}"
		if kind.Scope != "Cluster" {
			prefix = namespacedRoutePrefix + prefix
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
