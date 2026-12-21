package manifest

import (
	"k8s.io/kube-openapi/pkg/spec3"
)

// VersionedKindDefinition describes the schema and field mappings of a kind in one version.
type VersionedKindDefinition struct {
	// Schema is the schema of this version, as an OpenAPI document.
	Schema *RawSchema
	// Health configures the health subresource and its details schema.
	Health *ManifestVersionKindHealth
	// Query configures the datasource query subresource. Nil omits the endpoint.
	Query *ManifestVersionKindQuery
	// SecureValues describes the secure values used by this kind.
	SecureValues []ManifestVersionKindSecureValue
	// SelectableFields are the set of JSON paths in the schema which can be used as field selectors
	SelectableFields []string
	// Routes is a map of path patterns to custom routes for this kind to be used as custom subresource routes.
	Routes map[string]spec3.PathProps
	// AdditionalPrinterColumns are the columns to be displayed in the list view for this kind.
	AdditionalPrinterColumns []ManifestVersionKindAdditionalPrinterColumn
	// SearchFields are the fields exposed for search indexing and querying.
	SearchFields []ManifestVersionKindSearchField
	// Embed defines the embedding document independently of search fields.
	Embed *ManifestVersionKindEmbed
}

// ManifestVersionKindQuery configures the datasource query endpoint.
type ManifestVersionKindQuery struct {
	// Endpoint defaults to true when Query is present.
	Endpoint *bool
}

// ManifestVersionKindHealth configures the health endpoint.
type ManifestVersionKindHealth struct {
	// Endpoint defaults to true when Health is present. Plugin settings require true.
	Endpoint *bool
	// Details contains HealthCheckDetails and any schemas it references.
	Details *RawSchema
}

// ManifestVersionKindSecureValue describes a secure value used by a kind.
type ManifestVersionKindSecureValue struct {
	// Key is the key used in the secure value map. "*" accepts any key.
	Key string
	// Description explains how the secure value is used and where it should come from.
	// This text is intended to be exposed in the OpenAPI schema.
	Description string
}

// ManifestVersionKindEmbed defines the embedding document independently of search fields.
// Kinds with a custom embedding builder omit this configuration.
type ManifestVersionKindEmbed struct {
	// Fields supplies inputs, in declaration order, used only to generate the text to be embedded.
	// Declaring an embedding field does not enable filtering embeddings by that field.
	Fields []ManifestVersionKindEmbedField
}

// ManifestVersionKindEmbedField supplies text for the embedding document without exposing a search field.
type ManifestVersionKindEmbedField struct {
	// Name labels this input in the embedding document.
	Name string
	// Path supplies a string or string array from the resource and must not be empty.
	Path string
}

type ManifestVersionKindAdditionalPrinterColumn struct {
	// name is a human readable name for the column.
	Name string
	// type is an OpenAPI type definition for this column.
	// See https://github.com/OAI/OpenAPI-Specification/blob/master/versions/2.0.md#data-types for details.
	Type string
	// format is an optional OpenAPI type definition for this column. The 'name' format is applied
	// to the primary identifier column to assist in clients identifying column is the resource name.
	// See https://github.com/OAI/OpenAPI-Specification/blob/master/versions/2.0.md#data-types for details.
	Format string
	// description is a human readable description of this column.
	Description string
	// priority is an integer defining the relative importance of this column compared to others. Lower
	// numbers are considered higher priority. Columns that may be omitted in limited space scenarios
	// should be given a priority greater than 0.
	Priority *int32
	// jsonPath is a simple JSON path (i.e. with array notation) which is evaluated against
	// each custom resource to produce the value for this column.
	JSONPath string
}

type ManifestVersionKindSearchField struct {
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
