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
