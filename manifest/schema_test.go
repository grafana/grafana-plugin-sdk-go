package manifest

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

func TestRawSchemaFromMap(t *testing.T) {
	schemas := map[string]any{"Foo": map[string]any{"type": "object"}}
	s, err := RawSchemaFromMap(schemas, "Foo")
	require.NoError(t, err)
	raw, err := json.Marshal(s)
	require.NoError(t, err)
	require.JSONEq(t, `{"Foo":{"type":"object"}}`, string(raw))
	for _, invalid := range []map[string]any{
		{"components": map[string]any{"schemas": schemas}},
		{"spec": map[string]any{}}, {"Foo": nil}, {"Foo": 42}, {"Foo": map[string]any{}, "Other": false},
	} {
		_, err = RawSchemaFromMap(invalid, "Foo")
		require.Error(t, err)
	}
	_, err = RawSchemaFromMap(map[string]any{}, "Foo")
	require.NoError(t, err)
}

func TestDefaultSchema(t *testing.T) {
	open := map[string]any{"type": "object", "additionalProperties": true}
	for _, tc := range []struct {
		name    string
		schemas map[string]any
		want    bool
	}{
		{"empty", map[string]any{}, true},
		{"default", map[string]any(*DefaultSchema("Foo")), true},
		{"generated", map[string]any{
			"Foo":  map[string]any{"properties": map[string]any{"spec": map[string]any{"$ref": "#/components/schemas/spec"}}, "required": []string{"spec"}},
			"spec": open,
		}, true},
		{"spec not required", map[string]any{"Foo": map[string]any{"type": "object", "properties": map[string]any{"spec": open}}}, true},
		{"other required", map[string]any{"Foo": map[string]any{"required": []string{"spec", "status"}, "properties": map[string]any{"spec": open}}}, false},
		{"preserved", map[string]any{"Foo": map[string]any{"properties": map[string]any{
			"spec": map[string]any{"type": "object", "x-kubernetes-preserve-unknown-fields": true},
		}}}, true},
		{"closed spec", map[string]any{"Foo": map[string]any{"properties": map[string]any{"spec": map[string]any{"type": "object"}}}}, false},
		{"spec fields", map[string]any{"Foo": map[string]any{"properties": map[string]any{
			"spec": map[string]any{"type": "object", "additionalProperties": true, "properties": map[string]any{"title": map[string]any{"type": "string"}}},
		}}}, false},
		{"status", map[string]any{"Foo": map[string]any{"properties": map[string]any{"spec": open, "status": open}}}, false},
		{"other schema", map[string]any{"Foo": map[string]any{"properties": map[string]any{"spec": open}}, "Bar": open}, false},
		{"described", map[string]any{"Foo": map[string]any{"description": "A foo.", "properties": map[string]any{"spec": open}}}, false},
	} {
		s := RawSchema(tc.schemas)
		require.Equal(t, tc.want, s.IsDefault("Foo"), tc.name)
	}
	require.True(t, (*RawSchema)(nil).IsDefault("Foo"))
	require.Equal(t, DefaultSchema("Foo"), VersionedKindDefinition{}.SchemaOrDefault("Foo"))
	schema := DefaultSchema("Foo")
	require.Same(t, schema, VersionedKindDefinition{Schema: schema}.SchemaOrDefault("Foo"))
}

func TestKindSchemaShape(t *testing.T) {
	for _, tc := range []struct {
		schemas map[string]any
		want    string
	}{
		{map[string]any{"Foo": map[string]any{"properties": map[string]any{"spec": map[string]any{}}}}, ""},
		{map[string]any{"Foo": map[string]any{"$ref": "#/components/schemas/Bar"}, "Bar": map[string]any{"type": "object", "properties": map[string]any{"spec": map[string]any{}}}}, ""},
		{map[string]any{"Foo": map[string]any{"type": "object"}}, `schema "Foo" must have a spec property`},
		{map[string]any{"Foo": map[string]any{"type": "string", "properties": map[string]any{"spec": map[string]any{}}}}, `schema "Foo" must be an object`},
		{map[string]any{"Foo": map[string]any{"$ref": "#/components/schemas/Foo"}}, `schema "Foo" must be an object`},
	} {
		err := VersionedKindDefinition{Schema: new(RawSchema(tc.schemas))}.validate("Foo")
		if tc.want == "" {
			require.NoError(t, err)
		} else {
			require.EqualError(t, err, tc.want)
		}
	}
}

