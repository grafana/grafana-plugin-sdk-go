package manifest

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"k8s.io/kube-openapi/pkg/validation/spec"
)

// RawSchema contains named OpenAPI schemas, keyed as in components.schemas.
type RawSchema map[string]any

// RawSchemaFromMap checks the named schemas and shares the supplied map.
// An empty map represents generation without schemas, as a nil schema does.
func RawSchemaFromMap(schemas map[string]any, kindName string) (*RawSchema, error) {
	s := RawSchema(schemas)
	if err := s.validate(kindName); err != nil {
		return nil, err
	}
	return &s, nil
}

// DataSource manifests describe only spec.jsonData. Older manifests have a full DataSource root.
func (s RawSchema) rootName(kind string) string {
	if kind == "DataSource" && s[kind] == nil {
		return "DataSourceJsonData"
	}
	return kind
}

func (s RawSchema) validate(kind string) error {
	root := s.rootName(kind)
	if kind == "DataSource" && s[kind] != nil && s["DataSourceJsonData"] != nil {
		return fmt.Errorf("DataSourceJsonData and DataSource cannot both be declared")
	}
	if _, ok := s[root]; !ok && len(s) > 0 {
		return fmt.Errorf("schemas must contain an entry named %q", root)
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

// DefaultSchema returns the schema of a kind version that declares none: an object with a required
// spec that holds any JSON object. As for every kind, the API server adds apiVersion, kind and
// metadata.
func DefaultSchema(kind string) *RawSchema {
	return &RawSchema{kind: map[string]any{
		"type":     "object",
		"required": []string{"spec"},
		"properties": map[string]any{
			"spec": map[string]any{"type": "object", "additionalProperties": true},
		},
	}}
}

// IsDefault reports whether s describes the objects that DefaultSchema(kind) does: an object
// whose only property is a spec that holds any JSON object, possibly by reference to another
// schema in s. The spec need not be listed as required. For DataSource, an open jsonData object is the default.
// A nil or empty s is the default.
func (s *RawSchema) IsDefault(kind string) bool {
	if s == nil || len(*s) == 0 {
		return true
	}
	schemas, err := s.jsonValues()
	if err != nil {
		return false
	}
	name := s.rootName(kind)
	used := map[string]bool{name: true}
	root, ok := resolveSchema(schemas, schemas[name], used)
	if name != kind {
		// The shared spec already declares jsonData as an open object.
		return ok && len(used) == len(schemas) && (isOpenObject(root) ||
			onlyKeys(root, "type") && objectType(root, false))
	}
	if !ok || !onlyKeys(root, "type", "properties", "required") || !objectType(root, false) {
		return false
	}
	if required, ok := root["required"]; ok && !reflect.DeepEqual(required, []any{"spec"}) {
		return false
	}
	props, _ := root["properties"].(map[string]any)
	if len(props) != 1 {
		return false
	}
	spec, ok := resolveSchema(schemas, props["spec"], used)
	return ok && len(used) == len(schemas) && isOpenObject(spec)
}

func isOpenObject(spec map[string]any) bool {
	if !onlyKeys(spec, "type", "additionalProperties", "x-kubernetes-preserve-unknown-fields") || !objectType(spec, true) {
		return false
	}
	// Kubernetes drops the fields an object schema does not declare unless it is open.
	open, hasOpen := spec["additionalProperties"]
	preserve, hasPreserve := spec["x-kubernetes-preserve-unknown-fields"]
	return (hasOpen || hasPreserve) && (!hasPreserve || preserve == true) &&
		(!hasOpen || open == true || reflect.DeepEqual(open, map[string]any{}))
}

// validateKind checks the object root or the plugin-defined DataSource settings.
func (s RawSchema) validateKind(kind string) error {
	if len(s) == 0 {
		return nil
	}
	schemas, err := s.jsonValues()
	if err != nil {
		return err
	}
	name := s.rootName(kind)
	root, ok := resolveSchema(schemas, schemas[name], map[string]bool{})
	if !ok || !objectType(root, false) {
		return fmt.Errorf("schema %q must be an object", name)
	}
	if name != kind {
		return nil
	}
	if props, _ := root["properties"].(map[string]any); props["spec"] == nil {
		return fmt.Errorf("schema %q must have a spec property", kind)
	}
	return nil
}

// jsonValues returns the schemas as decoded JSON, whichever Go types hold them.
func (s RawSchema) jsonValues() (map[string]any, error) {
	raw, err := json.Marshal(map[string]any(s))
	if err != nil {
		return nil, err
	}
	var schemas map[string]any
	return schemas, json.Unmarshal(raw, &schemas)
}

// resolveSchema follows references to other schemas in schemas, recording each in used.
func resolveSchema(schemas map[string]any, value any, used map[string]bool) (map[string]any, bool) {
	for range len(schemas) + 1 {
		m, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		ref, ok := m["$ref"].(string)
		if !ok {
			return m, true
		}
		name, ok := strings.CutPrefix(ref, "#/components/schemas/")
		if !ok || len(m) != 1 {
			return nil, false
		}
		used[name] = true
		value = schemas[name]
	}
	return nil, false // a cycle of references
}

// objectType reports whether schema's type is object, or, unless required, not set.
func objectType(schema map[string]any, required bool) bool {
	switch t := schema["type"].(type) {
	case nil:
		return !required
	case string:
		return t == "object"
	case []any:
		return len(t) == 1 && t[0] == "object"
	}
	return false
}

func onlyKeys(m map[string]any, keys ...string) bool {
	for k := range m {
		if !slices.Contains(keys, k) {
			return false
		}
	}
	return true
}
