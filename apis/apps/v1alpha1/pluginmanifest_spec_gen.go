// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// GroupDefinition describes one group in a PluginManifest.
type PluginManifestGroupDefinition struct {
	Group string `json:"group"`
	// Versions is the list of versions for this manifest, in order.
	Versions []PluginManifestVersionDefinition `json:"versions"`
	// Kind definitions keyed by kind name.
	Kinds map[string]PluginManifestKindDefinition `json:"kinds,omitempty"`
	// PreferredVersion is the preferred version for API use. If empty, it will use the latest from versions.
	PreferredVersion *string `json:"preferredVersion,omitempty"`
}

// NewPluginManifestGroupDefinition creates a new PluginManifestGroupDefinition object.
func NewPluginManifestGroupDefinition() *PluginManifestGroupDefinition {
	return &PluginManifestGroupDefinition{
		Versions: []PluginManifestVersionDefinition{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestGroupDefinition.
func (PluginManifestGroupDefinition) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestGroupDefinition"
}

type PluginManifestVersionDefinition struct {
	// Name is the version name string, such as "v1" or "v1alpha1"
	Name string `json:"name"`
	// Rewrite declares an identical version. Runtime rewriting is not yet supported.
	Rewrite *string `json:"rewrite,omitempty"`
	// Served dictates whether this version is served by the API server.
	// A version cannot be removed from a manifest until it is no longer served.
	Served *bool `json:"served,omitempty"`
	// Define custom routes (cluster, namespaced, and sub-resources) and additional schemas
	Openapi *PluginManifestVersionOpenAPI `json:"openapi,omitempty"`
}

// NewPluginManifestVersionDefinition creates a new PluginManifestVersionDefinition object.
func NewPluginManifestVersionDefinition() *PluginManifestVersionDefinition {
	return &PluginManifestVersionDefinition{
		Served: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestVersionDefinition.
func (PluginManifestVersionDefinition) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestVersionDefinition"
}

type PluginManifestVersionOpenAPI struct {
	// The path values are relative to the version root (eg, they do NOT include /apis/{group}/{version})
	Paths      map[string]interface{}           `json:"paths"`
	Components *PluginManifestOpenAPIComponents `json:"components,omitempty"`
}

// NewPluginManifestVersionOpenAPI creates a new PluginManifestVersionOpenAPI object.
func NewPluginManifestVersionOpenAPI() *PluginManifestVersionOpenAPI {
	return &PluginManifestVersionOpenAPI{
		Paths: map[string]interface{}{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestVersionOpenAPI.
func (PluginManifestVersionOpenAPI) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestVersionOpenAPI"
}

type PluginManifestOpenAPIComponents struct {
	Schemas   map[string]interface{} `json:"schemas,omitempty"`
	Responses map[string]interface{} `json:"responses,omitempty"`
	Examples  map[string]interface{} `json:"examples,omitempty"`
}

// NewPluginManifestOpenAPIComponents creates a new PluginManifestOpenAPIComponents object.
func NewPluginManifestOpenAPIComponents() *PluginManifestOpenAPIComponents {
	return &PluginManifestOpenAPIComponents{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestOpenAPIComponents.
func (PluginManifestOpenAPIComponents) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestOpenAPIComponents"
}

// Shared properties, hooks and version-specific definitions of a kind.
type PluginManifestKindDefinition struct {
	Resource string `json:"resource"`
	// Deprecated: emitted temporarily for older PluginManifest readers. Ignored on input.
	Plural *string `json:"plural,omitempty"`
	// Omission makes this kind namespaced.
	ClusterScoped *PluginManifestClusterScopedKind `json:"clusterScoped,omitempty"`
	// folderScoped controls whether resources of this kind are scoped to folders.
	// It defaults to true for namespaced kinds. Cluster-scoped kinds cannot enable it.
	FolderScoped *bool `json:"folderScoped,omitempty"`
	// Schemas and field mappings keyed by concrete API version.
	Versions     map[string]PluginManifestVersionedKindDefinition `json:"versions"`
	Capabilities *PluginManifestKindCapabilities                  `json:"capabilities,omitempty"`
	Hooks        *PluginManifestKindHooks                         `json:"hooks,omitempty"`
	// fixedNames are names of objects of this kind that are never stored: the app
	// answers requests for them itself. A route at exactly <resource>/<name> is
	// allowed for each.
	FixedNames []string `json:"fixedNames,omitempty"`
	// namingStrategy declares what the name of an object of this kind means, and that
	// access to the object follows from it.
	NamingStrategy *PluginManifestNamingStrategy `json:"namingStrategy,omitempty"`
}

// NewPluginManifestKindDefinition creates a new PluginManifestKindDefinition object.
func NewPluginManifestKindDefinition() *PluginManifestKindDefinition {
	return &PluginManifestKindDefinition{
		FolderScoped: (func(input bool) *bool { return &input })(true),
		Versions:     map[string]PluginManifestVersionedKindDefinition{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestKindDefinition.
func (PluginManifestKindDefinition) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestKindDefinition"
}

type PluginManifestClusterScopedKind struct {
	// Allow end users to get and list this cluster-scoped kind.
	UserReadable bool `json:"userReadable"`
}

// NewPluginManifestClusterScopedKind creates a new PluginManifestClusterScopedKind object.
func NewPluginManifestClusterScopedKind() *PluginManifestClusterScopedKind {
	return &PluginManifestClusterScopedKind{
		UserReadable: false,
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestClusterScopedKind.
func (PluginManifestClusterScopedKind) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestClusterScopedKind"
}

type PluginManifestVersionedKindDefinition struct {
	SelectableFields []string `json:"selectableFields,omitempty"`
	// additionalPrinterColumns are the columns Grafana's API server shows when it
	// lists objects of this kind as a table, as for kubectl get.
	AdditionalPrinterColumns []PluginManifestAdditionalPrinterColumn `json:"additionalPrinterColumns,omitempty"`
	SearchFields             []PluginManifestSearchField             `json:"searchFields,omitempty"`
	// Embed defines the embedding document independently of search fields.
	Embed *PluginManifestEmbed `json:"embed,omitempty"`
	// Schemas is the components.schemas section of an OpenAPI document describing this Kind.
	// DataSource uses DataSourceJsonData for the object in spec.jsonData.
	// Other kinds use the kind name for an object with a spec property.
	// Without it, the kind is an object whose spec holds any JSON object.
	// Other fields may be present to be referenced by $ref tags in a schema,
	// and references should lead with '#/components/schemas/' just as they would in a standard OpenAPI document.
	// If route responses in the `routes` section reference a definition in '#/components/schemas',
	// that schema definition must exist in this section.
	Schemas *PluginManifestRawSchema `json:"schemas,omitempty"`
	// Health controls the health endpoint and its details schema.
	Health *PluginManifestHealth `json:"health,omitempty"`
	// Query enables the datasource query subresource.
	Query  *PluginManifestQuery        `json:"query,omitempty"`
	Secure []PluginManifestSecureValue `json:"secure,omitempty"`
	// Routes is a map of subresource route path to spec3.PathProps description of the route.
	// Currently the spec3.PathProps is not explicitly typed, but typing will be enfoced in the future.
	// Invalid payloads will not be parsed correctly and may cause undefined behavior.
	Routes map[string]interface{} `json:"routes,omitempty"`
}

// NewPluginManifestVersionedKindDefinition creates a new PluginManifestVersionedKindDefinition object.
func NewPluginManifestVersionedKindDefinition() *PluginManifestVersionedKindDefinition {
	return &PluginManifestVersionedKindDefinition{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestVersionedKindDefinition.
func (PluginManifestVersionedKindDefinition) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestVersionedKindDefinition"
}

type PluginManifestAdditionalPrinterColumn struct {
	// name is a human readable name for the column.
	Name string `json:"name"`
	// type is the OpenAPI type of the column, such as string, integer, number, boolean or date.
	Type string `json:"type"`
	// format is an optional OpenAPI format for the column. The name format marks the
	// column that holds the object's name.
	Format *string `json:"format,omitempty"`
	// description is a human readable description of the column.
	Description *string `json:"description,omitempty"`
	// priority orders columns by importance: lower is more important. Columns that can be
	// left out when space is limited have a priority greater than 0.
	Priority *int32 `json:"priority,omitempty"`
	// jsonPath is a simple JSON path, with array notation, evaluated against each object
	// to produce the column's value.
	JsonPath string `json:"jsonPath"`
}

// NewPluginManifestAdditionalPrinterColumn creates a new PluginManifestAdditionalPrinterColumn object.
func NewPluginManifestAdditionalPrinterColumn() *PluginManifestAdditionalPrinterColumn {
	return &PluginManifestAdditionalPrinterColumn{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestAdditionalPrinterColumn.
func (PluginManifestAdditionalPrinterColumn) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestAdditionalPrinterColumn"
}

// #SearchField describes a field exposed for search indexing and querying.
// The type and capabilities values, and which capabilities are valid on which
// type, are defined by the searchfields package
// (github.com/grafana/grafana-plugin-sdk-go/v3/searchfields), the shared source of
// truth for both the SDK codegen validator and the runtime search backend.
type PluginManifestSearchField struct {
	// name is the field name as it appears in search documents and queries.
	Name string `json:"name"`
	// path is the JSON path within the resource that supplies this field's value
	// (for example "spec.email"). When omitted, the field is populated by a custom
	// document builder rather than read directly from the resource.
	Path *string `json:"path,omitempty"`
	// type is the value type of the field.
	Type PluginManifestSearchFieldType `json:"type"`
	// array indicates that the field holds a list of values of the given type.
	Array *bool `json:"array,omitempty"`
	// capabilities lists what the field can be used for at query time, such as
	// filtering, full-text search, sorting, or faceting.
	Capabilities []PluginManifestSearchFieldCapabilities `json:"capabilities"`
	// emitZeroIfAbsent indexes the type's zero value when path resolves to nothing,
	// so sort and range queries see every document. Without it, a document missing
	// the path omits the field entirely.
	EmitZeroIfAbsent *bool `json:"emitZeroIfAbsent,omitempty"`
	// description is a human readable description of the field.
	Description *string `json:"description,omitempty"`
}

// NewPluginManifestSearchField creates a new PluginManifestSearchField object.
func NewPluginManifestSearchField() *PluginManifestSearchField {
	return &PluginManifestSearchField{
		Array:            (func(input bool) *bool { return &input })(false),
		Capabilities:     []PluginManifestSearchFieldCapabilities{},
		EmitZeroIfAbsent: (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestSearchField.
func (PluginManifestSearchField) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestSearchField"
}

// Kinds with a custom embedding builder omit this section.
type PluginManifestEmbed struct {
	// fields supplies inputs, in declaration order, used only to generate the text to be embedded.
	// Declaring an embedding field does not enable filtering embeddings by that field.
	Fields []PluginManifestEmbedField `json:"fields"`
}

// NewPluginManifestEmbed creates a new PluginManifestEmbed object.
func NewPluginManifestEmbed() *PluginManifestEmbed {
	return &PluginManifestEmbed{
		Fields: []PluginManifestEmbedField{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestEmbed.
func (PluginManifestEmbed) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestEmbed"
}

type PluginManifestEmbedField struct {
	// name labels this input in the embedding document.
	Name string `json:"name"`
	// path supplies a string or string array from the resource, using the same
	// dot-separated paths and [*] projections as searchFields.
	Path string `json:"path"`
}

// NewPluginManifestEmbedField creates a new PluginManifestEmbedField object.
func NewPluginManifestEmbedField() *PluginManifestEmbedField {
	return &PluginManifestEmbedField{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestEmbedField.
func (PluginManifestEmbedField) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestEmbedField"
}

type PluginManifestRawSchema map[string]interface{}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestRawSchema.
func (PluginManifestRawSchema) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestRawSchema"
}

type PluginManifestHealth struct {
	// Details contains HealthCheckDetails and its referenced OpenAPI schemas.
	Details *PluginManifestRawSchema `json:"details,omitempty"`
}

// NewPluginManifestHealth creates a new PluginManifestHealth object.
func NewPluginManifestHealth() *PluginManifestHealth {
	return &PluginManifestHealth{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestHealth.
func (PluginManifestHealth) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestHealth"
}

type PluginManifestQuery struct {
	// Validation for query types
	QueryTypes []PluginManifestQueryType `json:"queryTypes,omitempty"`
	// Example queries
	Examples []PluginManifestQueryExample `json:"examples,omitempty"`
}

// NewPluginManifestQuery creates a new PluginManifestQuery object.
func NewPluginManifestQuery() *PluginManifestQuery {
	return &PluginManifestQuery{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestQuery.
func (PluginManifestQuery) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestQuery"
}

type PluginManifestQueryType struct {
	Name           string                             `json:"name"`
	Description    *string                            `json:"description,omitempty"`
	Discriminators []PluginManifestQueryDiscriminator `json:"discriminators,omitempty"`
	Schema         PluginManifestRawSchema            `json:"schema"`
}

// NewPluginManifestQueryType creates a new PluginManifestQueryType object.
func NewPluginManifestQueryType() *PluginManifestQueryType {
	return &PluginManifestQueryType{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestQueryType.
func (PluginManifestQueryType) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestQueryType"
}

type PluginManifestQueryDiscriminator struct {
	// Typically "queryType", but it can be anything in the request
	Field string `json:"field"`
	Value string `json:"value"`
}

// NewPluginManifestQueryDiscriminator creates a new PluginManifestQueryDiscriminator object.
func NewPluginManifestQueryDiscriminator() *PluginManifestQueryDiscriminator {
	return &PluginManifestQueryDiscriminator{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestQueryDiscriminator.
func (PluginManifestQueryDiscriminator) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestQueryDiscriminator"
}

type PluginManifestQueryExample struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	QueryType   *string `json:"queryType,omitempty"`
	// A query as saved in a dashboard.
	SaveModel map[string]interface{} `json:"saveModel"`
}

// NewPluginManifestQueryExample creates a new PluginManifestQueryExample object.
func NewPluginManifestQueryExample() *PluginManifestQueryExample {
	return &PluginManifestQueryExample{
		SaveModel: map[string]interface{}{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestQueryExample.
func (PluginManifestQueryExample) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestQueryExample"
}

type PluginManifestSecureValue struct {
	// Key used in the secure value map
	// "*" indicates that any key will be accepted
	Key string `json:"key"`
	// Description explains how the secure value is used and where it should come from.
	// this text will be exposed in the openapi schema
	Description *string `json:"description,omitempty"`
}

// NewPluginManifestSecureValue creates a new PluginManifestSecureValue object.
func NewPluginManifestSecureValue() *PluginManifestSecureValue {
	return &PluginManifestSecureValue{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestSecureValue.
func (PluginManifestSecureValue) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestSecureValue"
}

// KindCapabilities applies to every version of this kind.
type PluginManifestKindCapabilities struct {
	Embed        *PluginManifestResourceEmbed `json:"embed,omitempty"`
	Storage      *PluginManifestStorage       `json:"storage,omitempty"`
	Search       *PluginManifestSearch        `json:"search,omitempty"`
	Provisioning *PluginManifestProvisioning  `json:"provisioning,omitempty"`
	Ui           *PluginManifestUI            `json:"ui,omitempty"`
}

// NewPluginManifestKindCapabilities creates a new PluginManifestKindCapabilities object.
func NewPluginManifestKindCapabilities() *PluginManifestKindCapabilities {
	return &PluginManifestKindCapabilities{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestKindCapabilities.
func (PluginManifestKindCapabilities) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestKindCapabilities"
}

type PluginManifestResourceEmbed struct {
	// reembedVersion is a manual revision for requesting re-embedding of existing resources, shared by all API versions.
	// Increase it when a backfill is needed; changing the declared inputs does not require a bump by itself.
	ReembedVersion int64 `json:"reembedVersion"`
}

// NewPluginManifestResourceEmbed creates a new PluginManifestResourceEmbed object.
func NewPluginManifestResourceEmbed() *PluginManifestResourceEmbed {
	return &PluginManifestResourceEmbed{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestResourceEmbed.
func (PluginManifestResourceEmbed) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestResourceEmbed"
}

type PluginManifestStorage struct {
	// listKeys controls whether generic list-keys endpoints are served. Omission defaults to enabled.
	ListKeys *bool `json:"listKeys,omitempty"`
}

// NewPluginManifestStorage creates a new PluginManifestStorage object.
func NewPluginManifestStorage() *PluginManifestStorage {
	return &PluginManifestStorage{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestStorage.
func (PluginManifestStorage) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestStorage"
}

// #Search declares which search endpoints are served for a kind.
type PluginManifestSearch struct {
	// endpoint declares whether the kind serves the /search endpoint.
	Endpoint *bool `json:"endpoint,omitempty"`
	// trash declares whether the kind serves the /trash endpoint,
	// which lists deleted resources of the kind.
	Trash *bool `json:"trash,omitempty"`
	// hybrid declares whether the kind serves the /search/hybrid endpoint.
	Hybrid *bool `json:"hybrid,omitempty"`
	// global declares whether the kind is included in the namespace-wide search index.
	Global *bool `json:"global,omitempty"`
}

// NewPluginManifestSearch creates a new PluginManifestSearch object.
func NewPluginManifestSearch() *PluginManifestSearch {
	return &PluginManifestSearch{
		Endpoint: (func(input bool) *bool { return &input })(true),
		Trash:    (func(input bool) *bool { return &input })(true),
		Hybrid:   (func(input bool) *bool { return &input })(false),
		Global:   (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestSearch.
func (PluginManifestSearch) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestSearch"
}

type PluginManifestProvisioning struct {
	// enabled declares whether provisioning manages resources of this kind.
	Enabled *bool `json:"enabled,omitempty"`
}

// NewPluginManifestProvisioning creates a new PluginManifestProvisioning object.
func NewPluginManifestProvisioning() *PluginManifestProvisioning {
	return &PluginManifestProvisioning{
		Enabled: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestProvisioning.
func (PluginManifestProvisioning) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestProvisioning"
}

type PluginManifestUI struct {
	// icon is the name of a Grafana UI icon for the kind.
	Icon *string `json:"icon,omitempty"`
	// route is the path of the page of one resource, such as "/a/my-app/widgets/{name}".
	// User interfaces replace {name} with the name of the resource.
	Route *string `json:"route,omitempty"`
	// createRoute is the path of the page that creates a resource of the kind, such as "/a/my-app/widgets/new".
	CreateRoute *string `json:"createRoute,omitempty"`
	// label is the English name of the kind as it reads inside a sentence, such as "widget".
	// Without it, user interfaces use kind.
	Label *string `json:"label,omitempty"`
	// labelPlural is the plural of label, such as "widgets".
	LabelPlural *string `json:"labelPlural,omitempty"`
}

// NewPluginManifestUI creates a new PluginManifestUI object.
func NewPluginManifestUI() *PluginManifestUI {
	return &PluginManifestUI{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestUI.
func (PluginManifestUI) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestUI"
}

type PluginManifestKindHooks struct {
	Mutation    *PluginManifestAdmissionHook     `json:"mutation,omitempty"`
	Validation  []PluginManifestAdmissionHook    `json:"validation,omitempty"`
	Conversions []PluginManifestObjectConversion `json:"conversions,omitempty"`
}

// NewPluginManifestKindHooks creates a new PluginManifestKindHooks object.
func NewPluginManifestKindHooks() *PluginManifestKindHooks {
	return &PluginManifestKindHooks{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestKindHooks.
func (PluginManifestKindHooks) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestKindHooks"
}

type PluginManifestAdmissionHook struct {
	Operations []PluginManifestAdmissionOperation   `json:"operations"`
	Default    *PluginManifestHookHandler           `json:"default,omitempty"`
	Versions   map[string]PluginManifestHookHandler `json:"versions,omitempty"`
}

// NewPluginManifestAdmissionHook creates a new PluginManifestAdmissionHook object.
func NewPluginManifestAdmissionHook() *PluginManifestAdmissionHook {
	return &PluginManifestAdmissionHook{
		Operations: []PluginManifestAdmissionOperation{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestAdmissionHook.
func (PluginManifestAdmissionHook) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestAdmissionHook"
}

type PluginManifestAdmissionOperation string

const (
	PluginManifestAdmissionOperationCreate  PluginManifestAdmissionOperation = "CREATE"
	PluginManifestAdmissionOperationUpdate  PluginManifestAdmissionOperation = "UPDATE"
	PluginManifestAdmissionOperationDelete  PluginManifestAdmissionOperation = "DELETE"
	PluginManifestAdmissionOperationConnect PluginManifestAdmissionOperation = "CONNECT"
	PluginManifestAdmissionOperationAll     PluginManifestAdmissionOperation = "*"
)

// OpenAPIModelName returns the OpenAPI model name for PluginManifestAdmissionOperation.
func (PluginManifestAdmissionOperation) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestAdmissionOperation"
}

type PluginManifestHookHandler struct {
	Engine      string  `json:"engine"`
	Description *string `json:"description,omitempty"`
	Script      *string `json:"script,omitempty"`
	Field       *string `json:"field,omitempty"`
	Message     *string `json:"message,omitempty"`
}

// NewPluginManifestHookHandler creates a new PluginManifestHookHandler object.
func NewPluginManifestHookHandler() *PluginManifestHookHandler {
	return &PluginManifestHookHandler{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestHookHandler.
func (PluginManifestHookHandler) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestHookHandler"
}

// A plugin rule without source and target is the default for this kind.
type PluginManifestObjectConversion struct {
	Source      *string `json:"source,omitempty"`
	Target      *string `json:"target,omitempty"`
	Description *string `json:"description,omitempty"`
	Engine      string  `json:"engine"`
	Script      *string `json:"script,omitempty"`
}

// NewPluginManifestObjectConversion creates a new PluginManifestObjectConversion object.
func NewPluginManifestObjectConversion() *PluginManifestObjectConversion {
	return &PluginManifestObjectConversion{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestObjectConversion.
func (PluginManifestObjectConversion) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestObjectConversion"
}

// #NamingStrategy declares what the name of an object of a kind means.
type PluginManifestNamingStrategy struct {
	// mode is the strategy: "owner" names objects for their owner (user-<id>, team-<id> or namespace).
	Mode string `json:"mode"`
	// owner holds the settings of the "owner" strategy.
	Owner PluginManifestOwnerNamingStrategy `json:"owner"`
}

// NewPluginManifestNamingStrategy creates a new PluginManifestNamingStrategy object.
func NewPluginManifestNamingStrategy() *PluginManifestNamingStrategy {
	return &PluginManifestNamingStrategy{
		Mode:  "owner",
		Owner: *NewPluginManifestOwnerNamingStrategy(),
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestNamingStrategy.
func (PluginManifestNamingStrategy) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestNamingStrategy"
}

type PluginManifestOwnerNamingStrategy struct {
	// owners are the kinds of owner a name can have.
	Owners []PluginManifestOwnerNamingStrategyOwners `json:"owners"`
	// allowOrgAdmin lets an org admin do anything to the kind, whoever owns the object.
	AllowOrgAdmin *bool `json:"allowOrgAdmin,omitempty"`
}

// NewPluginManifestOwnerNamingStrategy creates a new PluginManifestOwnerNamingStrategy object.
func NewPluginManifestOwnerNamingStrategy() *PluginManifestOwnerNamingStrategy {
	return &PluginManifestOwnerNamingStrategy{
		Owners: []PluginManifestOwnerNamingStrategyOwners{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestOwnerNamingStrategy.
func (PluginManifestOwnerNamingStrategy) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestOwnerNamingStrategy"
}

type PluginManifestRunnable struct {
	// The runnables target identifier
	Target string `json:"target"`
	// Explain what the target does (if non obvious from the target name)
	// TODO, this could have permissions declared that are different than the server required permissions
	Description *string `json:"description,omitempty"`
}

// NewPluginManifestRunnable creates a new PluginManifestRunnable object.
func NewPluginManifestRunnable() *PluginManifestRunnable {
	return &PluginManifestRunnable{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestRunnable.
func (PluginManifestRunnable) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestRunnable"
}

type PluginManifestRoles struct {
	Declare  map[string]PluginManifestRole `json:"declare,omitempty"`
	Bindings *PluginManifestRoleBindings   `json:"bindings,omitempty"`
}

// NewPluginManifestRoles creates a new PluginManifestRoles object.
func NewPluginManifestRoles() *PluginManifestRoles {
	return &PluginManifestRoles{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestRoles.
func (PluginManifestRoles) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestRoles"
}

type PluginManifestRole struct {
	Title       string                   `json:"title"`
	Description string                   `json:"description"`
	Kinds       []PluginManifestRoleKind `json:"kinds,omitempty"`
}

// NewPluginManifestRole creates a new PluginManifestRole object.
func NewPluginManifestRole() *PluginManifestRole {
	return &PluginManifestRole{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestRole.
func (PluginManifestRole) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestRole"
}

// Generation resolves optional groups in source CUE. Output groups are explicit.
// These grants apply across all versions; version is not part of access policy.
type PluginManifestRoleKind struct {
	Group         string   `json:"group"`
	Kind          string   `json:"kind"`
	Verbs         []string `json:"verbs,omitempty"`
	PermissionSet *string  `json:"permissionSet,omitempty"`
}

// NewPluginManifestRoleKind creates a new PluginManifestRoleKind object.
func NewPluginManifestRoleKind() *PluginManifestRoleKind {
	return &PluginManifestRoleKind{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestRoleKind.
func (PluginManifestRoleKind) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestRoleKind"
}

type PluginManifestRoleBindings struct {
	Viewer []string `json:"viewer,omitempty"`
	Editor []string `json:"editor,omitempty"`
	// TODO: Consider additional binding groups when host support is defined.
	Admin []string `json:"admin,omitempty"`
}

// NewPluginManifestRoleBindings creates a new PluginManifestRoleBindings object.
func NewPluginManifestRoleBindings() *PluginManifestRoleBindings {
	return &PluginManifestRoleBindings{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestRoleBindings.
func (PluginManifestRoleBindings) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestRoleBindings"
}

type PluginManifestAccess struct {
	// Granted to the plugin itself and delegated on caller tokens.
	Kinds []PluginManifestKindPermission `json:"kinds,omitempty"`
	// Delegated on caller tokens only.
	Delegated []PluginManifestKindPermission `json:"delegated,omitempty"`
	// Temporary legacy IAM action/scope grants.
	Permissions []PluginManifestPermission `json:"permissions,omitempty"`
}

// NewPluginManifestAccess creates a new PluginManifestAccess object.
func NewPluginManifestAccess() *PluginManifestAccess {
	return &PluginManifestAccess{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestAccess.
func (PluginManifestAccess) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestAccess"
}

// An empty resource covers every resource of the group.
type PluginManifestKindPermission struct {
	Group    string   `json:"group"`
	Resource string   `json:"resource"`
	Actions  []string `json:"actions,omitempty"`
}

// NewPluginManifestKindPermission creates a new PluginManifestKindPermission object.
func NewPluginManifestKindPermission() *PluginManifestKindPermission {
	return &PluginManifestKindPermission{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestKindPermission.
func (PluginManifestKindPermission) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestKindPermission"
}

type PluginManifestPermission struct {
	Action string `json:"action"`
	Scope  string `json:"scope"`
}

// NewPluginManifestPermission creates a new PluginManifestPermission object.
func NewPluginManifestPermission() *PluginManifestPermission {
	return &PluginManifestPermission{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestPermission.
func (PluginManifestPermission) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestPermission"
}

type PluginManifestSpec struct {
	// ID identifies the plugin and its settings API group: at most 63 characters, ending in -app
	// or -datasource. An app's ID names its settings group, so it has no dots.
	Id          string  `json:"id"`
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Version     *string `json:"version,omitempty"`
	// APIs declares the plugin ID group, its .datasource.grafana.app group, and groups ending in .ext.grafana.app.
	Apis []PluginManifestGroupDefinition `json:"apis"`
	// Server declares that this plugin serves handlers over gRPC.
	Server bool `json:"server"`
	// Named background tasks available for target selection.
	Runnable []PluginManifestRunnable `json:"runnable,omitempty"`
	// Roles and requested permissions apply across every API version.
	Roles  *PluginManifestRoles  `json:"roles,omitempty"`
	Access *PluginManifestAccess `json:"access,omitempty"`
}

// NewPluginManifestSpec creates a new PluginManifestSpec object.
func NewPluginManifestSpec() *PluginManifestSpec {
	return &PluginManifestSpec{
		Apis: []PluginManifestGroupDefinition{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestSpec.
func (PluginManifestSpec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestSpec"
}

type PluginManifestSearchFieldType string

const (
	PluginManifestSearchFieldTypeString  PluginManifestSearchFieldType = "string"
	PluginManifestSearchFieldTypeInt64   PluginManifestSearchFieldType = "int64"
	PluginManifestSearchFieldTypeDouble  PluginManifestSearchFieldType = "double"
	PluginManifestSearchFieldTypeBoolean PluginManifestSearchFieldType = "boolean"
	PluginManifestSearchFieldTypeDate    PluginManifestSearchFieldType = "date"
)

// OpenAPIModelName returns the OpenAPI model name for PluginManifestSearchFieldType.
func (PluginManifestSearchFieldType) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestSearchFieldType"
}

type PluginManifestSearchFieldCapabilities string

const (
	PluginManifestSearchFieldCapabilitiesFilter   PluginManifestSearchFieldCapabilities = "filter"
	PluginManifestSearchFieldCapabilitiesText     PluginManifestSearchFieldCapabilities = "text"
	PluginManifestSearchFieldCapabilitiesPartial  PluginManifestSearchFieldCapabilities = "partial"
	PluginManifestSearchFieldCapabilitiesSort     PluginManifestSearchFieldCapabilities = "sort"
	PluginManifestSearchFieldCapabilitiesFacet    PluginManifestSearchFieldCapabilities = "facet"
	PluginManifestSearchFieldCapabilitiesRetrieve PluginManifestSearchFieldCapabilities = "retrieve"
	PluginManifestSearchFieldCapabilitiesUnranked PluginManifestSearchFieldCapabilities = "unranked"
)

// OpenAPIModelName returns the OpenAPI model name for PluginManifestSearchFieldCapabilities.
func (PluginManifestSearchFieldCapabilities) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestSearchFieldCapabilities"
}

type PluginManifestOwnerNamingStrategyOwners string

const (
	PluginManifestOwnerNamingStrategyOwnersUser      PluginManifestOwnerNamingStrategyOwners = "user"
	PluginManifestOwnerNamingStrategyOwnersTeam      PluginManifestOwnerNamingStrategyOwners = "team"
	PluginManifestOwnerNamingStrategyOwnersNamespace PluginManifestOwnerNamingStrategyOwners = "namespace"
)

// OpenAPIModelName returns the OpenAPI model name for PluginManifestOwnerNamingStrategyOwners.
func (PluginManifestOwnerNamingStrategyOwners) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.apps.v1alpha1.PluginManifestOwnerNamingStrategyOwners"
}
