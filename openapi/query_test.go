package openapi

import (
	"encoding/json/v2"
	"math"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func TestDataSourceQueryContract(t *testing.T) {
	m := settingsManifest(t)
	def, entry := healthKind(t, "DataSource", "datasources", "Namespaced")
	entry.Query = &sdkmanifest.Query{}
	setTestKind(&m, "DataSource", def, entry)
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	raw, err := json.Marshal(doc)
	require.NoError(t, err)
	resolved, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	path := resolved.Paths.Value("/apis/example-app/v1/namespaces/{namespace}/datasources/{name}/query")
	require.NotNil(t, path)
	require.NoError(t, path.Validate(t.Context()))
	op := path.Post
	require.Equal(t, "queryDataSource", op.OperationID)
	require.NotContains(t, op.Description, "TestData")
	require.True(t, op.RequestBody.Value.Required)
	request := op.RequestBody.Value.Content.Get("application/json")
	response := op.Responses.Status(200).Value.Content.Get("application/json")
	for _, media := range []*openapi3.MediaType{request, response} {
		require.NotNil(t, media.Example)
		require.NoError(t, media.Schema.Value.VisitJSON(media.Example))
	}

	// The plugin model shares the query object with the common fields.
	input := request.Schema.Value
	require.NoError(t, input.VisitJSON(map[string]any{
		"from": "now-1h", "to": "now",
		"queries": []any{
			map[string]any{"refId": "A", "queryType": "wave", "rows": 3.0, "intervalMs": 0.5, "maxDataPoints": 100.0},
			map[string]any{"refId": "B", "timeRange": map[string]any{"from": "1700000000000", "to": 1700000060000.0}},
		},
	}))
	for _, invalid := range []string{
		`{}`, `{"queries":[]}`, `{"queries":[1]}`, `{"queries":[{"refId":1}]}`,
		`{"queries":[{"intervalMs":"fast"}]}`, `{"queries":[{"maxDataPoints":1.5}]}`,
		`{"queries":[{"timeRange":{"from":"now-1h"}}]}`, `{"queries":[{}],"unknown":true}`,
	} {
		var value any
		require.NoError(t, json.Unmarshal([]byte(invalid), &value))
		require.Error(t, input.VisitJSON(value), invalid)
	}

	// Use the SDK codec so the schema must accept sub-millisecond times, non-finite
	// numbers and arbitrary JSON cells, including nulls.
	frame := data.NewFrame("samples",
		data.NewField("time", nil, []time.Time{time.Unix(1, 123)}),
		data.NewField("value", data.Labels{"host": "alpha"}, []float64{math.NaN()}),
	)
	frame.RefID = "A"
	encoded, err := data.FrameToJSON(frame, data.IncludeAll)
	require.NoError(t, err)
	var wireFrame any
	require.NoError(t, json.Unmarshal(encoded, &wireFrame))
	results := map[string]any{
		"A": map[string]any{"frames": []any{wireFrame}},
		"B": map[string]any{"error": "timeout", "errorSource": "downstream", "status": 504.0},
	}
	output := map[string]any{"kind": "QueryDataResponse", "apiVersion": "example-app/v1", "results": results}
	require.NoError(t, response.Schema.Value.VisitJSON(output))
	failure := op.Responses.Default().Value.Content.Get("application/json").Schema.Value
	require.NoError(t, failure.VisitJSON(output))
	require.NoError(t, failure.VisitJSON(map[string]any{"kind": "Status", "status": "Failure", "code": 400.0}))
	require.Error(t, response.Schema.Value.VisitJSON(map[string]any{}))
	for _, invalid := range []any{
		"invalid", map[string]any{"status": "bad"}, map[string]any{"frames": []any{map[string]any{}}},
		map[string]any{"frames": []any{map[string]any{
			"schema": map[string]any{"fields": []any{}}, "data": map[string]any{"values": []any{1.0}},
		}}},
	} {
		results["B"] = invalid
		require.Error(t, response.Schema.Value.VisitJSON(output))
	}
}

// A batch may mix query types. Each model constrains its own plugin fields
// and retains the shared query properties.
func TestQueryRequestModels(t *testing.T) {
	model := func(name, field, typ string) sdkmanifest.QueryType {
		return sdkmanifest.QueryType{Name: name, Schema: map[string]any{
			"type": "object", "required": []string{field}, "additionalProperties": false,
			"properties": map[string]any{field: map[string]any{"type": typ}},
		}}
	}
	build := func(query sdkmanifest.Query) *openapi3.MediaType {
		t.Helper()
		m := settingsManifest(t)
		def, entry := healthKind(t, "DataSource", "datasources", "Namespaced")
		entry.Query = &query
		setTestKind(&m, "DataSource", def, entry)
		doc, err := Build(&m, "", BuildOptions{})
		require.NoError(t, err)
		raw, err := json.Marshal(doc)
		require.NoError(t, err)
		resolved, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		path := resolved.Paths.Value("/apis/example-app/v1/namespaces/{namespace}/datasources/{name}/query")
		require.NoError(t, path.Validate(t.Context()))
		return path.Post.RequestBody.Value.Content.Get("application/json")
	}
	metric := model("metrics", "expr", "string")
	log := model("logs", "limit", "integer")
	example := sdkmanifest.QueryExample{Name: "Up", QueryType: "metrics", SaveModel: map[string]any{"expr": "up"}}
	for _, types := range [][]sdkmanifest.QueryType{nil, {metric, log}} {
		media := build(sdkmanifest.Query{QueryTypes: types, Examples: []sdkmanifest.QueryExample{example}})
		require.Nil(t, media.Example)
		value := media.Examples["Up"].Value.Value
		require.NoError(t, media.Schema.Value.VisitJSON(value))
		require.Equal(t, "metrics", value.(map[string]any)["queries"].([]any)[0].(map[string]any)["queryType"])
	}
	require.NotContains(t, example.SaveModel, "refId")
	mixed := build(sdkmanifest.Query{QueryTypes: []sdkmanifest.QueryType{metric, log}}).Schema.Value
	single := build(sdkmanifest.Query{QueryTypes: []sdkmanifest.QueryType{metric}}).Schema.Value
	metric.Discriminators = []sdkmanifest.QueryDiscriminator{{Field: "mode", Value: "series"}}
	custom := build(sdkmanifest.Query{QueryTypes: []sdkmanifest.QueryType{metric}, Examples: []sdkmanifest.QueryExample{example}})
	require.NoError(t, custom.Schema.Value.VisitJSON(custom.Examples["Up"].Value.Value))
	batch := func(queries ...any) map[string]any { return map[string]any{"queries": queries} }
	metrics := map[string]any{"refId": "A", "queryType": "metrics", "expr": "up"}
	logs := map[string]any{"refId": "B", "queryType": "logs", "limit": 10.0}
	require.NoError(t, single.VisitJSON(batch(map[string]any{"expr": "up"})))
	require.Error(t, custom.Schema.Value.VisitJSON(batch(metrics)))
	require.Error(t, single.VisitJSON(batch(logs)))
	require.NoError(t, mixed.VisitJSON(batch(metrics, logs)))
	require.Error(t, mixed.VisitJSON(batch(metrics, map[string]any{"queryType": "logs", "limit": "ten"})))
	require.Error(t, mixed.VisitJSON(batch(map[string]any{"queryType": "other", "expr": "up"})))
	require.Error(t, mixed.VisitJSON(batch(map[string]any{"refId": false, "queryType": "metrics", "expr": "up"})))
}

func TestInvalidQueryDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
		typ   string
		save  map[string]any
		want  string
	}{
		{"shared field", "refId", "integer", nil, "refId"},
		{"missing required field", "expr", "string", map[string]any{}, "example \"Bad\""},
		{"wrong field type", "rows", "integer", map[string]any{"rows": "many"}, "example \"Bad\""},
		{"conflicting selector", "mode", "string", map[string]any{"mode": "other"}, "mode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := settingsManifest(t)
			def, entry := healthKind(t, "DataSource", "datasources", "Namespaced")
			model := sdkmanifest.QueryType{Name: "wave", Schema: map[string]any{
				"type": "object", "required": []string{tc.field},
				"properties": map[string]any{tc.field: map[string]any{"type": tc.typ}},
			}}
			if tc.field == "mode" {
				model.Discriminators = []sdkmanifest.QueryDiscriminator{{Field: "mode", Value: "wave"}}
			}
			entry.Query = &sdkmanifest.Query{QueryTypes: []sdkmanifest.QueryType{model}}
			if tc.save != nil {
				entry.Query.Examples = []sdkmanifest.QueryExample{{Name: "Bad", SaveModel: tc.save}}
			}
			setTestKind(&m, "DataSource", def, entry)
			_, err := Build(&m, "", BuildOptions{})
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestQueryRejectsConflictingRoute(t *testing.T) {
	m := settingsManifest(t)
	def, entry := healthKind(t, "DataSource", "datasources", "Namespaced")
	entry.Query = &sdkmanifest.Query{Examples: []sdkmanifest.QueryExample{{Name: "Wave"}}}
	entry.Routes = map[string]spec3.PathProps{"/query": {Post: &spec3.Operation{OperationId: "replaceQuery"}}}
	setTestKind(&m, "DataSource", def, entry)
	_, err := Build(&m, "", BuildOptions{})
	require.ErrorContains(t, err, "query")
}

func TestQueryExampleNumbers(t *testing.T) {
	var q sdkmanifest.Query
	require.NoError(t, json.Unmarshal([]byte(`{"queryTypes":[{"name":"wave","schema":{"type":"object","properties":{"rows":{"type":"integer"}}}}],"examples":[{"name":"Wave","saveModel":{"rows":10,"nested":[9007199254740993]}}]}`), &q))
	m := settingsManifest(t)
	def, entry := healthKind(t, "DataSource", "datasources", "Namespaced")
	entry.Query = &q
	setTestKind(&m, "DataSource", def, entry)
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	raw, err := json.Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"rows":10`)
	require.Contains(t, string(raw), `"nested":[9007199254740993]`)
}

func TestQueryComponentCollision(t *testing.T) {
	for _, name := range []string{"DataQuery", "QueryTime", queryRequestModel, queryResponseModel, "QueryResult", "QueryFrame", "QueryFrameField"} {
		t.Run(name, func(t *testing.T) {
			m := settingsManifest(t)
			def, entry := healthKind(t, "DataSource", "datasources", "Namespaced")
			entry.Query = &sdkmanifest.Query{}
			setTestKind(&m, "DataSource", def, entry)
			m.Versions[0].OpenAPI.Components.Schemas = map[string]spec.Schema{name: *spec.StringProperty()}
			_, err := Build(&m, "", BuildOptions{})
			require.ErrorContains(t, err, name)
		})
	}
}

func TestQueryDiscriminatorConstraints(t *testing.T) {
	for _, tc := range []struct {
		name       string
		field      string
		constraint map[string]any
	}{
		{"default discriminator", "queryType", map[string]any{"type": "string", "enum": []string{"other"}}},
		{"explicit discriminator", "mode", map[string]any{"type": "string", "pattern": "^other$"}},
		{"shared numeric field", "intervalMs", map[string]any{"type": "integer"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := settingsManifest(t)
			def, entry := healthKind(t, "DataSource", "datasources", "Namespaced")
			model := sdkmanifest.QueryType{Name: "metrics", Schema: map[string]any{"type": "object", "properties": map[string]any{tc.field: tc.constraint}}}
			if tc.field != "queryType" {
				model.Discriminators = []sdkmanifest.QueryDiscriminator{{Field: tc.field, Value: "metrics"}}
			}
			entry.Query = &sdkmanifest.Query{QueryTypes: []sdkmanifest.QueryType{model, {Name: "logs", Schema: map[string]any{"type": "object"}}}}
			setTestKind(&m, "DataSource", def, entry)
			_, err := Build(&m, "", BuildOptions{})
			require.ErrorContains(t, err, `discriminator "`+tc.field+`" excludes "metrics"`)
		})
	}
}
