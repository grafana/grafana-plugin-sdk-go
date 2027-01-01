package jennies

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// routeSchemaSet collects the route schemas of a version into the single
// components.schemas map, tracking which kind or version defined each name.
type routeSchemaSet struct {
	schemas map[string]spec.Schema
	owners  map[string]string
}

func newRouteSchemaSet() *routeSchemaSet {
	return &routeSchemaSet{
		schemas: make(map[string]spec.Schema),
		owners:  make(map[string]string),
	}
}

// add returns an error if name is already defined by another owner with a different schema.
func (s *routeSchemaSet) add(owner, name string, schema spec.Schema) error {
	if existing, ok := s.schemas[name]; ok && s.owners[name] != owner {
		existingJSON, err := json.Marshal(existing, jsonv1.DefaultOptionsV1())
		if err != nil {
			return err
		}
		schemaJSON, err := json.Marshal(schema, jsonv1.DefaultOptionsV1())
		if err != nil {
			return err
		}
		if !bytes.Equal(existingJSON, schemaJSON) {
			return fmt.Errorf("custom route schema %q is defined differently by %s and %s; move the shared type to the inline openapi.components.schemas section", name, s.owners[name], owner)
		}
		return nil
	}
	s.schemas[name] = schema
	s.owners[name] = owner
	return nil
}

// buildVersionOpenAPI collects custom routes at paths relative to the version root.
func buildVersionOpenAPI(version *sdkmanifest.VersionDefinition, routes codegen.ScopedRoutes, kindRouteSchemas *routeSchemaSet) error {
	paths := make(map[string]spec3.PathProps)
	add := func(prefix string, routes map[string]spec3.PathProps) error {
		for _, path := range slices.Sorted(maps.Keys(routes)) {
			props := routes[path]
			fullPath := prefix + "/" + strings.TrimPrefix(path, "/")
			if _, exists := paths[fullPath]; exists {
				return fmt.Errorf("conflicting route declarations for %q", fullPath)
			}
			// Version routes are relative to their scope, so their implicit path
			// parameters must be declared when exposing version-relative paths.
			props.Parameters = slices.Clone(props.Parameters)
			for _, name := range []string{"namespace", "name"} {
				if !strings.Contains(fullPath, "{"+name+"}") || slices.ContainsFunc(props.Parameters, func(p *spec3.Parameter) bool {
					return p != nil && p.In == "path" && p.Name == name
				}) {
					continue
				}
				props.Parameters = append(props.Parameters, &spec3.Parameter{
					Name: name, In: "path", Required: true,
					Schema: &spec.Schema{Type: []string{"string"}}})
			}
			paths[fullPath] = props
		}
		return nil
	}
	if err := add("", routes.Cluster); err != nil {
		return err
	}
	if err := add("/namespaces/{namespace}", routes.Namespaced); err != nil {
		return err
	}
	for name, schema := range routes.Schemas {
		if err := kindRouteSchemas.add("version "+version.Name+" routes", name, schema); err != nil {
			return err
		}
	}
	version.OpenAPI = sdkmanifest.VersionOpenAPI{
		Paths:      paths,
		Components: sdkmanifest.OpenAPIComponents{Schemas: kindRouteSchemas.schemas},
	}
	return nil
}

// kindResourceSchemas returns the components that describe the resource of a kind, as the standard
// Kubernetes calls for it return it, which a route can reference with ResponseKind. The component
// named for the kind is the resource, with its apiVersion, kind and metadata. What it references of
// the kind's schema, such as its spec, is a component named for the kind and the schema, such as
// Foo.spec, so that the kinds of a version do not share the names of their fields.
func kindResourceSchemas(vk codegen.VersionedKind) (map[string]spec.Schema, error) {
	raw := make(map[string]any)
	if err := kindOpenAPISchemas(vk, raw); err != nil {
		return nil, fmt.Errorf("schema of kind %s: %w", vk.Kind, err)
	}
	schemas := make(map[string]spec.Schema, len(raw))
	for name, value := range raw {
		parsed, err := specSchema(value)
		if err != nil {
			return nil, fmt.Errorf("schema %s of kind %s: %w", name, vk.Kind, err)
		}
		schema := *parsed
		schema.SchemaProps = prefixReferences(schema.SchemaProps, vk.Kind+".", map[string]spec.SchemaProps{})
		if name != vk.Kind {
			schemas[vk.Kind+"."+name] = schema
			continue
		}
		schema.Type = []string{"object"}
		schema.Properties[keyAPIVersion] = apiVersionPropSchema
		schema.Properties[keyKind] = kindPropSchema
		schema.Properties[keyMetadata] = objectMetaPropSchema
		schema.Required = append([]string{keyAPIVersion, keyKind, keyMetadata}, schema.Required...)
		schemas[vk.Kind] = schema
	}
	return schemas, nil
}

func specSchema(value any) (*spec.Schema, error) {
	b, err := json.Marshal(value, jsonv1.DefaultOptionsV1())
	if err != nil {
		return nil, err
	}
	var schema spec.Schema
	return &schema, json.Unmarshal(b, &schema, jsonv1.DefaultOptionsV1())
}

// addGoRouteSchemas adds the schemas of the Go types that a version's routes use. They are the
// version's components, and not in a kind's schema: routes of several kinds can share a type.
func addGoRouteSchemas(version *codegen.Version, schemas *routeSchemaSet) error {
	for route := range version.AllRoutes() {
		// A type of query parameters is not a component: each field is a parameter.
		for _, t := range []*codegen.GoPayload{route.Go.Body, route.Go.Response} {
			if t == nil {
				continue
			}
			for _, name := range slices.Sorted(maps.Keys(t.Schemas)) {
				schema, err := specSchema(t.Schemas[name])
				if err != nil {
					return fmt.Errorf("schema %s of Go type %s: %w", name, t.Name, err)
				}
				if err := schemas.add("Go types of version "+version.Name, name, *schema); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// routeResponseKinds are the kinds of a version that its routes return with ResponseKind, or that
// the Go types of its routes hold, by name.
func routeResponseKinds(version *codegen.Version) (map[string]codegen.VersionedKind, error) {
	names := map[string]struct{}{}
	for route := range version.AllRoutes() {
		if route.ResponseKind != "" {
			names[route.ResponseKind] = struct{}{}
		}
		for _, t := range []*codegen.GoPayload{route.Go.Body, route.Go.Response} {
			if t != nil {
				for _, kind := range t.Kinds {
					names[kind] = struct{}{}
				}
			}
		}
	}
	kinds := make(map[string]codegen.VersionedKind, len(names))
	for name := range names {
		i := slices.IndexFunc(version.Kinds, func(k codegen.VersionedKind) bool { return k.Kind == name })
		if i < 0 {
			return nil, fmt.Errorf("a route has responseKind %q, which is not a kind of version %s", name, version.Name)
		}
		kinds[name] = version.Kinds[i]
	}
	return kinds, nil
}
