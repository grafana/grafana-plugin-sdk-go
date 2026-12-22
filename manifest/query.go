package manifest

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"
)

// Query configures the datasource query endpoint.
type Query struct {
	// QueryTypes describes the supported query models. Omit it to accept any query.
	QueryTypes []QueryType `json:"queryTypes,omitempty"`
	// Examples are saved queries to show in OpenAPI.
	Examples []QueryExample `json:"examples,omitempty"`
}

// UnmarshalJSONFrom keeps numbers in embedded query examples and schemas
// at the same precision as the plugin.api.json reader.
func (q *Query) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain Query
	return json.UnmarshalDecode(dec, (*plain)(q), manifestutil.JSONNumbers)
}

// QueryType describes one plugin query model.
type QueryType struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// With multiple types, the default discriminator is queryType equal to Name.
	Discriminators []QueryDiscriminator `json:"discriminators,omitempty"`
	// Schema describes the plugin fields of one query as an OpenAPI object.
	Schema map[string]any `json:"schema"`
}

// QueryDiscriminator selects a query model by an exact field value.
type QueryDiscriminator struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// QueryExample holds a query as saved in a dashboard.
type QueryExample struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// QueryType names a declared type whose discriminators apply to SaveModel.
	QueryType string         `json:"queryType,omitempty"`
	SaveModel map[string]any `json:"saveModel"`
}

func (q Query) validate() error {
	types := make(map[string]bool)
	for _, model := range q.QueryTypes {
		if strings.TrimSpace(model.Name) == "" || types[model.Name] {
			return fmt.Errorf("query type requires a unique name, got %q", model.Name)
		}
		types[model.Name] = true
		if model.Schema == nil || !objectType(model.Schema, false) || model.Schema["$ref"] != nil {
			return fmt.Errorf("query type %q requires an inline object schema", model.Name)
		}
		fields := make(map[string]bool)
		for _, d := range model.Discriminators {
			if strings.TrimSpace(d.Field) == "" || fields[d.Field] {
				return fmt.Errorf("query type %q requires unique discriminator fields, got %q", model.Name, d.Field)
			}
			fields[d.Field] = true
		}
	}
	examples := make(map[string]bool)
	for _, example := range q.Examples {
		if strings.TrimSpace(example.Name) == "" || examples[example.Name] {
			return fmt.Errorf("query example requires a unique name, got %q", example.Name)
		}
		examples[example.Name] = true
		if len(types) != 0 && example.QueryType != "" && !types[example.QueryType] {
			return fmt.Errorf("query example %q references unknown query type %q", example.Name, example.QueryType)
		}
	}
	return nil
}
