// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// +k8s:openapi-gen=true
type APIDefinitionResourceEmbed struct {
	// reembedVersion is a manual revision for requesting re-embedding of existing resources, shared by all API versions.
	// Increase it when a backfill is needed; changing the declared inputs does not require a bump by itself.
	ReembedVersion int64 `json:"reembedVersion"`
}

// NewAPIDefinitionResourceEmbed creates a new APIDefinitionResourceEmbed object.
func NewAPIDefinitionResourceEmbed() *APIDefinitionResourceEmbed {
	return &APIDefinitionResourceEmbed{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionResourceEmbed.
func (APIDefinitionResourceEmbed) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionResourceEmbed"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersion struct {
	// Name is the version name string, such as "v1" or "v1alpha1"
	Name string `json:"name"`
	// Rewrite declares an identical version. Runtime rewriting is not yet supported.
	Rewrite *string `json:"rewrite,omitempty"`
	// Served dictates whether this version is served by the API server.
	// A version cannot be removed from a manifest until it is no longer served.
	Served *bool `json:"served,omitempty"`
	// Kinds is a list of all the kinds served in this version.
	// Generally, kinds should exist in each version unless they have been deprecated (and no longer exist in a newer version)
	// or newly added (and didn't exist for older versions).
	Kinds []APIDefinitionManifestVersionKind `json:"kinds,omitempty"`
	// Routes is a section defining version-level custom resource routes.
	// These routes are registered at the same level as kinds, and thus should not conflict with existing kinds.
	// Deprecated: routes are now exposed under the openapi property
	Routes *APIDefinitionManifestVersionRoutes `json:"routes,omitempty"`
	// Define custom routes (cluster, namespaced, and sub-resources) and additional schemas
	Openapi *APIDefinitionManifestVersionOpenAPI `json:"openapi,omitempty"`
}

// NewAPIDefinitionManifestVersion creates a new APIDefinitionManifestVersion object.
func NewAPIDefinitionManifestVersion() *APIDefinitionManifestVersion {
	return &APIDefinitionManifestVersion{
		Served: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersion.
func (APIDefinitionManifestVersion) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersion"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKind struct {
	// Kind is the name of the kind. This should begin with a capital letter and be CamelCased
	Kind string `json:"kind"`
	// Plural is the human readable plural version of `kind`. This is optional and defaults to the kind + "s" if not present.
	Plural *string `json:"plural,omitempty"`
	// Resource is the lowercase plural used as the resource in the k8s GroupVersionResource URL.
	// This is optional and defaults to the lowercase of plural if not present.
	Resource *string `json:"resource,omitempty"`
	// Scope dictates the scope of the kind. This field must be the same for all versions of the kind.
	// Different values will result in an error or undefined behavior.
	Scope APIDefinitionManifestVersionKindScope `json:"scope"`
	// userReadable controls whether end users may get/list cluster-scoped resources of this kind.
	// Only meaningful when scope is "Cluster"; for namespaced kinds the field is ignored.
	UserReadable *bool `json:"userReadable,omitempty"`
	// folderScoped controls whether resources of this kind are scoped to folders.
	// Only meaningful when scope is "Namespaced"; for cluster-scoped kinds the field is ignored.
	// Defaults to true (folder-scoped).
	FolderScoped *bool                               `json:"folderScoped,omitempty"`
	Admission    *APIDefinitionAdmissionCapabilities `json:"admission,omitempty"`
	// Schemas is the components.schemas section of an OpenAPI document describing this Kind.
	// It must contain a key named the same as the `kind` field of the Kind.
	// Other fields may be present to be referenced by $ref tags in a schema,
	// and references should lead with '#/components/schemas/' just as they would in a standard OpenAPI document.
	// If route responses in the `routes` section reference a definition in '#/components/schemas',
	// that schema definition must exist in this section.
	Schemas map[string]interface{} `json:"schemas"`
	// Health controls the health endpoint and its details schema.
	Health *APIDefinitionManifestVersionKindHealth `json:"health,omitempty"`
	// Query enables the datasource query subresource.
	Query                    *APIDefinitionManifestVersionKindQuery  `json:"query,omitempty"`
	Secure                   []APIDefinitionSecureValue              `json:"secure,omitempty"`
	SelectableFields         []string                                `json:"selectableFields,omitempty"`
	AdditionalPrinterColumns []APIDefinitionAdditionalPrinterColumns `json:"additionalPrinterColumns,omitempty"`
	SearchFields             []APIDefinitionSearchField              `json:"searchFields,omitempty"`
	// storage declares storage-related behavior for this kind.
	Storage *APIDefinitionManifestVersionKindStorage `json:"storage,omitempty"`
	// fixedNames are names of objects of this kind that are never stored: the app
	// answers requests for them itself. A route at exactly <plural>/<name> is
	// allowed for each.
	FixedNames []string `json:"fixedNames,omitempty"`
	// namingStrategy declares what the name of an object of this kind means, and that
	// access to the object follows from it.
	NamingStrategy *APIDefinitionManifestVersionKindNamingStrategy `json:"namingStrategy,omitempty"`
	// search declares which search endpoints are served for this kind.
	// /search and /trash default to enabled; /search/hybrid and global index inclusion default to disabled.
	Search *APIDefinitionManifestVersionKindSearch `json:"search,omitempty"`
	// embed defines the embedding document independently of search fields.
	Embed *APIDefinitionManifestVersionKindEmbed `json:"embed,omitempty"`
	// extensions declares how other Grafana features, such as provisioning, treat this kind.
	Extensions *APIDefinitionManifestVersionKindExtensions `json:"extensions,omitempty"`
	// Conversion indicates whether this kind supports custom conversion behavior exposed by the Convert method in the App.
	// It may not prevent automatic conversion behavior between versions of the kind when set to false.
	// This field should be the same for all versions of the kind. Different values will result in an error or undefined behavior.
	Conversion *bool `json:"conversion,omitempty"`
	// Routes is a map of subresource route path to spec3.PathProps description of the route.
	// Currently the spec3.PathProps is not explicitly typed, but typing will be enfoced in the future.
	// Invalid payloads will not be parsed correctly and may cause undefined behavior.
	// Deprecated: routes now live in ManifestVersion#openapi
	Routes map[string]interface{} `json:"routes,omitempty"`
}

// NewAPIDefinitionManifestVersionKind creates a new APIDefinitionManifestVersionKind object.
func NewAPIDefinitionManifestVersionKind() *APIDefinitionManifestVersionKind {
	return &APIDefinitionManifestVersionKind{
		Scope:        APIDefinitionManifestVersionKindScopeNamespaced,
		UserReadable: (func(input bool) *bool { return &input })(false),
		FolderScoped: (func(input bool) *bool { return &input })(true),
		Schemas:      map[string]interface{}{},
		Conversion:   (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKind.
func (APIDefinitionManifestVersionKind) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKind"
}

// +k8s:openapi-gen=true
type APIDefinitionAdmissionCapabilities struct {
	Validation *APIDefinitionValidationCapability `json:"validation,omitempty"`
	Mutation   *APIDefinitionMutationCapability   `json:"mutation,omitempty"`
}

// NewAPIDefinitionAdmissionCapabilities creates a new APIDefinitionAdmissionCapabilities object.
func NewAPIDefinitionAdmissionCapabilities() *APIDefinitionAdmissionCapabilities {
	return &APIDefinitionAdmissionCapabilities{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionAdmissionCapabilities.
func (APIDefinitionAdmissionCapabilities) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionAdmissionCapabilities"
}

// +k8s:openapi-gen=true
type APIDefinitionValidationCapability struct {
	Operations []APIDefinitionAdmissionOperation `json:"operations"`
}

// NewAPIDefinitionValidationCapability creates a new APIDefinitionValidationCapability object.
func NewAPIDefinitionValidationCapability() *APIDefinitionValidationCapability {
	return &APIDefinitionValidationCapability{
		Operations: []APIDefinitionAdmissionOperation{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionValidationCapability.
func (APIDefinitionValidationCapability) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionValidationCapability"
}

// +k8s:openapi-gen=true
type APIDefinitionAdmissionOperation string

const (
	APIDefinitionAdmissionOperationCreate  APIDefinitionAdmissionOperation = "CREATE"
	APIDefinitionAdmissionOperationUpdate  APIDefinitionAdmissionOperation = "UPDATE"
	APIDefinitionAdmissionOperationDelete  APIDefinitionAdmissionOperation = "DELETE"
	APIDefinitionAdmissionOperationConnect APIDefinitionAdmissionOperation = "CONNECT"
	APIDefinitionAdmissionOperationAll     APIDefinitionAdmissionOperation = "*"
)

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionAdmissionOperation.
func (APIDefinitionAdmissionOperation) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionAdmissionOperation"
}

// +k8s:openapi-gen=true
type APIDefinitionMutationCapability struct {
	Operations []APIDefinitionAdmissionOperation `json:"operations"`
}

// NewAPIDefinitionMutationCapability creates a new APIDefinitionMutationCapability object.
func NewAPIDefinitionMutationCapability() *APIDefinitionMutationCapability {
	return &APIDefinitionMutationCapability{
		Operations: []APIDefinitionAdmissionOperation{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionMutationCapability.
func (APIDefinitionMutationCapability) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionMutationCapability"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindHealth struct {
	Endpoint *bool `json:"endpoint,omitempty"`
	// Details contains HealthCheckDetails and its referenced OpenAPI schemas.
	Details *APIDefinitionManifestVersionKindSchema `json:"details,omitempty"`
}

// NewAPIDefinitionManifestVersionKindHealth creates a new APIDefinitionManifestVersionKindHealth object.
func NewAPIDefinitionManifestVersionKindHealth() *APIDefinitionManifestVersionKindHealth {
	return &APIDefinitionManifestVersionKindHealth{
		Endpoint: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindHealth.
func (APIDefinitionManifestVersionKindHealth) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindHealth"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindSchema map[string]interface{}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindSchema.
func (APIDefinitionManifestVersionKindSchema) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindSchema"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindQuery struct {
	Endpoint *bool `json:"endpoint,omitempty"`
}

// NewAPIDefinitionManifestVersionKindQuery creates a new APIDefinitionManifestVersionKindQuery object.
func NewAPIDefinitionManifestVersionKindQuery() *APIDefinitionManifestVersionKindQuery {
	return &APIDefinitionManifestVersionKindQuery{
		Endpoint: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindQuery.
func (APIDefinitionManifestVersionKindQuery) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindQuery"
}

// +k8s:openapi-gen=true
type APIDefinitionSecureValue struct {
	// Key used in the secure value map
	// "*" indicates that any key will be accepted
	Key string `json:"key"`
	// Description explains how the secure value is used and where it should come from.
	// this text will be exposed in the openapi schema
	Description *string `json:"description,omitempty"`
}

// NewAPIDefinitionSecureValue creates a new APIDefinitionSecureValue object.
func NewAPIDefinitionSecureValue() *APIDefinitionSecureValue {
	return &APIDefinitionSecureValue{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionSecureValue.
func (APIDefinitionSecureValue) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionSecureValue"
}

// +k8s:openapi-gen=true
type APIDefinitionAdditionalPrinterColumns struct {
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

// NewAPIDefinitionAdditionalPrinterColumns creates a new APIDefinitionAdditionalPrinterColumns object.
func NewAPIDefinitionAdditionalPrinterColumns() *APIDefinitionAdditionalPrinterColumns {
	return &APIDefinitionAdditionalPrinterColumns{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionAdditionalPrinterColumns.
func (APIDefinitionAdditionalPrinterColumns) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionAdditionalPrinterColumns"
}

// #SearchField describes a field exposed for search indexing and querying.
// The type and capabilities values, and which capabilities are valid on which
// type, are defined by the searchfields package
// (github.com/grafana/grafana-plugin-sdk-go/v3/searchfields), the shared source of
// truth for both the SDK codegen validator and the runtime search backend.
// +k8s:openapi-gen=true
type APIDefinitionSearchField struct {
	// name is the field name as it appears in search documents and queries.
	Name string `json:"name"`
	// path is the JSON path within the resource that supplies this field's value
	// (for example "spec.email"). When omitted, the field is populated by a custom
	// document builder rather than read directly from the resource.
	Path *string `json:"path,omitempty"`
	// type is the value type of the field.
	Type APIDefinitionSearchFieldType `json:"type"`
	// array indicates that the field holds a list of values of the given type.
	Array *bool `json:"array,omitempty"`
	// capabilities lists what the field can be used for at query time, such as
	// filtering, full-text search, sorting, or faceting.
	Capabilities []APIDefinitionSearchFieldCapabilities `json:"capabilities"`
	// emitZeroIfAbsent indexes the type's zero value when path resolves to nothing,
	// so sort and range queries see every document. Without it, a document missing
	// the path omits the field entirely.
	EmitZeroIfAbsent *bool `json:"emitZeroIfAbsent,omitempty"`
	// description is a human readable description of the field.
	Description *string `json:"description,omitempty"`
}

// NewAPIDefinitionSearchField creates a new APIDefinitionSearchField object.
func NewAPIDefinitionSearchField() *APIDefinitionSearchField {
	return &APIDefinitionSearchField{
		Array:            (func(input bool) *bool { return &input })(false),
		Capabilities:     []APIDefinitionSearchFieldCapabilities{},
		EmitZeroIfAbsent: (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionSearchField.
func (APIDefinitionSearchField) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionSearchField"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindStorage struct {
	// listKeys controls whether generic list-keys endpoints are served. Omission defaults to enabled.
	ListKeys *bool `json:"listKeys,omitempty"`
}

// NewAPIDefinitionManifestVersionKindStorage creates a new APIDefinitionManifestVersionKindStorage object.
func NewAPIDefinitionManifestVersionKindStorage() *APIDefinitionManifestVersionKindStorage {
	return &APIDefinitionManifestVersionKindStorage{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindStorage.
func (APIDefinitionManifestVersionKindStorage) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindStorage"
}

// #ManifestVersionKindNamingStrategy declares what the name of an object of a kind means.
// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindNamingStrategy struct {
	// mode is the strategy: "owner" names objects for their owner (user-<id>, team-<id> or namespace).
	Mode string `json:"mode"`
	// owner holds the settings of the "owner" strategy.
	Owner *APIDefinitionManifestVersionKindNamingStrategyOwner `json:"owner,omitempty"`
}

// NewAPIDefinitionManifestVersionKindNamingStrategy creates a new APIDefinitionManifestVersionKindNamingStrategy object.
func NewAPIDefinitionManifestVersionKindNamingStrategy() *APIDefinitionManifestVersionKindNamingStrategy {
	return &APIDefinitionManifestVersionKindNamingStrategy{
		Mode: "owner",
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindNamingStrategy.
func (APIDefinitionManifestVersionKindNamingStrategy) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindNamingStrategy"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindNamingStrategyOwner struct {
	// owners are the kinds of owner a name can have.
	Owners []APIDefinitionManifestVersionKindNamingStrategyOwnerOwners `json:"owners"`
	// allowOrgAdmin lets an org admin do anything to the kind, whoever owns the object.
	AllowOrgAdmin *bool `json:"allowOrgAdmin,omitempty"`
}

// NewAPIDefinitionManifestVersionKindNamingStrategyOwner creates a new APIDefinitionManifestVersionKindNamingStrategyOwner object.
func NewAPIDefinitionManifestVersionKindNamingStrategyOwner() *APIDefinitionManifestVersionKindNamingStrategyOwner {
	return &APIDefinitionManifestVersionKindNamingStrategyOwner{
		Owners: []APIDefinitionManifestVersionKindNamingStrategyOwnerOwners{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindNamingStrategyOwner.
func (APIDefinitionManifestVersionKindNamingStrategyOwner) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindNamingStrategyOwner"
}

// #ManifestVersionKindSearch declares which search endpoints are served for a kind.
// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindSearch struct {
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

// NewAPIDefinitionManifestVersionKindSearch creates a new APIDefinitionManifestVersionKindSearch object.
func NewAPIDefinitionManifestVersionKindSearch() *APIDefinitionManifestVersionKindSearch {
	return &APIDefinitionManifestVersionKindSearch{
		Endpoint: (func(input bool) *bool { return &input })(true),
		Trash:    (func(input bool) *bool { return &input })(true),
		Hybrid:   (func(input bool) *bool { return &input })(false),
		Global:   (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindSearch.
func (APIDefinitionManifestVersionKindSearch) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindSearch"
}

// Kinds with a custom embedding builder omit this section.
// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindEmbed struct {
	// fields supplies inputs, in declaration order, used only to generate the text to be embedded.
	// Declaring an embedding field does not enable filtering embeddings by that field.
	Fields []APIDefinitionManifestVersionKindEmbedField `json:"fields"`
}

// NewAPIDefinitionManifestVersionKindEmbed creates a new APIDefinitionManifestVersionKindEmbed object.
func NewAPIDefinitionManifestVersionKindEmbed() *APIDefinitionManifestVersionKindEmbed {
	return &APIDefinitionManifestVersionKindEmbed{
		Fields: []APIDefinitionManifestVersionKindEmbedField{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindEmbed.
func (APIDefinitionManifestVersionKindEmbed) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindEmbed"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindEmbedField struct {
	// name labels this input in the embedding document.
	Name string `json:"name"`
	// path supplies a string or string array from the resource, using the same
	// dot-separated paths and [*] projections as searchFields.
	Path string `json:"path"`
}

// NewAPIDefinitionManifestVersionKindEmbedField creates a new APIDefinitionManifestVersionKindEmbedField object.
func NewAPIDefinitionManifestVersionKindEmbedField() *APIDefinitionManifestVersionKindEmbedField {
	return &APIDefinitionManifestVersionKindEmbedField{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindEmbedField.
func (APIDefinitionManifestVersionKindEmbedField) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindEmbedField"
}

// TODO: allow untyped keys for app-defined extensions, such as "kgatlas.ext.grafana.app", next to the typed ones.
// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindExtensions struct {
	// provisioning declares whether provisioning (Git Sync) manages this kind.
	Provisioning *APIDefinitionManifestVersionKindProvisioning `json:"provisioning,omitempty"`
	// ui declares how user interfaces display this kind.
	Ui *APIDefinitionManifestVersionKindUI `json:"ui,omitempty"`
}

// NewAPIDefinitionManifestVersionKindExtensions creates a new APIDefinitionManifestVersionKindExtensions object.
func NewAPIDefinitionManifestVersionKindExtensions() *APIDefinitionManifestVersionKindExtensions {
	return &APIDefinitionManifestVersionKindExtensions{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindExtensions.
func (APIDefinitionManifestVersionKindExtensions) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindExtensions"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindProvisioning struct {
	// enabled declares whether provisioning manages resources of this kind.
	Enabled *bool `json:"enabled,omitempty"`
}

// NewAPIDefinitionManifestVersionKindProvisioning creates a new APIDefinitionManifestVersionKindProvisioning object.
func NewAPIDefinitionManifestVersionKindProvisioning() *APIDefinitionManifestVersionKindProvisioning {
	return &APIDefinitionManifestVersionKindProvisioning{
		Enabled: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindProvisioning.
func (APIDefinitionManifestVersionKindProvisioning) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindProvisioning"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindUI struct {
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

// NewAPIDefinitionManifestVersionKindUI creates a new APIDefinitionManifestVersionKindUI object.
func NewAPIDefinitionManifestVersionKindUI() *APIDefinitionManifestVersionKindUI {
	return &APIDefinitionManifestVersionKindUI{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindUI.
func (APIDefinitionManifestVersionKindUI) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindUI"
}

// Deprecated: custom routes are moved to the openapi section
// +k8s:openapi-gen=true
type APIDefinitionManifestVersionRoutes struct {
	// Namespaced is a map of namespace-scoped route paths to spec3.PathProps description of the route.
	// Currently the spec3.PathProps is not explicitly typed, but typing will be enfoced in the future.
	// Invalid payloads will not be parsed correctly and may cause undefined behavior.
	Namespaced map[string]interface{} `json:"namespaced,omitempty"`
	// Cluster is a map of cluster-scoped route paths to spec3.PathProps description of the route.
	// Currently the spec3.PathProps is not explicitly typed, but typing will be enfoced in the future.
	// Invalid payloads will not be parsed correctly and may cause undefined behavior.
	Cluster map[string]interface{} `json:"cluster,omitempty"`
	// Schemas contains additional schemas referenced by requests/responses for namespaced and cluster routes.
	// If route responses in the `namespaced` or `cluster` section reference a definition in '#/components/schemas',
	// that schema definition must exist in this section.
	Schemas map[string]interface{} `json:"schemas,omitempty"`
}

// NewAPIDefinitionManifestVersionRoutes creates a new APIDefinitionManifestVersionRoutes object.
func NewAPIDefinitionManifestVersionRoutes() *APIDefinitionManifestVersionRoutes {
	return &APIDefinitionManifestVersionRoutes{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionRoutes.
func (APIDefinitionManifestVersionRoutes) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionRoutes"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionOpenAPI struct {
	// The path values are relative to the version root (eg, they do NOT include /apis/{group}/{version})
	Paths      map[string]interface{}                                 `json:"paths"`
	Components *APIDefinitionV1alpha1ManifestVersionOpenAPIComponents `json:"components,omitempty"`
}

// NewAPIDefinitionManifestVersionOpenAPI creates a new APIDefinitionManifestVersionOpenAPI object.
func NewAPIDefinitionManifestVersionOpenAPI() *APIDefinitionManifestVersionOpenAPI {
	return &APIDefinitionManifestVersionOpenAPI{
		Paths: map[string]interface{}{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionOpenAPI.
func (APIDefinitionManifestVersionOpenAPI) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionOpenAPI"
}

// +k8s:openapi-gen=true
type APIDefinitionKindPermission struct {
	Group    string   `json:"group"`
	Resource string   `json:"resource"`
	Actions  []string `json:"actions"`
}

// NewAPIDefinitionKindPermission creates a new APIDefinitionKindPermission object.
func NewAPIDefinitionKindPermission() *APIDefinitionKindPermission {
	return &APIDefinitionKindPermission{
		Actions: []string{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionKindPermission.
func (APIDefinitionKindPermission) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionKindPermission"
}

// +k8s:openapi-gen=true
type APIDefinitionOperatorInfo struct {
	// URL is the URL of the operator's HTTPS endpoint, including port if non-standard (443).
	// It should be a URL which the API server can access.
	Url *string `json:"url,omitempty"`
	// Webhooks contains information about the various webhook paths.
	Webhooks *APIDefinitionOperatorWebhookProperties `json:"webhooks,omitempty"`
}

// NewAPIDefinitionOperatorInfo creates a new APIDefinitionOperatorInfo object.
func NewAPIDefinitionOperatorInfo() *APIDefinitionOperatorInfo {
	return &APIDefinitionOperatorInfo{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionOperatorInfo.
func (APIDefinitionOperatorInfo) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionOperatorInfo"
}

// +k8s:openapi-gen=true
type APIDefinitionOperatorWebhookProperties struct {
	ConversionPath *string `json:"conversionPath,omitempty"`
	ValidationPath *string `json:"validationPath,omitempty"`
	MutationPath   *string `json:"mutationPath,omitempty"`
}

// NewAPIDefinitionOperatorWebhookProperties creates a new APIDefinitionOperatorWebhookProperties object.
func NewAPIDefinitionOperatorWebhookProperties() *APIDefinitionOperatorWebhookProperties {
	return &APIDefinitionOperatorWebhookProperties{
		ConversionPath: (func(input string) *string { return &input })("/convert"),
		ValidationPath: (func(input string) *string { return &input })("/validate"),
		MutationPath:   (func(input string) *string { return &input })("/mutate"),
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionOperatorWebhookProperties.
func (APIDefinitionOperatorWebhookProperties) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionOperatorWebhookProperties"
}

// +k8s:openapi-gen=true
type APIDefinitionRole struct {
	// Title will be used as the role title in grafana
	Title string `json:"title"`
	// Description is used as the role description in grafana, displayed in the UI and API responses
	Description string                  `json:"description"`
	Kinds       []APIDefinitionRoleKind `json:"kinds,omitempty"`
	// Routes is a list of route names to match.
	// To match the same route in multiple versions, it should share the same name.
	Routes []string `json:"routes,omitempty"`
}

// NewAPIDefinitionRole creates a new APIDefinitionRole object.
func NewAPIDefinitionRole() *APIDefinitionRole {
	return &APIDefinitionRole{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionRole.
func (APIDefinitionRole) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionRole"
}

// +k8s:openapi-gen=true
type APIDefinitionRoleKind interface{}

// +k8s:openapi-gen=true
type APIDefinitionRoleKindWithPermissionSet struct {
	Kind          string                                              `json:"kind"`
	PermissionSet APIDefinitionRoleKindWithPermissionSetPermissionSet `json:"permissionSet"`
}

// NewAPIDefinitionRoleKindWithPermissionSet creates a new APIDefinitionRoleKindWithPermissionSet object.
func NewAPIDefinitionRoleKindWithPermissionSet() *APIDefinitionRoleKindWithPermissionSet {
	return &APIDefinitionRoleKindWithPermissionSet{
		PermissionSet: APIDefinitionRoleKindWithPermissionSetPermissionSetViewer,
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionRoleKindWithPermissionSet.
func (APIDefinitionRoleKindWithPermissionSet) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionRoleKindWithPermissionSet"
}

// +k8s:openapi-gen=true
type APIDefinitionRoleKindWithVerbs struct {
	Kind  string   `json:"kind"`
	Verbs []string `json:"verbs"`
}

// NewAPIDefinitionRoleKindWithVerbs creates a new APIDefinitionRoleKindWithVerbs object.
func NewAPIDefinitionRoleKindWithVerbs() *APIDefinitionRoleKindWithVerbs {
	return &APIDefinitionRoleKindWithVerbs{
		Verbs: []string{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionRoleKindWithVerbs.
func (APIDefinitionRoleKindWithVerbs) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionRoleKindWithVerbs"
}

// +k8s:openapi-gen=true
type APIDefinitionSpec struct {
	// AppName is the unique ID of the app
	AppName string `json:"appName"`
	// AppDisplayName is the display name of the app, which can contain any printable characters
	AppDisplayName string `json:"appDisplayName"`
	Group          string `json:"group"`
	// Embed configures declarative embeddings by resource name (the lowercase plural) within this app's group.
	// Custom embedding builders omit their entry and define their content version in Go.
	Embed map[string]APIDefinitionResourceEmbed `json:"embed,omitempty"`
	// Versions is the list of versions for this manifest, in order.
	Versions []APIDefinitionManifestVersion `json:"versions"`
	// PreferredVersion is the preferred version for API use. If empty, it will use the latest from versions.
	PreferredVersion *string `json:"preferredVersion,omitempty"`
	// ExtraPermissions contains additional permissions needed for an app's backend component to operate.
	// Apps implicitly have all permissions for kinds they managed (defined in `kinds`).
	ExtraPermissions *APIDefinitionV1alpha1SpecExtraPermissions `json:"extraPermissions,omitempty"`
	// DryRunKinds is ignored. grafana-app-sdk's manifest operator read it to validate kinds without
	// installing them as CustomResourceDefinitions; v3 does not install kinds, and keeps the field
	// so that manifests written for grafana-app-sdk still decode.
	DryRunKinds *bool `json:"dryRunKinds,omitempty"`
	// Operator has information about the operator being run for the app, if there is one.
	// When present, it can indicate to the API server the URL and paths for webhooks, if applicable.
	// This is only required if you run your app as an operator and any of your kinds support webhooks for validation,
	// mutation, or conversion.
	Operator *APIDefinitionOperatorInfo `json:"operator,omitempty"`
	// Roles contains information for new user roles associated with this app.
	// It is a map of the role name (e.g. "dashboard:reader") to the set of permissions on resources managed by this app.
	Roles map[string]APIDefinitionRole `json:"roles,omitempty"`
	// RoleBindings binds the roles specified in Roles to groups.
	// Basic groups are "anonymous", "viewer", "editor", and "admin".
	// Additional groups are specified under "additional"
	RoleBindings *APIDefinitionV1alpha1SpecRoleBindings `json:"roleBindings,omitempty"`
}

// NewAPIDefinitionSpec creates a new APIDefinitionSpec object.
func NewAPIDefinitionSpec() *APIDefinitionSpec {
	return &APIDefinitionSpec{
		Versions:    []APIDefinitionManifestVersion{},
		DryRunKinds: (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionSpec.
func (APIDefinitionSpec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionSpec"
}

// +k8s:openapi-gen=true
type APIDefinitionV1alpha1ManifestVersionOpenAPIComponents struct {
	Schemas   map[string]interface{} `json:"schemas,omitempty"`
	Responses map[string]interface{} `json:"responses,omitempty"`
	Examples  map[string]interface{} `json:"examples,omitempty"`
}

// NewAPIDefinitionV1alpha1ManifestVersionOpenAPIComponents creates a new APIDefinitionV1alpha1ManifestVersionOpenAPIComponents object.
func NewAPIDefinitionV1alpha1ManifestVersionOpenAPIComponents() *APIDefinitionV1alpha1ManifestVersionOpenAPIComponents {
	return &APIDefinitionV1alpha1ManifestVersionOpenAPIComponents{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionV1alpha1ManifestVersionOpenAPIComponents.
func (APIDefinitionV1alpha1ManifestVersionOpenAPIComponents) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionV1alpha1ManifestVersionOpenAPIComponents"
}

// +k8s:openapi-gen=true
type APIDefinitionV1alpha1SpecExtraPermissions struct {
	// accessKinds is a list of KindPermission objects for accessing additional kinds provided by other apps.
	// They are granted to the app's own identity, and delegated on tokens issued on behalf of a caller.
	AccessKinds []APIDefinitionKindPermission `json:"accessKinds"`
	// delegatedAccessKinds is a list of KindPermission objects delegated on tokens issued on behalf of a caller only,
	// where they narrow what the caller may do. They are never granted to the app's own identity.
	DelegatedAccessKinds []APIDefinitionKindPermission `json:"delegatedAccessKinds,omitempty"`
}

// NewAPIDefinitionV1alpha1SpecExtraPermissions creates a new APIDefinitionV1alpha1SpecExtraPermissions object.
func NewAPIDefinitionV1alpha1SpecExtraPermissions() *APIDefinitionV1alpha1SpecExtraPermissions {
	return &APIDefinitionV1alpha1SpecExtraPermissions{
		AccessKinds: []APIDefinitionKindPermission{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionV1alpha1SpecExtraPermissions.
func (APIDefinitionV1alpha1SpecExtraPermissions) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionV1alpha1SpecExtraPermissions"
}

// +k8s:openapi-gen=true
type APIDefinitionV1alpha1SpecRoleBindings struct {
	Viewer     []string            `json:"viewer,omitempty"`
	Editor     []string            `json:"editor,omitempty"`
	Admin      []string            `json:"admin,omitempty"`
	Additional map[string][]string `json:"additional,omitempty"`
}

// NewAPIDefinitionV1alpha1SpecRoleBindings creates a new APIDefinitionV1alpha1SpecRoleBindings object.
func NewAPIDefinitionV1alpha1SpecRoleBindings() *APIDefinitionV1alpha1SpecRoleBindings {
	return &APIDefinitionV1alpha1SpecRoleBindings{}
}

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionV1alpha1SpecRoleBindings.
func (APIDefinitionV1alpha1SpecRoleBindings) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionV1alpha1SpecRoleBindings"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindScope string

const (
	APIDefinitionManifestVersionKindScopeNamespaced APIDefinitionManifestVersionKindScope = "Namespaced"
	APIDefinitionManifestVersionKindScopeCluster    APIDefinitionManifestVersionKindScope = "Cluster"
)

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindScope.
func (APIDefinitionManifestVersionKindScope) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindScope"
}

// +k8s:openapi-gen=true
type APIDefinitionSearchFieldType string

const (
	APIDefinitionSearchFieldTypeString  APIDefinitionSearchFieldType = "string"
	APIDefinitionSearchFieldTypeInt64   APIDefinitionSearchFieldType = "int64"
	APIDefinitionSearchFieldTypeDouble  APIDefinitionSearchFieldType = "double"
	APIDefinitionSearchFieldTypeBoolean APIDefinitionSearchFieldType = "boolean"
	APIDefinitionSearchFieldTypeDate    APIDefinitionSearchFieldType = "date"
)

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionSearchFieldType.
func (APIDefinitionSearchFieldType) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionSearchFieldType"
}

// +k8s:openapi-gen=true
type APIDefinitionSearchFieldCapabilities string

const (
	APIDefinitionSearchFieldCapabilitiesFilter   APIDefinitionSearchFieldCapabilities = "filter"
	APIDefinitionSearchFieldCapabilitiesText     APIDefinitionSearchFieldCapabilities = "text"
	APIDefinitionSearchFieldCapabilitiesPartial  APIDefinitionSearchFieldCapabilities = "partial"
	APIDefinitionSearchFieldCapabilitiesSort     APIDefinitionSearchFieldCapabilities = "sort"
	APIDefinitionSearchFieldCapabilitiesFacet    APIDefinitionSearchFieldCapabilities = "facet"
	APIDefinitionSearchFieldCapabilitiesRetrieve APIDefinitionSearchFieldCapabilities = "retrieve"
	APIDefinitionSearchFieldCapabilitiesUnranked APIDefinitionSearchFieldCapabilities = "unranked"
)

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionSearchFieldCapabilities.
func (APIDefinitionSearchFieldCapabilities) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionSearchFieldCapabilities"
}

// +k8s:openapi-gen=true
type APIDefinitionManifestVersionKindNamingStrategyOwnerOwners string

const (
	APIDefinitionManifestVersionKindNamingStrategyOwnerOwnersUser      APIDefinitionManifestVersionKindNamingStrategyOwnerOwners = "user"
	APIDefinitionManifestVersionKindNamingStrategyOwnerOwnersTeam      APIDefinitionManifestVersionKindNamingStrategyOwnerOwners = "team"
	APIDefinitionManifestVersionKindNamingStrategyOwnerOwnersNamespace APIDefinitionManifestVersionKindNamingStrategyOwnerOwners = "namespace"
)

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionManifestVersionKindNamingStrategyOwnerOwners.
func (APIDefinitionManifestVersionKindNamingStrategyOwnerOwners) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionManifestVersionKindNamingStrategyOwnerOwners"
}

// +k8s:openapi-gen=true
type APIDefinitionRoleKindWithPermissionSetPermissionSet string

const (
	APIDefinitionRoleKindWithPermissionSetPermissionSetViewer APIDefinitionRoleKindWithPermissionSetPermissionSet = "viewer"
	APIDefinitionRoleKindWithPermissionSetPermissionSetEditor APIDefinitionRoleKindWithPermissionSetPermissionSet = "editor"
	APIDefinitionRoleKindWithPermissionSetPermissionSetAdmin  APIDefinitionRoleKindWithPermissionSetPermissionSet = "admin"
)

// OpenAPIModelName returns the OpenAPI model name for APIDefinitionRoleKindWithPermissionSetPermissionSet.
func (APIDefinitionRoleKindWithPermissionSetPermissionSet) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.APIDefinitionRoleKindWithPermissionSetPermissionSet"
}