func TestIsDefaultEdgeCases(t *testing.T) {
	ref := func(name string) map[string]any { return map[string]any{"$ref": "#/components/schemas/" + name} }
	kind := func(spec any) map[string]any {
		return map[string]any{"Foo": map[string]any{"properties": map[string]any{"spec": spec}}}
	}
	with := func(schemas map[string]any, name string, value any) map[string]any {
		schemas[name] = value
		return schemas
	}
	for _, tc := range []struct {
		name    string
		schemas map[string]any
		want    bool
	}{
		{"empty additionalProperties", kind(map[string]any{"type": "object", "additionalProperties": map[string]any{}}), true},
		{"type list", kind(map[string]any{"type": []any{"object"}, "additionalProperties": true}), true},
		{"preserve and open", kind(map[string]any{"type": "object", "additionalProperties": true, "x-kubernetes-preserve-unknown-fields": true}), true},
		{"root reference", map[string]any{"Foo": ref("Bar"), "Bar": map[string]any{"properties": map[string]any{"spec": map[string]any{"type": "object", "additionalProperties": true}}}}, true},
		{"kube-openapi values", map[string]any{"Foo": spec.Schema{SchemaProps: spec.SchemaProps{
			Type:       []string{"object"},
			Properties: map[string]spec.Schema{"spec": {SchemaProps: spec.SchemaProps{Type: []string{"object"}, AdditionalProperties: &spec.SchemaOrBool{Allows: true}}}},
		}}}, true},
		{"closed additionalProperties", kind(map[string]any{"type": "object", "additionalProperties": false}), false},
		{"typed additionalProperties", kind(map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}}), false},
		{"preserve false", kind(map[string]any{"type": "object", "x-kubernetes-preserve-unknown-fields": false}), false},
		{"spec without type", kind(map[string]any{"additionalProperties": true}), false},
		{"spec of another type", kind(map[string]any{"type": "string", "additionalProperties": true}), false},
		{"spec described", kind(map[string]any{"type": "object", "additionalProperties": true, "description": "Anything."}), false},
		{"root of another type", map[string]any{"Foo": map[string]any{"type": "array", "properties": map[string]any{"spec": map[string]any{"type": "object", "additionalProperties": true}}}}, false},
		{"missing reference", kind(ref("spec")), false},
		{"reference with siblings", with(kind(map[string]any{"$ref": "#/components/schemas/spec", "description": "x"}), "spec", map[string]any{"type": "object", "additionalProperties": true}), false},
		{"external reference", kind(map[string]any{"$ref": "other.json#/spec"}), false},
		{"reference cycle", with(with(kind(ref("a")), "a", ref("b")), "b", ref("a")), false},
		{"unused schema", with(kind(map[string]any{"type": "object", "additionalProperties": true}), "Unused", map[string]any{"type": "string"}), false},
		{"no kind entry", map[string]any{"Bar": map[string]any{"properties": map[string]any{"spec": map[string]any{"type": "object", "additionalProperties": true}}}}, false},
	} {
		s := RawSchema(tc.schemas)
		require.Equal(t, tc.want, s.IsDefault("Foo"), tc.name)
	}
}

func TestKindSchemaShapeSkipsHealthDetails(t *testing.T) {
	details := RawSchema{"HealthCheckDetails": map[string]any{"type": "object", "properties": map[string]any{"version": map[string]any{"type": "string"}}}}
	require.NoError(t, VersionedKindDefinition{Health: &Health{Details: &details}}.validate("Foo"))
	// The default needs no check, and an empty schema is the default.
	require.NoError(t, VersionedKindDefinition{Schema: new(RawSchema{})}.validate("Foo"))
	require.NoError(t, VersionedKindDefinition{Schema: DefaultSchema("Foo")}.validate("Foo"))
}

func TestDefaultSchemaRequiresSpec(t *testing.T) {
	raw, err := json.Marshal(DefaultSchema("Foo"))
	require.NoError(t, err)
	require.JSONEq(t, `{"Foo":{"type":"object","required":["spec"],"properties":{"spec":{"type":"object","additionalProperties":true}}}}`, string(raw))
	// Each call returns a new schema that callers can change.
	(*DefaultSchema("Foo"))["Bar"] = map[string]any{}
	require.Len(t, *DefaultSchema("Foo"), 1)
}

func TestDataSourceSchema(t *testing.T) {
	schemas := RawSchema{
		"DataSourceJsonData": map[string]any{"$ref": "#/components/schemas/Config"},
		"Config":             map[string]any{"type": "object"},
	}
	version := VersionedKindDefinition{Schema: &schemas}
	require.NoError(t, version.validate("DataSource"))
	require.Error(t, version.validate("Widget"))
	full := version.SchemaOrDefault("DataSource")
	require.Contains(t, *full, "DataSource")
	require.Contains(t, *full, "Config")
	require.NotContains(t, *full, "DataSourceJsonData")
	require.NotContains(t, schemas, "DataSource")
	require.NoError(t, VersionedKindDefinition{Schema: full}.validate("DataSource"))

	schemas["Config"] = map[string]any{"type": "string"}
	require.ErrorContains(t, version.validate("DataSource"), "must be an object")
	schemas["DataSource"] = map[string]any{}
	require.ErrorContains(t, version.validate("DataSource"), "cannot both be declared")
}

func TestDefaultDataSourceJSONData(t *testing.T) {
	for _, data := range []map[string]any{
		{}, {"type": "object"}, {"type": "object", "additionalProperties": true},
		{"type": "object", "additionalProperties": map[string]any{}},
	} {
		s := RawSchema{"DataSourceJsonData": data}
		require.True(t, s.IsDefault("DataSource"))
		s["RouteResponse"] = map[string]any{"type": "string"}
		require.False(t, s.IsDefault("DataSource"))
	}
}
