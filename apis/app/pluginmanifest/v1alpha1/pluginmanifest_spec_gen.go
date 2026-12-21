// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// The PluginManifest version determines the schema of every API group.
// +k8s:openapi-gen=true
type API struct {
	Group string `json:"group"`
	// Versions is the list of versions for this manifest, in order.
	Versions []GroupDefinitionSchemaVersionDefinition `json:"versions"`
	// Kind definitions keyed by kind name.
	Kinds map[string]GroupDefinitionSchemaKindDefinition `json:"kinds,omitempty"`
	// PreferredVersion is the preferred version for API use. If empty, it will use the latest from versions.
	PreferredVersion *string `json:"preferredVersion,omitempty"`
}

// NewAPI creates a new API object.
func NewAPI() *API {
	return &API{
		Versions: []GroupDefinitionSchemaVersionDefinition{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for API.
func (API) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.API"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaVersionDefinition struct {
	// Name is the version name string, such as "v1" or "v1alpha1"
	Name string `json:"name"`
	// Rewrite declares an identical version. Runtime rewriting is not yet supported.
	Rewrite *string `json:"rewrite,omitempty"`
	// Served dictates whether this version is served by the API server.
	// A version cannot be removed from a manifest until it is no longer served.
	Served *bool `json:"served,omitempty"`
	// Define custom routes (cluster, namespaced, and sub-resources) and additional schemas
	Openapi *GroupDefinitionSchemaVersionOpenAPI `json:"openapi,omitempty"`
}

// NewGroupDefinitionSchemaVersionDefinition creates a new GroupDefinitionSchemaVersionDefinition object.
func NewGroupDefinitionSchemaVersionDefinition() *GroupDefinitionSchemaVersionDefinition {
	return &GroupDefinitionSchemaVersionDefinition{
		Served: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaVersionDefinition.
func (GroupDefinitionSchemaVersionDefinition) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaVersionDefinition"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaVersionOpenAPI struct {
	// The path values are relative to the version root (eg, they do NOT include /apis/{group}/{version})
	Paths      map[string]interface{}                                 `json:"paths"`
	Components *V1alpha1GroupDefinitionSchemaVersionOpenAPIComponents `json:"components,omitempty"`
}

// NewGroupDefinitionSchemaVersionOpenAPI creates a new GroupDefinitionSchemaVersionOpenAPI object.
func NewGroupDefinitionSchemaVersionOpenAPI() *GroupDefinitionSchemaVersionOpenAPI {
	return &GroupDefinitionSchemaVersionOpenAPI{
		Paths: map[string]interface{}{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaVersionOpenAPI.
func (GroupDefinitionSchemaVersionOpenAPI) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaVersionOpenAPI"
}

// Shared properties, hooks and version-specific definitions of a kind.
// +k8s:openapi-gen=true
type GroupDefinitionSchemaKindDefinition struct {
	Resource string `json:"resource"`
	Plural   string `json:"plural"`
	// Omission makes this kind namespaced.
	ClusterScoped *GroupDefinitionSchemaClusterScopedKind `json:"clusterScoped,omitempty"`
	// folderScoped controls whether resources of this kind are scoped to folders.
	// Only meaningful when namespaced is true; for cluster-scoped kinds the field is ignored.
	// Defaults to true (folder-scoped).
	FolderScoped *bool `json:"folderScoped,omitempty"`
	// Schemas and field mappings keyed by concrete API version.
	Versions     map[string]GroupDefinitionSchemaVersionedKindDefinition `json:"versions"`
	Capabilities *GroupDefinitionSchemaKindCapabilities                  `json:"capabilities,omitempty"`
	Hooks        *GroupDefinitionSchemaKindHooks                         `json:"hooks,omitempty"`
	// fixedNames are names of objects of this kind that are never stored: the app
	// answers requests for them itself. A route at exactly <plural>/<name> is
	// allowed for each.
	FixedNames []string `json:"fixedNames,omitempty"`
	// namingStrategy declares what the name of an object of this kind means, and that
	// access to the object follows from it.
	NamingStrategy *GroupDefinitionSchemaManifestVersionKindNamingStrategy `json:"namingStrategy,omitempty"`
}

// NewGroupDefinitionSchemaKindDefinition creates a new GroupDefinitionSchemaKindDefinition object.
func NewGroupDefinitionSchemaKindDefinition() *GroupDefinitionSchemaKindDefinition {
	return &GroupDefinitionSchemaKindDefinition{
		FolderScoped: (func(input bool) *bool { return &input })(true),
		Versions:     map[string]GroupDefinitionSchemaVersionedKindDefinition{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaKindDefinition.
func (GroupDefinitionSchemaKindDefinition) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaKindDefinition"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaClusterScopedKind struct {
	// Allow end users to get and list this cluster-scoped kind.
	UserReadable bool `json:"userReadable"`
}

// NewGroupDefinitionSchemaClusterScopedKind creates a new GroupDefinitionSchemaClusterScopedKind object.
func NewGroupDefinitionSchemaClusterScopedKind() *GroupDefinitionSchemaClusterScopedKind {
	return &GroupDefinitionSchemaClusterScopedKind{
		UserReadable: false,
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaClusterScopedKind.
func (GroupDefinitionSchemaClusterScopedKind) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaClusterScopedKind"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaVersionedKindDefinition struct {
	SelectableFields []string                           `json:"selectableFields,omitempty"`
	SearchFields     []GroupDefinitionSchemaSearchField `json:"searchFields,omitempty"`
	// Embed defines the embedding document independently of search fields.
	Embed *GroupDefinitionSchemaManifestVersionKindEmbed `json:"embed,omitempty"`
	// Schemas is the components.schemas section of an OpenAPI document describing this Kind.
	// It must contain an entry matching the kind name.
	// Other fields may be present to be referenced by $ref tags in a schema,
	// and references should lead with '#/components/schemas/' just as they would in a standard OpenAPI document.
	// If route responses in the `routes` section reference a definition in '#/components/schemas',
	// that schema definition must exist in this section.
	Schemas GroupDefinitionSchemaManifestVersionKindSchema `json:"schemas"`
	// Health controls the health endpoint and its details schema.
	Health *GroupDefinitionSchemaManifestVersionKindHealth `json:"health,omitempty"`
	// Query enables the datasource query subresource.
	Query                    *GroupDefinitionSchemaManifestVersionKindQuery  `json:"query,omitempty"`
	Secure                   []GroupDefinitionSchemaSecureValue              `json:"secure,omitempty"`
	AdditionalPrinterColumns []GroupDefinitionSchemaAdditionalPrinterColumns `json:"additionalPrinterColumns,omitempty"`
	// Routes is a map of subresource route path to spec3.PathProps description of the route.
	// Currently the spec3.PathProps is not explicitly typed, but typing will be enfoced in the future.
	// Invalid payloads will not be parsed correctly and may cause undefined behavior.
	Routes map[string]interface{} `json:"routes,omitempty"`
}

// NewGroupDefinitionSchemaVersionedKindDefinition creates a new GroupDefinitionSchemaVersionedKindDefinition object.
func NewGroupDefinitionSchemaVersionedKindDefinition() *GroupDefinitionSchemaVersionedKindDefinition {
	return &GroupDefinitionSchemaVersionedKindDefinition{}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaVersionedKindDefinition.
func (GroupDefinitionSchemaVersionedKindDefinition) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaVersionedKindDefinition"
}

// #SearchField describes a field exposed for search indexing and querying.
// The type and capabilities values, and which capabilities are valid on which
// type, are defined by the searchfields package
// (github.com/grafana/grafana-plugin-sdk-go/v3/searchfields), the shared source of
// truth for both the SDK codegen validator and the runtime search backend.
// +k8s:openapi-gen=true
type GroupDefinitionSchemaSearchField struct {
	// name is the field name as it appears in search documents and queries.
	Name string `json:"name"`
	// path is the JSON path within the resource that supplies this field's value
	// (for example "spec.email"). When omitted, the field is populated by a custom
	// document builder rather than read directly from the resource.
	Path *string `json:"path,omitempty"`
	// type is the value type of the field.
	Type GroupDefinitionSchemaSearchFieldType `json:"type"`
	// array indicates that the field holds a list of values of the given type.
	Array *bool `json:"array,omitempty"`
	// capabilities lists what the field can be used for at query time, such as
	// filtering, full-text search, sorting, or faceting.
	Capabilities []GroupDefinitionSchemaSearchFieldCapabilities `json:"capabilities"`
	// emitZeroIfAbsent indexes the type's zero value when path resolves to nothing,
	// so sort and range queries see every document. Without it, a document missing
	// the path omits the field entirely.
	EmitZeroIfAbsent *bool `json:"emitZeroIfAbsent,omitempty"`
	// description is a human readable description of the field.
	Description *string `json:"description,omitempty"`
}

// NewGroupDefinitionSchemaSearchField creates a new GroupDefinitionSchemaSearchField object.
func NewGroupDefinitionSchemaSearchField() *GroupDefinitionSchemaSearchField {
	return &GroupDefinitionSchemaSearchField{
		Array:            (func(input bool) *bool { return &input })(false),
		Capabilities:     []GroupDefinitionSchemaSearchFieldCapabilities{},
		EmitZeroIfAbsent: (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaSearchField.
func (GroupDefinitionSchemaSearchField) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaSearchField"
}

// Kinds with a custom embedding builder omit this section.
// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindEmbed struct {
	// fields supplies inputs, in declaration order, used only to generate the text to be embedded.
	// Declaring an embedding field does not enable filtering embeddings by that field.
	Fields []GroupDefinitionSchemaManifestVersionKindEmbedField `json:"fields"`
}

// NewGroupDefinitionSchemaManifestVersionKindEmbed creates a new GroupDefinitionSchemaManifestVersionKindEmbed object.
func NewGroupDefinitionSchemaManifestVersionKindEmbed() *GroupDefinitionSchemaManifestVersionKindEmbed {
	return &GroupDefinitionSchemaManifestVersionKindEmbed{
		Fields: []GroupDefinitionSchemaManifestVersionKindEmbedField{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindEmbed.
func (GroupDefinitionSchemaManifestVersionKindEmbed) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindEmbed"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindEmbedField struct {
	// name labels this input in the embedding document.
	Name string `json:"name"`
	// path supplies a string or string array from the resource, using the same
	// dot-separated paths and [*] projections as searchFields.
	Path string `json:"path"`
}

// NewGroupDefinitionSchemaManifestVersionKindEmbedField creates a new GroupDefinitionSchemaManifestVersionKindEmbedField object.
func NewGroupDefinitionSchemaManifestVersionKindEmbedField() *GroupDefinitionSchemaManifestVersionKindEmbedField {
	return &GroupDefinitionSchemaManifestVersionKindEmbedField{}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindEmbedField.
func (GroupDefinitionSchemaManifestVersionKindEmbedField) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindEmbedField"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindSchema map[string]interface{}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindSchema.
func (GroupDefinitionSchemaManifestVersionKindSchema) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindSchema"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindHealth struct {
	Endpoint *bool `json:"endpoint,omitempty"`
	// Details contains HealthCheckDetails and its referenced OpenAPI schemas.
	Details *GroupDefinitionSchemaManifestVersionKindSchema `json:"details,omitempty"`
}

// NewGroupDefinitionSchemaManifestVersionKindHealth creates a new GroupDefinitionSchemaManifestVersionKindHealth object.
func NewGroupDefinitionSchemaManifestVersionKindHealth() *GroupDefinitionSchemaManifestVersionKindHealth {
	return &GroupDefinitionSchemaManifestVersionKindHealth{
		Endpoint: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindHealth.
func (GroupDefinitionSchemaManifestVersionKindHealth) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindHealth"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindQuery struct {
	Endpoint *bool `json:"endpoint,omitempty"`
}

// NewGroupDefinitionSchemaManifestVersionKindQuery creates a new GroupDefinitionSchemaManifestVersionKindQuery object.
func NewGroupDefinitionSchemaManifestVersionKindQuery() *GroupDefinitionSchemaManifestVersionKindQuery {
	return &GroupDefinitionSchemaManifestVersionKindQuery{
		Endpoint: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindQuery.
func (GroupDefinitionSchemaManifestVersionKindQuery) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindQuery"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaSecureValue struct {
	// Key used in the secure value map
	// "*" indicates that any key will be accepted
	Key string `json:"key"`
	// Description explains how the secure value is used and where it should come from.
	// this text will be exposed in the openapi schema
	Description *string `json:"description,omitempty"`
}

// NewGroupDefinitionSchemaSecureValue creates a new GroupDefinitionSchemaSecureValue object.
func NewGroupDefinitionSchemaSecureValue() *GroupDefinitionSchemaSecureValue {
	return &GroupDefinitionSchemaSecureValue{}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaSecureValue.
func (GroupDefinitionSchemaSecureValue) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaSecureValue"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaAdditionalPrinterColumns struct {
	// name is a human readable name for the column.
	Name string `json:"name"`
	// type is an OpenAPI type definition for this column.
	// See https://github.com/OAI/OpenAPI-Specification/blob/master/versions/2.0.md#data-types for details.
	Type string `json:"type"`
	// format is an optional OpenAPI type definition for this column. The 'name' format is applied
	// to the primary identifier column to assist in clients identifying column is the resource name.
	// See https://github.com/OAI/OpenAPI-Specification/blob/master/versions/2.0.md#data-types for details.
	Format *string `json:"format,omitempty"`
	// description is a human readable description of this column.
	Description *string `json:"description,omitempty"`
	// priority is an integer defining the relative importance of this column compared to others. Lower
	// numbers are considered higher priority. Columns that may be omitted in limited space scenarios
	// should be given a priority greater than 0.
	Priority *int32 `json:"priority,omitempty"`
	// jsonPath is a simple JSON path (i.e. with array notation) which is evaluated against
	// each custom resource to produce the value for this column.
	JsonPath string `json:"jsonPath"`
}

// NewGroupDefinitionSchemaAdditionalPrinterColumns creates a new GroupDefinitionSchemaAdditionalPrinterColumns object.
func NewGroupDefinitionSchemaAdditionalPrinterColumns() *GroupDefinitionSchemaAdditionalPrinterColumns {
	return &GroupDefinitionSchemaAdditionalPrinterColumns{}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaAdditionalPrinterColumns.
func (GroupDefinitionSchemaAdditionalPrinterColumns) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaAdditionalPrinterColumns"
}

// KindCapabilities applies to every version of this kind.
// +k8s:openapi-gen=true
type GroupDefinitionSchemaKindCapabilities struct {
	Embed        *GroupDefinitionSchemaResourceEmbed                   `json:"embed,omitempty"`
	Storage      *GroupDefinitionSchemaManifestVersionKindStorage      `json:"storage,omitempty"`
	Search       *GroupDefinitionSchemaManifestVersionKindSearch       `json:"search,omitempty"`
	Provisioning *GroupDefinitionSchemaManifestVersionKindProvisioning `json:"provisioning,omitempty"`
	Ui           *GroupDefinitionSchemaManifestVersionKindUI           `json:"ui,omitempty"`
}

// NewGroupDefinitionSchemaKindCapabilities creates a new GroupDefinitionSchemaKindCapabilities object.
func NewGroupDefinitionSchemaKindCapabilities() *GroupDefinitionSchemaKindCapabilities {
	return &GroupDefinitionSchemaKindCapabilities{}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaKindCapabilities.
func (GroupDefinitionSchemaKindCapabilities) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaKindCapabilities"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaResourceEmbed struct {
	// reembedVersion is a manual revision for requesting re-embedding of existing resources, shared by all API versions.
	// Increase it when a backfill is needed; changing the declared inputs does not require a bump by itself.
	ReembedVersion int64 `json:"reembedVersion"`
}

// NewGroupDefinitionSchemaResourceEmbed creates a new GroupDefinitionSchemaResourceEmbed object.
func NewGroupDefinitionSchemaResourceEmbed() *GroupDefinitionSchemaResourceEmbed {
	return &GroupDefinitionSchemaResourceEmbed{}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaResourceEmbed.
func (GroupDefinitionSchemaResourceEmbed) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaResourceEmbed"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindStorage struct {
	// listKeys controls whether generic list-keys endpoints are served. Omission defaults to enabled.
	ListKeys *bool `json:"listKeys,omitempty"`
}

// NewGroupDefinitionSchemaManifestVersionKindStorage creates a new GroupDefinitionSchemaManifestVersionKindStorage object.
func NewGroupDefinitionSchemaManifestVersionKindStorage() *GroupDefinitionSchemaManifestVersionKindStorage {
	return &GroupDefinitionSchemaManifestVersionKindStorage{}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindStorage.
func (GroupDefinitionSchemaManifestVersionKindStorage) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindStorage"
}

// #ManifestVersionKindSearch declares which search endpoints are served for a kind.
// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindSearch struct {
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

// NewGroupDefinitionSchemaManifestVersionKindSearch creates a new GroupDefinitionSchemaManifestVersionKindSearch object.
func NewGroupDefinitionSchemaManifestVersionKindSearch() *GroupDefinitionSchemaManifestVersionKindSearch {
	return &GroupDefinitionSchemaManifestVersionKindSearch{
		Endpoint: (func(input bool) *bool { return &input })(true),
		Trash:    (func(input bool) *bool { return &input })(true),
		Hybrid:   (func(input bool) *bool { return &input })(false),
		Global:   (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindSearch.
func (GroupDefinitionSchemaManifestVersionKindSearch) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindSearch"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindProvisioning struct {
	// enabled declares whether provisioning manages resources of this kind.
	Enabled *bool `json:"enabled,omitempty"`
}

// NewGroupDefinitionSchemaManifestVersionKindProvisioning creates a new GroupDefinitionSchemaManifestVersionKindProvisioning object.
func NewGroupDefinitionSchemaManifestVersionKindProvisioning() *GroupDefinitionSchemaManifestVersionKindProvisioning {
	return &GroupDefinitionSchemaManifestVersionKindProvisioning{
		Enabled: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindProvisioning.
func (GroupDefinitionSchemaManifestVersionKindProvisioning) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindProvisioning"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindUI struct {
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
	// labelPlural is the plural of label, such as "widgets". Without it, user interfaces use plural.
	LabelPlural *string `json:"labelPlural,omitempty"`
}

// NewGroupDefinitionSchemaManifestVersionKindUI creates a new GroupDefinitionSchemaManifestVersionKindUI object.
func NewGroupDefinitionSchemaManifestVersionKindUI() *GroupDefinitionSchemaManifestVersionKindUI {
	return &GroupDefinitionSchemaManifestVersionKindUI{}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindUI.
func (GroupDefinitionSchemaManifestVersionKindUI) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindUI"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaKindHooks struct {
	Mutation    *GroupDefinitionSchemaAdmissionHook     `json:"mutation,omitempty"`
	Validation  []GroupDefinitionSchemaAdmissionHook    `json:"validation,omitempty"`
	Conversions []GroupDefinitionSchemaObjectConversion `json:"conversions,omitempty"`
}

// NewGroupDefinitionSchemaKindHooks creates a new GroupDefinitionSchemaKindHooks object.
func NewGroupDefinitionSchemaKindHooks() *GroupDefinitionSchemaKindHooks {
	return &GroupDefinitionSchemaKindHooks{}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaKindHooks.
func (GroupDefinitionSchemaKindHooks) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaKindHooks"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaAdmissionHook struct {
	Operations []GroupDefinitionSchemaAdmissionOperation   `json:"operations"`
	Default    *GroupDefinitionSchemaHookHandler           `json:"default,omitempty"`
	Versions   map[string]GroupDefinitionSchemaHookHandler `json:"versions,omitempty"`
}

// NewGroupDefinitionSchemaAdmissionHook creates a new GroupDefinitionSchemaAdmissionHook object.
func NewGroupDefinitionSchemaAdmissionHook() *GroupDefinitionSchemaAdmissionHook {
	return &GroupDefinitionSchemaAdmissionHook{
		Operations: []GroupDefinitionSchemaAdmissionOperation{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaAdmissionHook.
func (GroupDefinitionSchemaAdmissionHook) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaAdmissionHook"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaAdmissionOperation string

const (
	GroupDefinitionSchemaAdmissionOperationCreate  GroupDefinitionSchemaAdmissionOperation = "CREATE"
	GroupDefinitionSchemaAdmissionOperationUpdate  GroupDefinitionSchemaAdmissionOperation = "UPDATE"
	GroupDefinitionSchemaAdmissionOperationDelete  GroupDefinitionSchemaAdmissionOperation = "DELETE"
	GroupDefinitionSchemaAdmissionOperationConnect GroupDefinitionSchemaAdmissionOperation = "CONNECT"
	GroupDefinitionSchemaAdmissionOperationAll     GroupDefinitionSchemaAdmissionOperation = "*"
)

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaAdmissionOperation.
func (GroupDefinitionSchemaAdmissionOperation) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaAdmissionOperation"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaHookHandler struct {
	Engine      string  `json:"engine"`
	Description *string `json:"description,omitempty"`
	Script      *string `json:"script,omitempty"`
	Field       *string `json:"field,omitempty"`
	Message     *string `json:"message,omitempty"`
}

// NewGroupDefinitionSchemaHookHandler creates a new GroupDefinitionSchemaHookHandler object.
func NewGroupDefinitionSchemaHookHandler() *GroupDefinitionSchemaHookHandler {
	return &GroupDefinitionSchemaHookHandler{}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaHookHandler.
func (GroupDefinitionSchemaHookHandler) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaHookHandler"
}

// A plugin rule without source and target is the default for this kind.
// +k8s:openapi-gen=true
type GroupDefinitionSchemaObjectConversion struct {
	Source      *string `json:"source,omitempty"`
	Target      *string `json:"target,omitempty"`
	Description *string `json:"description,omitempty"`
	Engine      string  `json:"engine"`
	Script      *string `json:"script,omitempty"`
}

// NewGroupDefinitionSchemaObjectConversion creates a new GroupDefinitionSchemaObjectConversion object.
func NewGroupDefinitionSchemaObjectConversion() *GroupDefinitionSchemaObjectConversion {
	return &GroupDefinitionSchemaObjectConversion{}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaObjectConversion.
func (GroupDefinitionSchemaObjectConversion) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaObjectConversion"
}

// #ManifestVersionKindNamingStrategy declares what the name of an object of a kind means.
// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindNamingStrategy struct {
	// mode is the strategy: "owner" names objects for their owner (user-<id>, team-<id> or namespace).
	Mode string `json:"mode"`
	// owner holds the settings of the "owner" strategy.
	Owner *GroupDefinitionSchemaManifestVersionKindNamingStrategyOwner `json:"owner,omitempty"`
}

// NewGroupDefinitionSchemaManifestVersionKindNamingStrategy creates a new GroupDefinitionSchemaManifestVersionKindNamingStrategy object.
func NewGroupDefinitionSchemaManifestVersionKindNamingStrategy() *GroupDefinitionSchemaManifestVersionKindNamingStrategy {
	return &GroupDefinitionSchemaManifestVersionKindNamingStrategy{
		Mode: "owner",
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindNamingStrategy.
func (GroupDefinitionSchemaManifestVersionKindNamingStrategy) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindNamingStrategy"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindNamingStrategyOwner struct {
	// owners are the kinds of owner a name can have.
	Owners []GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwners `json:"owners"`
	// allowOrgAdmin lets an org admin do anything to the kind, whoever owns the object.
	AllowOrgAdmin *bool `json:"allowOrgAdmin,omitempty"`
}

// NewGroupDefinitionSchemaManifestVersionKindNamingStrategyOwner creates a new GroupDefinitionSchemaManifestVersionKindNamingStrategyOwner object.
func NewGroupDefinitionSchemaManifestVersionKindNamingStrategyOwner() *GroupDefinitionSchemaManifestVersionKindNamingStrategyOwner {
	return &GroupDefinitionSchemaManifestVersionKindNamingStrategyOwner{
		Owners: []GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwners{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindNamingStrategyOwner.
func (GroupDefinitionSchemaManifestVersionKindNamingStrategyOwner) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindNamingStrategyOwner"
}

// +k8s:openapi-gen=true
type Runnable struct {
	// The runnables target identifier
	Target string `json:"target"`
	// Explain what the target does (if non obvious from the target name)
	// TODO, this could have permissions declared that are different than the server required permissions
	Description *string `json:"description,omitempty"`
}

// NewRunnable creates a new Runnable object.
func NewRunnable() *Runnable {
	return &Runnable{}
}

// OpenAPIModelName returns the OpenAPI model name for Runnable.
func (Runnable) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Runnable"
}

// +k8s:openapi-gen=true
type Roles struct {
	Declare  map[string]Role        `json:"declare,omitempty"`
	Bindings *V1alpha1RolesBindings `json:"bindings,omitempty"`
}

// NewRoles creates a new Roles object.
func NewRoles() *Roles {
	return &Roles{}
}

// OpenAPIModelName returns the OpenAPI model name for Roles.
func (Roles) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Roles"
}

// +k8s:openapi-gen=true
type Role struct {
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Kinds       []RoleKind `json:"kinds,omitempty"`
}

// NewRole creates a new Role object.
func NewRole() *Role {
	return &Role{}
}

// OpenAPIModelName returns the OpenAPI model name for Role.
func (Role) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Role"
}

// Generation resolves optional groups in source CUE. Output groups are explicit.
// These grants apply across all versions; version is not part of access policy.
// +k8s:openapi-gen=true
type RoleKind struct {
	Group         string   `json:"group"`
	Kind          string   `json:"kind"`
	Verbs         []string `json:"verbs,omitempty"`
	PermissionSet *string  `json:"permissionSet,omitempty"`
}

// NewRoleKind creates a new RoleKind object.
func NewRoleKind() *RoleKind {
	return &RoleKind{}
}

// OpenAPIModelName returns the OpenAPI model name for RoleKind.
func (RoleKind) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.RoleKind"
}

// +k8s:openapi-gen=true
type Access struct {
	// Granted to the plugin itself and delegated on caller tokens.
	Kinds []KindPermission `json:"kinds,omitempty"`
	// Delegated on caller tokens only.
	Delegated []KindPermission `json:"delegated,omitempty"`
	// Temporary legacy IAM action/scope grants.
	Permissions []Permission `json:"permissions,omitempty"`
}

// NewAccess creates a new Access object.
func NewAccess() *Access {
	return &Access{}
}

// OpenAPIModelName returns the OpenAPI model name for Access.
func (Access) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Access"
}

// +k8s:openapi-gen=true
type KindPermission struct {
	Group    string   `json:"group"`
	Resource string   `json:"resource"`
	Actions  []string `json:"actions,omitempty"`
}

// NewKindPermission creates a new KindPermission object.
func NewKindPermission() *KindPermission {
	return &KindPermission{}
}

// OpenAPIModelName returns the OpenAPI model name for KindPermission.
func (KindPermission) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.KindPermission"
}

// +k8s:openapi-gen=true
type Permission struct {
	Action string `json:"action"`
	Scope  string `json:"scope"`
}

// NewPermission creates a new Permission object.
func NewPermission() *Permission {
	return &Permission{}
}

// OpenAPIModelName returns the OpenAPI model name for Permission.
func (Permission) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Permission"
}

// +k8s:openapi-gen=true
type Spec struct {
	// ID identifies the plugin and its settings API group.
	Id          string  `json:"id"`
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Version     *string `json:"version,omitempty"`
	// APIs declares the plugin ID group, its .datasource.grafana.app group, and groups ending in .ext.grafana.app.
	Apis []API `json:"apis"`
	// Server declares that this plugin serves handlers over gRPC.
	Server bool `json:"server"`
	// Named background tasks available for target selection.
	Runnable []Runnable `json:"runnable,omitempty"`
	// Roles and requested permissions apply across every API version.
	Roles  *Roles  `json:"roles,omitempty"`
	Access *Access `json:"access,omitempty"`
}

// NewSpec creates a new Spec object.
func NewSpec() *Spec {
	return &Spec{
		Apis: []API{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for Spec.
func (Spec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Spec"
}

// +k8s:openapi-gen=true
type V1alpha1GroupDefinitionSchemaVersionOpenAPIComponents struct {
	Schemas   map[string]interface{} `json:"schemas,omitempty"`
	Responses map[string]interface{} `json:"responses,omitempty"`
	Examples  map[string]interface{} `json:"examples,omitempty"`
}

// NewV1alpha1GroupDefinitionSchemaVersionOpenAPIComponents creates a new V1alpha1GroupDefinitionSchemaVersionOpenAPIComponents object.
func NewV1alpha1GroupDefinitionSchemaVersionOpenAPIComponents() *V1alpha1GroupDefinitionSchemaVersionOpenAPIComponents {
	return &V1alpha1GroupDefinitionSchemaVersionOpenAPIComponents{}
}

// OpenAPIModelName returns the OpenAPI model name for V1alpha1GroupDefinitionSchemaVersionOpenAPIComponents.
func (V1alpha1GroupDefinitionSchemaVersionOpenAPIComponents) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.V1alpha1GroupDefinitionSchemaVersionOpenAPIComponents"
}

// +k8s:openapi-gen=true
type V1alpha1RolesBindings struct {
	Viewer []string `json:"viewer,omitempty"`
	Editor []string `json:"editor,omitempty"`
	// TODO: Consider additional binding groups when host support is defined.
	Admin []string `json:"admin,omitempty"`
}

// NewV1alpha1RolesBindings creates a new V1alpha1RolesBindings object.
func NewV1alpha1RolesBindings() *V1alpha1RolesBindings {
	return &V1alpha1RolesBindings{}
}

// OpenAPIModelName returns the OpenAPI model name for V1alpha1RolesBindings.
func (V1alpha1RolesBindings) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.V1alpha1RolesBindings"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaSearchFieldType string

const (
	GroupDefinitionSchemaSearchFieldTypeString  GroupDefinitionSchemaSearchFieldType = "string"
	GroupDefinitionSchemaSearchFieldTypeInt64   GroupDefinitionSchemaSearchFieldType = "int64"
	GroupDefinitionSchemaSearchFieldTypeDouble  GroupDefinitionSchemaSearchFieldType = "double"
	GroupDefinitionSchemaSearchFieldTypeBoolean GroupDefinitionSchemaSearchFieldType = "boolean"
	GroupDefinitionSchemaSearchFieldTypeDate    GroupDefinitionSchemaSearchFieldType = "date"
)

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaSearchFieldType.
func (GroupDefinitionSchemaSearchFieldType) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaSearchFieldType"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaSearchFieldCapabilities string

const (
	GroupDefinitionSchemaSearchFieldCapabilitiesFilter   GroupDefinitionSchemaSearchFieldCapabilities = "filter"
	GroupDefinitionSchemaSearchFieldCapabilitiesText     GroupDefinitionSchemaSearchFieldCapabilities = "text"
	GroupDefinitionSchemaSearchFieldCapabilitiesPartial  GroupDefinitionSchemaSearchFieldCapabilities = "partial"
	GroupDefinitionSchemaSearchFieldCapabilitiesSort     GroupDefinitionSchemaSearchFieldCapabilities = "sort"
	GroupDefinitionSchemaSearchFieldCapabilitiesFacet    GroupDefinitionSchemaSearchFieldCapabilities = "facet"
	GroupDefinitionSchemaSearchFieldCapabilitiesRetrieve GroupDefinitionSchemaSearchFieldCapabilities = "retrieve"
	GroupDefinitionSchemaSearchFieldCapabilitiesUnranked GroupDefinitionSchemaSearchFieldCapabilities = "unranked"
)

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaSearchFieldCapabilities.
func (GroupDefinitionSchemaSearchFieldCapabilities) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaSearchFieldCapabilities"
}

// +k8s:openapi-gen=true
type GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwners string

const (
	GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwnersUser      GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwners = "user"
	GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwnersTeam      GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwners = "team"
	GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwnersNamespace GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwners = "namespace"
)

// OpenAPIModelName returns the OpenAPI model name for GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwners.
func (GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwners) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.GroupDefinitionSchemaManifestVersionKindNamingStrategyOwnerOwners"
}
