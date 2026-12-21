package manifest

import (
	"fmt"
	"maps"
	"slices"

	"k8s.io/kube-openapi/pkg/validation/spec"
)

// RawSchema contains named OpenAPI schemas, keyed as in components.schemas.
type RawSchema map[string]any

// RawSchemaFromMap checks the named schemas and shares the supplied map.
// An empty map represents generation without schemas.
func RawSchemaFromMap(schemas map[string]any, kindName string) (*RawSchema, error) {
	s := RawSchema(schemas)
	if err := s.validate(kindName); err != nil {
		return nil, err
	}
	return &s, nil
}

func (s RawSchema) validate(kind string) error {
	if _, ok := s[kind]; !ok && len(s) > 0 {
		return fmt.Errorf("schemas must contain an entry named %q", kind)
	}
	for _, name := range slices.Sorted(maps.Keys(s)) {
		switch schema := s[name].(type) {
		case map[string]any:
			if schema != nil {
				continue
			}
		case spec.Schema:
			continue
		case *spec.Schema:
			if schema != nil {
				continue
			}
		}
		return fmt.Errorf("schema %q must be an object", name)
	}
	return nil
}

// AsOpenAPI3SchemasMap returns the underlying components.schemas map.
func (s RawSchema) AsOpenAPI3SchemasMap() map[string]any { return s }
