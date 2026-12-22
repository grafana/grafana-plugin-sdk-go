package manifest

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQueryValidation(t *testing.T) {
	model := QueryType{Name: "wave", Schema: map[string]any{"type": "object"}}
	example := QueryExample{Name: "Wave", QueryType: "wave", SaveModel: map[string]any{"rows": 10}}
	for _, types := range [][]QueryType{nil, {model}} {
		for _, examples := range [][]QueryExample{nil, {example}} {
			require.NoError(t, Query{QueryTypes: types, Examples: examples}.validate())
		}
	}
	require.ErrorContains(t, Query{QueryTypes: []QueryType{model, model}}.validate(), "unique name")
	require.ErrorContains(t, Query{Examples: []QueryExample{example, example}}.validate(), "unique name")
	example.QueryType = "unknown"
	require.ErrorContains(t, Query{QueryTypes: []QueryType{model}, Examples: []QueryExample{example}}.validate(), "unknown query type")
	model.Schema = map[string]any{"type": "integer"}
	require.ErrorContains(t, Query{QueryTypes: []QueryType{model}}.validate(), "object schema")
}
