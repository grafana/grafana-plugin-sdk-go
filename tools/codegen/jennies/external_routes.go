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
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// Keep external documents optional without extending the Version interface for
// parsers that do not support them.
type externalRouteVersion interface {
	ExternalRoutes() codegen.ScopedRoutes
}

func externalRoutes(version codegen.Version) codegen.ScopedRoutes {
	if source, ok := version.(externalRouteVersion); ok {
		return source.ExternalRoutes()
	}
	return codegen.ScopedRoutes{}
}

// Resource paths belong to the kind's routes, whose paths are relative to an
// individual object. Other paths remain version-level custom routes.
func externalKindRoutes(kind sdkmanifest.KindDefinition, source codegen.ScopedRoutes) map[string]spec3.PathProps {
	paths := source.Namespaced
	if kind.ClusterScoped != nil {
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

func mergeExternalVersionRoutes(version *sdkmanifest.VersionDefinition, defs map[string]sdkmanifest.KindDefinition, target *codegen.ScopedRoutes, source codegen.ScopedRoutes) error {
	// Work on copies so repeated generation sees the same imported document.
	source.Cluster = maps.Clone(source.Cluster)
	source.Namespaced = maps.Clone(source.Namespaced)
	for _, kindName := range (sdkmanifest.GroupDefinition{Kinds: defs}).KindNamesForVersion(version.Name) {
		kind := defs[kindName]
		entry := kind.Versions[version.Name]
		paths := externalKindRoutes(kind, source)
		if len(paths) == 0 {
			continue
		}
		var err error
		entry.Routes, err = openapiutil.MergePaths(entry.Routes, paths)
		if err != nil {
			return err
		}
		// Kind route references are resolved against the kind's schema document.
		// As with CUE kind routes, these schemas follow IncludeSchemas.
		if entry.Schema != nil {
			schemas := maps.Clone(entry.Schema.AsOpenAPI3SchemasMap())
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
						return fmt.Errorf("imported schema %q conflicts with schema on kind %s", name, kindName)
					}
				}
				schemas[name] = schema
			}
			entry.Schema, err = sdkmanifest.RawSchemaFromMap(map[string]any{
				"components": map[string]any{"schemas": schemas},
			}, kindName)
			if err != nil {
				return err
			}
		}
		kind.Versions[version.Name] = entry
		remaining := source.Namespaced
		if kind.ClusterScoped != nil {
			remaining = source.Cluster
		}
		for path := range paths {
			delete(remaining, "/"+kind.Resource+"/{name}"+path)
		}
	}
	return mergeExternalRoutes(target, source)
}

func mergeExternalRoutes(target *codegen.ScopedRoutes, source codegen.ScopedRoutes) error {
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
