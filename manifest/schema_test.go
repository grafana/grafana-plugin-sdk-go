package manifest

import (
	"encoding/json/v2"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRawSchemaFromMap(t *testing.T) {
	tests := []struct {
		name        string
		schema      map[string]any
		kind        string
		expectedMap map[string]any
		expectedErr error
	}{{
		name:        "valid (empty map)",
		schema:      map[string]any{},
		kind:        "Foo",
		expectedMap: map[string]any{},
		expectedErr: nil,
	}, {
		// A kind's fields are not a kind schema: the schemas must contain the kind itself.
		name:        "fields without kind",
		schema:      jsonToMap([]byte(`{"spec":{"properties":{"foo":"string"},"type":"object"}}`)),
		kind:        "Bar",
		expectedErr: errors.New("kind \"Bar\" not found in map openAPI components"),
	}, {
		name:        "OpenAPI without kind",
		schema:      jsonToMap([]byte(`{"components":{"schemas":{"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"bar":{"type":"string"}}}}}}}}`)),
		kind:        "Bar",
		expectedErr: errors.New("kind \"Bar\" not found in map openAPI components"),
	}, {
		name:        "OpenAPI without references",
		schema:      jsonToMap([]byte(`{"components":{"schemas":{"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"bar":{"type":"string"}}}}}}}}`)),
		kind:        "Foo",
		expectedMap: jsonToMap([]byte(`{"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"bar":{"type":"string"}}}}}}`)),
	}, {
		name:        "OpenAPI with references",
		schema:      jsonToMap([]byte(`{"components":{"schemas":{"Bar":{"type":"object","properties":{"foo":{"type":"string"}}},"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"bar":{"type":"string"},"ref":{"$ref":"#/components/schemas/Bar"}}}}}}}}`)),
		kind:        "Foo",
		expectedMap: jsonToMap([]byte(`{"Bar":{"type":"object","properties":{"foo":{"type":"string"}}},"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"bar":{"type":"string"},"ref":{"$ref":"#/components/schemas/Bar"}}}}}}`)),
	}}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sch, err := RawSchemaFromMap(test.schema, test.kind)
			if test.expectedErr == nil {
				require.NoError(t, err)
				assert.Equal(t, test.expectedMap, sch.AsOpenAPI3SchemasMap())
			} else {
				assert.Equal(t, test.expectedErr, err)
			}
		})
	}
}

func jsonToMap(data []byte) map[string]any {
	m := make(map[string]any)
	_ = json.Unmarshal(data, &m)
	return m
}

func TestRawSchemaJSON(t *testing.T) {
	const schemas = `{"Widget":{"type":"object"}}`
	for _, input := range []string{schemas, `{"components":{"schemas":` + schemas + `}}`} {
		var schema RawSchema
		require.NoError(t, json.Unmarshal([]byte(input), &schema))
		raw, err := json.Marshal(&schema)
		require.NoError(t, err)
		require.JSONEq(t, schemas, string(raw))
	}
	for _, input := range []string{`{"components":false}`, `{"components":{"schemas":[]}}`} {
		_, err := RawSchemaFromMap(jsonToMap([]byte(input)), "Widget")
		require.ErrorContains(t, err, "must be an object")
		var schema RawSchema
		require.ErrorContains(t, json.Unmarshal([]byte(input), &schema), "must be an object")
	}
}
