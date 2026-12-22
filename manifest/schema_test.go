package manifest

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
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
