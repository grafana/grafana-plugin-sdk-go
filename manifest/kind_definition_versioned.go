package manifest

import (
	"fmt"
	"maps"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/searchfields"
)

// VersionedKindDefinition describes the schema and field mappings of a kind in one version.
type VersionedKindDefinition struct {
	// Schema is the schema of this version, as OpenAPI components.schemas keyed by name.
	// DataSource uses DataSourceJsonData for the object in spec.jsonData.
	// Other kinds use the kind name for an object with a spec property. The other entries are
	// the schemas it references with #/components/schemas/<name>. Nil, or a schema without entries,
	// is DefaultSchema: the standard metadata and a required, unstructured spec, which holds any
	// JSON object.
	Schema *RawSchema
	// Health configures the health subresource and its details schema.
	Health *Health
	// Query configures the datasource query subresource. Nil omits the endpoint.
	Query *Query
	// SecureValues describes the secure values used by this kind.
	SecureValues []SecureValue
	// SelectableFields are the set of JSON paths in the schema which can be used as field selectors
	SelectableFields []string
	// Routes declares paths relative to a single object, such as /describe.
	Routes map[string]spec3.PathProps
	// AdditionalPrinterColumns are the columns Grafana's API server shows when it lists
	// objects of this kind as a table, as for kubectl get.
	AdditionalPrinterColumns []AdditionalPrinterColumn
	// SearchFields are the fields exposed for search indexing and querying.
	SearchFields []SearchField
	// Embed defines the embedding document independently of search fields.
	Embed *Embed
}

// AdditionalPrinterColumn is a column in the table view of a kind's objects.
type AdditionalPrinterColumn struct {
	// Name is a human readable name for the column.
	Name string
	// Type is the OpenAPI type of the column, such as string, integer, number, boolean or date.
	Type string
	// Format is an optional OpenAPI format for the column. The name format marks the
	// column that holds the object's name.
	Format string
	// Description is a human readable description of the column.
	Description string
	// Priority orders columns by importance: lower is more important. Columns that can be
	// left out when space is limited have a priority greater than 0.
	Priority *int32
	// JSONPath is a simple JSON path, with array notation, evaluated against each object
	// to produce the column's value.
	JSONPath string
}

// Query configures the datasource query endpoint.
type Query struct {
	// Endpoint defaults to true when Query is present.
	Endpoint *bool
}

// Health configures the health endpoint.
type Health struct {
	// Endpoint defaults to true when Health is present. Plugin settings require true.
	Endpoint *bool
	// Details contains HealthCheckDetails and any schemas it references.
	Details *RawSchema
}

// SecureValue describes a secure value used by a kind.
type SecureValue struct {
	// Key is the key used in the secure value map. "*" accepts any key.
	Key string
	// Description explains how the secure value is used and where it should come from.
	// This text is intended to be exposed in the OpenAPI schema.
	Description string
}

// Embed defines the embedding document independently of search fields.
// Kinds with a custom embedding builder omit this configuration.
type Embed struct {
	// Fields supplies inputs, in declaration order, used only to generate the text to be embedded.
	// Declaring an embedding field does not enable filtering embeddings by that field.
	Fields []EmbedField
}

// EmbedField supplies text for the embedding document without exposing a search field.
type EmbedField struct {
	// Name labels this input in the embedding document.
	Name string
	// Path supplies a string or string array from the resource and must not be empty.
	Path string
}

type SearchField struct {
	// Name is the field name as it appears in search documents and queries.
	Name string
	// Path is the JSON path within the resource that supplies this field's value
	// (for example "spec.email"). When empty, the field is populated by a custom
	// document builder rather than read directly from the resource.
	Path string
	// Type is the value type of the field. One of: string, int64, double, boolean, date.
	Type string
	// Array indicates that the field holds a list of values of the given type.
	Array bool
	// Capabilities lists what the field can be used for at query time, such as
	// filtering, full-text search, sorting, or faceting.
	Capabilities []string
	// EmitZeroIfAbsent indexes the type's zero value when Path resolves to nothing,
	// so sort and range queries see every document. Without it, a document missing
	// the path omits the field entirely.
	EmitZeroIfAbsent bool
	// Description is a human readable description of the field.
	Description string
}

// SchemaOrDefault returns an object schema for OpenAPI and legacy AppManifest export.
// It wraps DataSourceJsonData in spec.jsonData and uses DefaultSchema for absent schemas.
func (k VersionedKindDefinition) SchemaOrDefault(kind string) *RawSchema {
	if k.Schema == nil || len(*k.Schema) == 0 {
		return DefaultSchema(kind)
	}
	if root := k.Schema.rootName(kind); root != kind {
		schemas := maps.Clone(*k.Schema)
		data := schemas[root]
		delete(schemas, root)
		schemas[kind] = map[string]any{
			"type": "object", "required": []string{"spec"},
			"properties": map[string]any{
				"spec": map[string]any{"type": "object", "properties": map[string]any{"jsonData": data}},
			},
		}
		return &schemas
	}
	return k.Schema
}

func (k VersionedKindDefinition) validate(name string) error {
	if k.Schema != nil {
		if err := k.Schema.validate(name); err != nil {
			return err
		}
		if err := k.Schema.validateKind(name); err != nil {
			return err
		}
	}
	if k.Health != nil && k.Health.Details != nil {
		if err := k.Health.Details.validate("HealthCheckDetails"); err != nil {
			return fmt.Errorf("health details: %w", err)
		}
	}
	keys := make(map[string]bool, len(k.SecureValues))
	for _, v := range k.SecureValues {
		if strings.TrimSpace(v.Key) == "" {
			return fmt.Errorf("secure value requires a key")
		}
		if keys[v.Key] {
			return fmt.Errorf("duplicate secure key %q", v.Key)
		}
		keys[v.Key] = true
	}
	for _, field := range k.SearchFields {
		if strings.TrimSpace(field.Name) == "" {
			return fmt.Errorf("search field requires a name")
		}
		if err := searchfields.Validate(field.Type, field.Capabilities); err != nil {
			return fmt.Errorf("search field %q: %w", field.Name, err)
		}
	}
	for i, column := range k.AdditionalPrinterColumns {
		if strings.TrimSpace(column.Name) == "" || strings.TrimSpace(column.Type) == "" || strings.TrimSpace(column.JSONPath) == "" {
			return fmt.Errorf("printer column %d requires a name, type and jsonPath", i)
		}
	}
	return nil
}
