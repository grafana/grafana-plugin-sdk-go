package manifest

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
)

// RawSchema holds the named OpenAPI schemas for a resource or health details.
type RawSchema struct {
	raw map[string]any
}

// RawSchemaFromMap accepts an OpenAPI document or its components.schemas map.
// A nonempty map must contain kindName. The result shares the input schemas.
func RawSchemaFromMap(openAPISchema map[string]any, kindName string) (*RawSchema, error) {
	schemas, err := schemaMap(openAPISchema)
	if err != nil {
		return nil, err
	}
	if _, ok := schemas[kindName]; !ok && len(schemas) > 0 {
		return nil, fmt.Errorf("kind %q not found in map openAPI components", kindName)
	}
	return &RawSchema{raw: schemas}, nil
}

// AsOpenAPI3SchemasMap returns the underlying components.schemas map.
func (s *RawSchema) AsOpenAPI3SchemasMap() map[string]any {
	return s.raw
}

func (s *RawSchema) UnmarshalJSON(data []byte) error {
	var doc map[string]any
	if err := json.Unmarshal(data, &doc, jsonv1.DefaultOptionsV1()); err != nil {
		return err
	}
	schemas, err := schemaMap(doc)
	if err != nil {
		return err
	}
	s.raw = schemas
	return nil
}

func (s *RawSchema) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.raw, jsonv1.DefaultOptionsV1())
}

func schemaMap(doc map[string]any) (map[string]any, error) {
	value, ok := doc["components"]
	if !ok {
		return doc, nil
	}
	components, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("'components' in an OpenAPI document must be an object")
	}
	value, ok = components["schemas"]
	if !ok {
		return map[string]any{}, nil
	}
	schemas, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("'components.schemas' in an OpenAPI document must be an object")
	}
	return schemas, nil
}
