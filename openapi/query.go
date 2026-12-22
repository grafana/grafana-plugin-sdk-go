package openapi

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"github.com/getkin/kin-openapi/openapi3"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// Keep the component names used by existing query clients.
const (
	queryRequestModel  = "QueryRequestSchema"
	queryResponseModel = "com.github.grafana.grafana.pkg.apis.datasource.v0alpha1.QueryDataResponse"
)

func addDataSourceQuery(doc *spec3.OpenAPI, root string, gvk schema.GroupVersionKind, kind sdkmanifest.KindDefinition) error {
	query := kind.Versions[gvk.Version].Query
	if query == nil {
		return nil
	}

	schemas := doc.Components.Schemas
	schemas["QueryTime"] = &spec.Schema{
		Description: "Grafana time expression such as now-1h, an RFC 3339 timestamp, or epoch milliseconds. Use a string for compatibility with Grafana.",
		OneOf:       []spec.Schema{*spec.StringProperty(), *spec.Int64Property()},
	}
	models := make([]spec.Schema, 0, len(query.QueryTypes))
	selectors := make(map[string][]sdkmanifest.QueryDiscriminator)
	for _, model := range query.QueryTypes {
		if len(query.QueryTypes) > 1 && len(model.Discriminators) == 0 {
			model.Discriminators = []sdkmanifest.QueryDiscriminator{{Field: "queryType", Value: model.Name}}
		}
		selectors[model.Name] = model.Discriminators
		item, err := queryModel(model)
		if err != nil {
			return fmt.Errorf("query type %q: %w", model.Name, err)
		}
		models = append(models, item)
	}
	if len(models) == 0 {
		schemas["DataQuery"] = dataQuerySchema()
	}
	schemas[queryRequestModel] = queryRequestSchema(models...)
	schemas["QueryFrameField"] = queryFrameFieldSchema()
	schemas["QueryFrame"] = queryFrameSchema()
	schemas["QueryResult"] = queryResultSchema()
	response := queryResponseSchema(gvk.GroupVersion().String())
	schemas[queryResponseModel] = response

	identity := map[string]any{"group": gvk.Group, "version": gvk.Version, "kind": "QueryDataResponse"}
	response.AddExtension("x-kubernetes-group-version-kind", []any{identity})
	path := queryPath()
	media := path.Post.RequestBody.Content["application/json"]
	if len(models) == 0 && len(query.Examples) == 0 {
		media.Example = queryExampleValue(defaultQueryModel())
	}
	media.Examples = make(map[string]*spec3.Example, len(query.Examples))
	for _, example := range query.Examples {
		name := example.QueryType
		if name == "" && len(models) == 1 {
			name = query.QueryTypes[0].Name
		}
		fields := selectors[name]
		if len(models) == 0 && name != "" {
			fields = []sdkmanifest.QueryDiscriminator{{Field: "queryType", Value: name}}
		}
		value, err := queryExample(example, fields)
		if err != nil {
			return fmt.Errorf("query example %q: %w", example.Name, err)
		}
		media.Examples[example.Name] = value
	}
	path.Post.AddExtension("x-kubernetes-group-version-kind", identity)
	doc.Paths.Paths[root+resourcePath(kind)+"/{name}/query"] = path
	return nil
}

// Merge the common fields into each object so closed plugin schemas accept them.
func queryModel(model sdkmanifest.QueryType) (spec.Schema, error) {
	var item spec.Schema
	raw, err := json.Marshal(model.Schema)
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return item, err
	}
	item.Type = []string{"object"}
	item.Title = model.Name
	if model.Description != "" {
		item.Description = model.Description
	}
	fields := dataQuerySchema().Properties
	for name, property := range item.Properties {
		if shared, ok := fields[name]; ok {
			// A plugin may narrow a common field, but the server still reads it
			// using the shared type and constraints.
			narrower := shared.Type.Contains("number") && property.Type.Contains("integer")
			if len(property.Type) != 0 && !property.Type.Contains(shared.Type[0]) && !narrower {
				return item, fmt.Errorf("shared field %q must be a %s", name, shared.Type[0])
			}
			property = spec.Schema{AllOf: []spec.Schema{shared, property}}
		}
		fields[name] = property
	}
	item.Properties = fields
	for _, d := range model.Discriminators {
		property := fields[d.Field]
		if len(property.Type) > 0 && !property.Type.Contains("string") {
			return item, fmt.Errorf("discriminator %q must be a string", d.Field)
		}
		if len(property.Enum) > 0 && !slices.Contains(property.Enum, any(d.Value)) {
			return item, fmt.Errorf("discriminator %q excludes %q", d.Field, d.Value)
		}
		property.Type = []string{"string"}
		property.Enum = []any{d.Value}
		fields[d.Field] = property
		if !slices.Contains(item.Required, d.Field) {
			item.Required = append(item.Required, d.Field)
		}
	}
	return item, nil
}

