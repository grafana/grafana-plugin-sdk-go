package jennies

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"maps"
	"reflect"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/internal/openapiutil"
	sdkapi "github.com/grafana/grafana-plugin-sdk-go/v3/api"
)

// Keep external documents optional without extending the Version interface for
// parsers that do not support them.
type externalRouteVersion interface {
	ExternalRoutes() sdkapi.ManifestVersionRoutes //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
}

func externalRoutes(version codegen.Version) sdkapi.ManifestVersionRoutes { //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
	if source, ok := version.(externalRouteVersion); ok {
		return source.ExternalRoutes()
	}
	return sdkapi.ManifestVersionRoutes{} //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
}

// Resource paths belong to the kind's routes, whose paths are relative to an
// individual object. Other paths remain version-level custom routes.
func externalKindRoutes(kind sdkapi.ManifestVersionKind, source sdkapi.ManifestVersionRoutes) map[string]spec3.PathProps { //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
	paths := source.Namespaced
	if kind.Scope == "Cluster" {
		paths = source.Cluster
	}
	prefix := "/" + kind.Resource + "/{name}"
	result := make(map[string]spec3.PathProps)
	for path, props := range paths {
		if strings.HasPrefix(path, prefix+"/") {
			result[strings.TrimPrefix(path, prefix)] = props
		}
	}
	return result
}

func mergeExternalVersionRoutes(version *sdkapi.ManifestVersion, source sdkapi.ManifestVersionRoutes) error { //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
	// Work on copies so repeated generation sees the same imported document.
	source.Cluster = maps.Clone(source.Cluster)
	source.Namespaced = maps.Clone(source.Namespaced)
	for idx := range version.Kinds {
		kind := &version.Kinds[idx]
		paths := externalKindRoutes(*kind, source)
		if len(paths) == 0 {
			continue
		}
		var err error
		kind.Routes, err = openapiutil.MergePaths(kind.Routes, paths)
		if err != nil {
			return err
		}
		// Kind route references are resolved against the kind's schema document.
		// As with CUE kind routes, these schemas follow IncludeSchemas.
		if kind.Schema != nil {
			schemas := maps.Clone(kind.Schema.AsOpenAPI3SchemasMap())
			for name, schema := range source.Schemas {
				if existing, ok := schemas[name]; ok {
					existingJSON, err := json.Marshal(existing, jsonv1.DefaultOptionsV1())
					if err != nil {
						return err
					}
					schemaJSON, err := json.Marshal(schema, jsonv1.DefaultOptionsV1())
					if err != nil {
						return err
					}
					// Compare JSON values, since kind schemas may use maps while
					// imported schemas use structs with a different field order.
					var existingValue, importedValue any
					if err := json.Unmarshal(existingJSON, &existingValue, jsonv1.DefaultOptionsV1()); err != nil {
						return err
					}
					if err := json.Unmarshal(schemaJSON, &importedValue, jsonv1.DefaultOptionsV1()); err != nil {
						return err
					}
					if !reflect.DeepEqual(existingValue, importedValue) {
						return fmt.Errorf("imported schema %q conflicts with schema on kind %s", name, kind.Kind)
					}
				}
				schemas[name] = schema
			}
			kind.Schema, err = sdkapi.VersionSchemaFromMap(map[string]any{
				"components": map[string]any{"schemas": schemas},
			}, kind.Kind)
			if err != nil {
				return err
			}
		}
		remaining := source.Namespaced
		if kind.Scope == "Cluster" {
			remaining = source.Cluster
		}
		for path := range paths {
			delete(remaining, "/"+kind.Resource+"/{name}"+path)
		}
	}
	return mergeExternalRoutes(&version.Routes, source) //nolint:staticcheck // Routes is deprecated but still emitted alongside OpenAPI
}

func mergeExternalRoutes(target *sdkapi.ManifestVersionRoutes, source sdkapi.ManifestVersionRoutes) error { //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
	var err error
	target.Cluster, err = openapiutil.MergePaths(target.Cluster, source.Cluster)
	if err != nil {
		return err
	}
	target.Namespaced, err = openapiutil.MergePaths(target.Namespaced, source.Namespaced)
	if err != nil {
		return err
	}
	if len(source.Schemas) > 0 {
		if target.Schemas == nil {
			target.Schemas = make(map[string]spec.Schema)
		}
		maps.Copy(target.Schemas, source.Schemas)
	}
	return nil
}
