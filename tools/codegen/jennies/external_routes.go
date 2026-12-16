package jennies

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/internal/openapiutil"
	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// Keep external documents optional without extending the Version interface for
// parsers that do not support them.
type externalRouteVersion interface {
	ExternalRoutes() app.ManifestVersionRoutes //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
}

func externalRoutes(version codegen.Version) app.ManifestVersionRoutes { //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
	if source, ok := version.(externalRouteVersion); ok {
		return source.ExternalRoutes()
	}
	return app.ManifestVersionRoutes{} //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
}

// Resource paths belong to the kind's routes, whose paths are relative to an
// individual object. Other paths remain version-level custom routes.
func externalKindRoutes(kind app.ManifestVersionKind, source app.ManifestVersionRoutes) map[string]spec3.PathProps { //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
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

func mergeExternalVersionRoutes(version *app.ManifestVersion, source app.ManifestVersionRoutes) error { //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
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
			kind.Schema, err = app.VersionSchemaFromMap(map[string]any{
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

func mergeExternalRoutes(target *app.ManifestVersionRoutes, source app.ManifestVersionRoutes) error { //nolint:staticcheck // ManifestVersionRoutes is deprecated; imported routes still use it until manifests read openapi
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

// Imported operations have no generated request/response types. Exclude them
// from Go associations, including operations that override a CUE definition.
func manifestTypeVersions(manifest codegen.AppManifest, data *app.ManifestData) ([]app.ManifestVersion, map[string]bool) {
	versions := make([]app.ManifestVersion, len(data.Versions))
	copy(versions, data.Versions)
	imported := make(map[string]bool)
	for idx, version := range manifest.Versions() {
		routes := externalRoutes(version)
		if len(routes.Cluster)+len(routes.Namespaced)+len(routes.Schemas) == 0 {
			continue
		}
		imported[version.Name()] = true
		versions[idx].Kinds = slices.Clone(versions[idx].Kinds)
		for kindIdx := range versions[idx].Kinds {
			kind := &versions[idx].Kinds[kindIdx]
			kind.Routes = withoutExternalOperations(kind.Routes, externalKindRoutes(*kind, routes))
		}
		versionRoutes := &versions[idx].Routes //nolint:staticcheck // Routes is deprecated but still drives generated Go associations
		versionRoutes.Cluster = withoutExternalOperations(versionRoutes.Cluster, routes.Cluster)
		versionRoutes.Namespaced = withoutExternalOperations(versionRoutes.Namespaced, routes.Namespaced)
	}
	return versions, imported
}

func withoutExternalOperations(paths, external map[string]spec3.PathProps) map[string]spec3.PathProps {
	result := maps.Clone(paths)
	for path, source := range external {
		props := result[path]
		targets := []**spec3.Operation{&props.Get, &props.Put, &props.Post, &props.Delete, &props.Options, &props.Head, &props.Patch, &props.Trace}
		operations := []*spec3.Operation{source.Get, source.Put, source.Post, source.Delete, source.Options, source.Head, source.Patch, source.Trace}
		for idx, op := range operations {
			if op != nil {
				*targets[idx] = nil
			}
		}
		if len(getRouteNames(&props)) == 0 && props.Trace == nil {
			delete(result, path)
			continue
		}
		result[path] = props
	}
	return result
}