func queryExample(example sdkmanifest.QueryExample, fields []sdkmanifest.QueryDiscriminator) (*spec3.Example, error) {
	model := defaultQueryModel()
	maps.Copy(model, example.SaveModel)
	for _, d := range fields {
		if saved, ok := example.SaveModel[d.Field]; ok && saved != d.Value {
			return nil, fmt.Errorf("saved field %q conflicts with discriminator %q", d.Field, d.Value)
		}
		model[d.Field] = d.Value
	}
	result := &spec3.Example{}
	result.Summary = example.Name
	result.Description = example.Description
	// The manifest reader preserves json.Number values. The OpenAPI codec
	// would otherwise serialize them as strings, including nested numbers.
	raw, err := json.Marshal(queryExampleValue(model), json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	result.Value = jsontext.Value(raw)
	return result, nil
}

func defaultQueryModel() map[string]any {
	return map[string]any{"refId": "A", "intervalMs": 1000, "maxDataPoints": 100}
}

func queryExampleValue(model map[string]any) map[string]any {
	return map[string]any{"from": "now-1h", "to": "now", "queries": []any{model}}
}

// Check the final request after resolving references and adding shared fields.
func validateQueryExamples(doc *openapi3.T, root string, kind sdkmanifest.KindDefinition, version string) error {
	query := kind.Versions[version].Query
	if query == nil || len(query.Examples) == 0 {
		return nil
	}
	path := doc.Paths.Value(root + resourcePath(kind) + "/{name}/query")
	if path == nil || path.Post == nil || path.Post.OperationID != "queryDataSource" {
		return fmt.Errorf("missing DataSource query operation")
	}
	media := path.Post.RequestBody.Value.Content.Get("application/json")
	for _, example := range query.Examples {
		if err := media.Schema.Value.VisitJSON(media.Examples[example.Name].Value.Value); err != nil {
			return fmt.Errorf("query example %q: %w", example.Name, err)
		}
	}
	return nil
}

func queryRef(name string) *spec.Schema {
	return spec.RefSchema("#/components/schemas/" + name)
}

// Each item selects its own query type, so one request can mix models.
// A model includes the common query fields and its own discriminator constraints.
func queryRequestSchema(models ...spec.Schema) *spec.Schema {
	var item *spec.Schema
	switch len(models) {
	case 0:
		item = queryRef("DataQuery")
	case 1:
		item = &models[0]
	default:
		item = &spec.Schema{OneOf: models}
	}
	return &spec.Schema{
		Type:                 []string{"object"},
		Required:             []string{"queries"},
		AdditionalProperties: &spec.SchemaOrBool{Allows: false},
		Properties: map[string]spec.Schema{
			"$schema": *spec.StringProperty(),
			"debug":   *spec.BoolProperty().WithDescription("Request additional diagnostic information."),
			"from":    *queryRef("QueryTime"),
			"to":      *queryRef("QueryTime"),
			"queries": *spec.ArrayProperty(item).WithMinItems(1),
		},
	}
}

func dataQuerySchema() *spec.Schema {
	query := spec.MapProperty(nil)
	query.Description = "A single query. Plugin-specific fields appear alongside these common fields."
	query.Properties = map[string]spec.Schema{
		"refId":         *spec.StringProperty().WithDescription("Identifier unique within this request. It is the key in results."),
		"queryType":     *spec.StringProperty().WithDescription("Selects a query model supported by the plugin."),
		"maxDataPoints": *spec.Int64Property().WithDescription("Maximum number of points requested per series."),
		"intervalMs":    {Type: []string{"number"}, Description: "Suggested interval between points in milliseconds."},
		"hide":          *spec.BoolProperty(),
		"datasource": {
			Type:        []string{"object"},
			Description: "If supplied, the UID must match the data source in the path.",
			Properties: map[string]spec.Schema{
				"uid":        *spec.StringProperty(),
				"type":       *spec.StringProperty(),
				"apiVersion": *spec.StringProperty(),
			},
		},
		"timeRange": {
			Type:        []string{"object"},
			Description: "Overrides the request time range for this query.",
			Required:    []string{"from", "to"},
			Properties: map[string]spec.Schema{
				"from": *queryRef("QueryTime"),
				"to":   *queryRef("QueryTime"),
			},
		},
	}
	return query
}

func queryResponseSchema(apiVersion string) *spec.Schema {
	return &spec.Schema{
		Type:     []string{"object"},
		Required: []string{"results"},
		Properties: map[string]spec.Schema{
			"apiVersion": *spec.StringProperty().WithEnum(apiVersion),
			"kind":       *spec.StringProperty().WithEnum("QueryDataResponse"),
			"results":    *spec.MapProperty(queryRef("QueryResult")).WithDescription("Results keyed by query refId."),
		},
	}
}

func queryResultSchema() *spec.Schema {
	return &spec.Schema{Type: []string{"object"}, Properties: map[string]spec.Schema{
		"status":      *spec.Int32Property().WithDescription("HTTP status code for this query."),
		"error":       *spec.StringProperty(),
		"errorSource": *spec.StringProperty().WithDescription("Origin of the error, such as plugin or downstream."),
		"frames":      *spec.ArrayProperty(queryRef("QueryFrame")),
	}}
}

func queryFrameSchema() *spec.Schema {
	integer := &spec.Schema{Type: []string{"integer"}}
	entities := &spec.Schema{Type: []string{"object"}, Nullable: true, Properties: map[string]spec.Schema{
		"NaN":    *spec.ArrayProperty(integer),
		"Inf":    *spec.ArrayProperty(integer),
		"NegInf": *spec.ArrayProperty(integer),
	}}
	return &spec.Schema{
		Type:     []string{"object"},
		Required: []string{"schema", "data"},
		Properties: map[string]spec.Schema{
			"schema": {
				Type:     []string{"object"},
				Required: []string{"fields"},
				Properties: map[string]spec.Schema{
					"name":   *spec.StringProperty(),
					"refId":  *spec.StringProperty(),
					"meta":   *spec.MapProperty(nil),
					"fields": *spec.ArrayProperty(queryRef("QueryFrameField")),
				},
			},
			"data": {
				Type:     []string{"object"},
				Required: []string{"values"},
				Properties: map[string]spec.Schema{
					"values": *spec.ArrayProperty(spec.ArrayProperty(&spec.Schema{Nullable: true})).
						WithDescription("One column per schema field, in field order. Each column contains one JSON value per row."),
					"nanos": *spec.ArrayProperty(spec.ArrayProperty(integer).AsNullable()).
						WithDescription("Sub-millisecond offsets in nanoseconds per time column. Other columns have null entries."),
					"entities": *spec.ArrayProperty(entities).
						WithDescription("Per-column row indices of non-finite numbers encoded as null in values."),
				},
			},
		},
	}
}

func queryFrameFieldSchema() *spec.Schema {
	return &spec.Schema{Type: []string{"object"}, Properties: map[string]spec.Schema{
		"name": *spec.StringProperty(),
		"type": *spec.StringProperty().WithDescription("Display type, such as time, number, string or boolean."),
		"typeInfo": {Type: []string{"object"}, Properties: map[string]spec.Schema{
			"frame":    *spec.StringProperty().WithDescription("Storage type, such as time.Time or float64."),
			"nullable": *spec.BoolProperty(),
		}},
		"labels": *spec.MapProperty(spec.StringProperty()),
		"config": *spec.MapProperty(nil),
	}}
}

func queryPath() *spec3.Path {
	field := map[string]any{"name": "value", "type": "number", "typeInfo": map[string]any{"frame": "float64"}}
	frame := map[string]any{
		"schema": map[string]any{"refId": "A", "fields": []any{field}},
		"data":   map[string]any{"values": [][]int{{1, 2, 3}}},
	}
	response := map[string]any{
		"kind":    "QueryDataResponse",
		"results": map[string]any{"A": map[string]any{"status": http.StatusOK, "frames": []any{frame}}},
	}
	failure := &spec.Schema{AnyOf: []spec.Schema{
		*queryRef(queryResponseModel), *queryRef("io.k8s.apimachinery.pkg.apis.meta.v1.Status"),
	}}
	op := &spec3.Operation{
		OperationId: "queryDataSource",
		Tags:        []string{"DataSource"},
		Description: "Run one or more queries against the named data source. Look up each result by the query's refId.",
		RequestBody: &spec3.RequestBody{
			Required: true,
			Content:  queryJSON(queryRef(queryRequestModel), nil),
		},
		Responses: &spec3.Responses{
			StatusCodeResponses: map[int]*spec3.Response{
				http.StatusOK: {
					Description: "Query results. Check each result for an error, even when the request succeeds.",
					Content:     queryJSON(queryRef(queryResponseModel), response),
				},
			},
			Default: &spec3.Response{
				Description: "Query results with errors, or a Status if the request itself failed.",
				Content:     queryJSON(failure, nil),
			},
		},
	}
	op.AddExtension("x-kubernetes-action", "connect")
	return &spec3.Path{Post: op, Parameters: []*spec3.Parameter{
		{Name: "namespace", In: "path", Required: true, Schema: spec.StringProperty()},
		{Name: "name", In: "path", Required: true, Description: "Data source UID", Schema: spec.StringProperty()},
	}}
}

func queryJSON(schema *spec.Schema, example any) map[string]*spec3.MediaType {
	return map[string]*spec3.MediaType{
		"application/json": {Schema: schema, Example: example},
	}
}
