// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// +k8s:openapi-gen=true
type ResourceEmbed struct {
	// reembedVersion is a manual revision for requesting re-embedding of existing resources, shared by all API versions.
	// Increase it when a backfill is needed; changing the declared inputs does not require a bump by itself.
	ReembedVersion int64 `json:"reembedVersion"`
}

// NewResourceEmbed creates a new ResourceEmbed object.
func NewResourceEmbed() *ResourceEmbed {
	return &ResourceEmbed{}
}

// OpenAPIModelName returns the OpenAPI model name for ResourceEmbed.
func (ResourceEmbed) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ResourceEmbed"
}

// +k8s:openapi-gen=true
type ManifestVersion struct {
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
	Kinds []ManifestVersionKind `json:"kinds,omitempty"`
	// Routes is a section defining version-level custom resource routes.
	// These routes are registered at the same level as kinds, and thus should not conflict with existing kinds.
	// Deprecated: routes are now exposed under the openapi property
	Routes *ManifestVersionRoutes `json:"routes,omitempty"`
	// Define custom routes (cluster, namespaced, and sub-resources) and additional schemas
	Openapi *ManifestVersionOpenAPI `json:"openapi,omitempty"`
}

// NewManifestVersion creates a new ManifestVersion object.
func NewManifestVersion() *ManifestVersion {
	return &ManifestVersion{
		Served: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersion.
func (ManifestVersion) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersion"
}

// +k8s:openapi-gen=true
type ManifestVersionKind struct {
	// Kind is the name of the kind. This should begin with a capital letter and be CamelCased
	Kind string `json:"kind"`
	// Plural is the human readable plural version of `kind`. This is optional and defaults to the kind + "s" if not present.
	Plural *string `json:"plural,omitempty"`
	// Resource is the lowercase plural used as the resource in the k8s GroupVersionResource URL.
	// This is optional and defaults to the lowercase of plural if not present.
	Resource *string `json:"resource,omitempty"`
	// Scope dictates the scope of the kind. This field must be the same for all versions of the kind.
	// Different values will result in an error or undefined behavior.
	Scope ManifestVersionKindScope `json:"scope"`
	// userReadable controls whether end users may get/list cluster-scoped resources of this kind.
	// Only meaningful when scope is "Cluster"; for namespaced kinds the field is ignored.
	UserReadable *bool `json:"userReadable,omitempty"`
	// folderScoped controls whether resources of this kind are scoped to folders.
	// Only meaningful when scope is "Namespaced"; for cluster-scoped kinds the field is ignored.
	// Defaults to true (folder-scoped).
	FolderScoped *bool                  `json:"folderScoped,omitempty"`
	Admission    *AdmissionCapabilities `json:"admission,omitempty"`
	// Schemas is the components.schemas section of an OpenAPI document describing this Kind.
	// It must contain a key named the same as the `kind` field of the Kind.
	// Other fields may be present to be referenced by $ref tags in a schema,
	// and references should lead with '#/components/schemas/' just as they would in a standard OpenAPI document.
	// If route responses in the `routes` section reference a definition in '#/components/schemas',
	// that schema definition must exist in this section.
	Schemas map[string]interface{} `json:"schemas"`
	// Health controls the health endpoint and its details schema.
	Health *ManifestVersionKindHealth `json:"health,omitempty"`
	// Query enables the datasource query subresource.
	Query                    *ManifestVersionKindQuery  `json:"query,omitempty"`
	Secure                   []SecureValue              `json:"secure,omitempty"`
	AdditionalPrinterColumns []AdditionalPrinterColumns `json:"additionalPrinterColumns,omitempty"`
	// fixedNames are names of objects of this kind that are never stored: the app
	// answers requests for them itself. A route at exactly <plural>/<name> is
	// allowed for each.
	FixedNames []string `json:"fixedNames,omitempty"`
	// namingStrategy declares what the name of an object of this kind means, and that
	// access to the object follows from it.
	NamingStrategy *ManifestVersionKindNamingStrategy `json:"namingStrategy,omitempty"`
	// Conversion indicates whether this kind supports custom conversion behavior exposed by the Convert method in the App.
	// It may not prevent automatic conversion behavior between versions of the kind when set to false.
	// This field should be the same for all versions of the kind. Different values will result in an error or undefined behavior.
	Conversion       *bool         `json:"conversion,omitempty"`
	SelectableFields []string      `json:"selectableFields,omitempty"`
	SearchFields     []SearchField `json:"searchFields,omitempty"`
	// storage declares storage-related behavior for this kind.
	Storage *ManifestVersionKindStorage `json:"storage,omitempty"`
	// search declares which search endpoints are served for this kind.
	// /search and /trash default to enabled; /search/hybrid and global index inclusion default to disabled.
	Search *ManifestVersionKindSearch `json:"search,omitempty"`
	// embed defines the embedding document independently of search fields.
	Embed *ManifestVersionKindEmbed `json:"embed,omitempty"`
	// Routes is a map of subresource route path to spec3.PathProps description of the route.
	// Currently the spec3.PathProps is not explicitly typed, but typing will be enfoced in the future.
	// Invalid payloads will not be parsed correctly and may cause undefined behavior.
	// Deprecated: routes now live in ManifestVersion#openapi
	Routes map[string]interface{} `json:"routes,omitempty"`
	// extensions declares how other Grafana features, such as provisioning, treat this kind.
	Extensions *ManifestVersionKindExtensions `json:"extensions,omitempty"`
}

// NewManifestVersionKind creates a new ManifestVersionKind object.
func NewManifestVersionKind() *ManifestVersionKind {
	return &ManifestVersionKind{
		Scope:        ManifestVersionKindScopeNamespaced,
		UserReadable: (func(input bool) *bool { return &input })(false),
		FolderScoped: (func(input bool) *bool { return &input })(true),
		Schemas:      map[string]interface{}{},
		Conversion:   (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKind.
func (ManifestVersionKind) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKind"
}

// +k8s:openapi-gen=true
type AdmissionCapabilities struct {
	Validation *ValidationCapability `json:"validation,omitempty"`
	Mutation   *MutationCapability   `json:"mutation,omitempty"`
}

// NewAdmissionCapabilities creates a new AdmissionCapabilities object.
func NewAdmissionCapabilities() *AdmissionCapabilities {
	return &AdmissionCapabilities{}
}

// OpenAPIModelName returns the OpenAPI model name for AdmissionCapabilities.
func (AdmissionCapabilities) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.AdmissionCapabilities"
}

// +k8s:openapi-gen=true
type ValidationCapability struct {
	Operations []AdmissionOperation `json:"operations"`
}

// NewValidationCapability creates a new ValidationCapability object.
func NewValidationCapability() *ValidationCapability {
	return &ValidationCapability{
		Operations: []AdmissionOperation{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for ValidationCapability.
func (ValidationCapability) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ValidationCapability"
}

// +k8s:openapi-gen=true
type AdmissionOperation string

const (
	AdmissionOperationCreate  AdmissionOperation = "CREATE"
	AdmissionOperationUpdate  AdmissionOperation = "UPDATE"
	AdmissionOperationDelete  AdmissionOperation = "DELETE"
	AdmissionOperationConnect AdmissionOperation = "CONNECT"
	AdmissionOperationAll     AdmissionOperation = "*"
)

// OpenAPIModelName returns the OpenAPI model name for AdmissionOperation.
func (AdmissionOperation) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.AdmissionOperation"
}

// +k8s:openapi-gen=true
type MutationCapability struct {
	Operations []AdmissionOperation `json:"operations"`
}

// NewMutationCapability creates a new MutationCapability object.
func NewMutationCapability() *MutationCapability {
	return &MutationCapability{
		Operations: []AdmissionOperation{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for MutationCapability.
func (MutationCapability) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.MutationCapability"
}

// +k8s:openapi-gen=true
type ManifestVersionKindHealth struct {
	Endpoint *bool `json:"endpoint,omitempty"`
	// Details contains HealthCheckDetails and its referenced OpenAPI schemas.
	Details *ManifestVersionKindSchema `json:"details,omitempty"`
}

// NewManifestVersionKindHealth creates a new ManifestVersionKindHealth object.
func NewManifestVersionKindHealth() *ManifestVersionKindHealth {
	return &ManifestVersionKindHealth{
		Endpoint: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindHealth.
func (ManifestVersionKindHealth) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindHealth"
}

// +k8s:openapi-gen=true
type ManifestVersionKindSchema map[string]interface{}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindSchema.
func (ManifestVersionKindSchema) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindSchema"
}

// +k8s:openapi-gen=true
type ManifestVersionKindQuery struct {
	Endpoint *bool `json:"endpoint,omitempty"`
}

// NewManifestVersionKindQuery creates a new ManifestVersionKindQuery object.
func NewManifestVersionKindQuery() *ManifestVersionKindQuery {
	return &ManifestVersionKindQuery{
		Endpoint: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindQuery.
func (ManifestVersionKindQuery) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindQuery"
}

// +k8s:openapi-gen=true
type SecureValue struct {
	// Key used in the secure value map
	// "*" indicates that any key will be accepted
	Key string `json:"key"`
	// Description explains how the secure value is used and where it should come from.
	// this text will be exposed in the openapi schema
	Description *string `json:"description,omitempty"`
}

// NewSecureValue creates a new SecureValue object.
func NewSecureValue() *SecureValue {
	return &SecureValue{}
}

// OpenAPIModelName returns the OpenAPI model name for SecureValue.
func (SecureValue) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.SecureValue"
}

// +k8s:openapi-gen=true
type AdditionalPrinterColumns struct {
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

// NewAdditionalPrinterColumns creates a new AdditionalPrinterColumns object.
func NewAdditionalPrinterColumns() *AdditionalPrinterColumns {
	return &AdditionalPrinterColumns{}
}

// OpenAPIModelName returns the OpenAPI model name for AdditionalPrinterColumns.
func (AdditionalPrinterColumns) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.AdditionalPrinterColumns"
}

// #ManifestVersionKindNamingStrategy declares what the name of an object of a kind means.
// +k8s:openapi-gen=true
type ManifestVersionKindNamingStrategy struct {
	// mode is the strategy: "owner" names objects for their owner (user-<id>, team-<id> or namespace).
	Mode string `json:"mode"`
	// owner holds the settings of the "owner" strategy.
	Owner *ManifestVersionKindNamingStrategyOwner `json:"owner,omitempty"`
}

// NewManifestVersionKindNamingStrategy creates a new ManifestVersionKindNamingStrategy object.
func NewManifestVersionKindNamingStrategy() *ManifestVersionKindNamingStrategy {
	return &ManifestVersionKindNamingStrategy{
		Mode: "owner",
	}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindNamingStrategy.
func (ManifestVersionKindNamingStrategy) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindNamingStrategy"
}

// +k8s:openapi-gen=true
type ManifestVersionKindNamingStrategyOwner struct {
	// owners are the kinds of owner a name can have.
	Owners []ManifestVersionKindNamingStrategyOwnerOwners `json:"owners"`
	// allowOrgAdmin lets an org admin do anything to the kind, whoever owns the object.
	AllowOrgAdmin *bool `json:"allowOrgAdmin,omitempty"`
}

// NewManifestVersionKindNamingStrategyOwner creates a new ManifestVersionKindNamingStrategyOwner object.
func NewManifestVersionKindNamingStrategyOwner() *ManifestVersionKindNamingStrategyOwner {
	return &ManifestVersionKindNamingStrategyOwner{
		Owners: []ManifestVersionKindNamingStrategyOwnerOwners{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindNamingStrategyOwner.
func (ManifestVersionKindNamingStrategyOwner) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindNamingStrategyOwner"
}

// #SearchField describes a field exposed for search indexing and querying.
// The type and capabilities values, and which capabilities are valid on which
// type, are defined by the searchfields package
// (github.com/grafana/grafana-plugin-sdk-go/v3/searchfields), the shared source of
// truth for both the SDK codegen validator and the runtime search backend.
// +k8s:openapi-gen=true
type SearchField struct {
	// name is the field name as it appears in search documents and queries.
	Name string `json:"name"`
	// path is the JSON path within the resource that supplies this field's value
	// (for example "spec.email"). When omitted, the field is populated by a custom
	// document builder rather than read directly from the resource.
	Path *string `json:"path,omitempty"`
	// type is the value type of the field.
	Type SearchFieldType `json:"type"`
	// array indicates that the field holds a list of values of the given type.
	Array *bool `json:"array,omitempty"`
	// capabilities lists what the field can be used for at query time, such as
	// filtering, full-text search, sorting, or faceting.
	Capabilities []SearchFieldCapabilities `json:"capabilities"`
	// emitZeroIfAbsent indexes the type's zero value when path resolves to nothing,
	// so sort and range queries see every document. Without it, a document missing
	// the path omits the field entirely.
	EmitZeroIfAbsent *bool `json:"emitZeroIfAbsent,omitempty"`
	// description is a human readable description of the field.
	Description *string `json:"description,omitempty"`
}

// NewSearchField creates a new SearchField object.
func NewSearchField() *SearchField {
	return &SearchField{
		Array:            (func(input bool) *bool { return &input })(false),
		Capabilities:     []SearchFieldCapabilities{},
		EmitZeroIfAbsent: (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for SearchField.
func (SearchField) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.SearchField"
}

// +k8s:openapi-gen=true
type ManifestVersionKindStorage struct {
	// listKeys controls whether generic list-keys endpoints are served. Omission defaults to enabled.
	ListKeys *bool `json:"listKeys,omitempty"`
}

// NewManifestVersionKindStorage creates a new ManifestVersionKindStorage object.
func NewManifestVersionKindStorage() *ManifestVersionKindStorage {
	return &ManifestVersionKindStorage{}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindStorage.
func (ManifestVersionKindStorage) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindStorage"
}

// #ManifestVersionKindSearch declares which search endpoints are served for a kind.
// +k8s:openapi-gen=true
type ManifestVersionKindSearch struct {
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

// NewManifestVersionKindSearch creates a new ManifestVersionKindSearch object.
func NewManifestVersionKindSearch() *ManifestVersionKindSearch {
	return &ManifestVersionKindSearch{
		Endpoint: (func(input bool) *bool { return &input })(true),
		Trash:    (func(input bool) *bool { return &input })(true),
		Hybrid:   (func(input bool) *bool { return &input })(false),
		Global:   (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindSearch.
func (ManifestVersionKindSearch) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindSearch"
}

// Kinds with a custom embedding builder omit this section.
// +k8s:openapi-gen=true
type ManifestVersionKindEmbed struct {
	// fields supplies inputs, in declaration order, used only to generate the text to be embedded.
	// Declaring an embedding field does not enable filtering embeddings by that field.
	Fields []ManifestVersionKindEmbedField `json:"fields"`
}

// NewManifestVersionKindEmbed creates a new ManifestVersionKindEmbed object.
func NewManifestVersionKindEmbed() *ManifestVersionKindEmbed {
	return &ManifestVersionKindEmbed{
		Fields: []ManifestVersionKindEmbedField{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindEmbed.
func (ManifestVersionKindEmbed) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindEmbed"
}

// +k8s:openapi-gen=true
type ManifestVersionKindEmbedField struct {
	// name labels this input in the embedding document.
	Name string `json:"name"`
	// path supplies a string or string array from the resource, using the same
	// dot-separated paths and [*] projections as searchFields.
	Path string `json:"path"`
}

// NewManifestVersionKindEmbedField creates a new ManifestVersionKindEmbedField object.
func NewManifestVersionKindEmbedField() *ManifestVersionKindEmbedField {
	return &ManifestVersionKindEmbedField{}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindEmbedField.
func (ManifestVersionKindEmbedField) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindEmbedField"
}

// TODO: allow untyped keys for app-defined extensions, such as "kgatlas.ext.grafana.app", next to the typed ones.
// +k8s:openapi-gen=true
type ManifestVersionKindExtensions struct {
	// provisioning declares whether provisioning (Git Sync) manages this kind.
	Provisioning *ManifestVersionKindProvisioning `json:"provisioning,omitempty"`
	// ui declares how user interfaces display this kind.
	Ui *ManifestVersionKindUI `json:"ui,omitempty"`
}

// NewManifestVersionKindExtensions creates a new ManifestVersionKindExtensions object.
func NewManifestVersionKindExtensions() *ManifestVersionKindExtensions {
	return &ManifestVersionKindExtensions{}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindExtensions.
func (ManifestVersionKindExtensions) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindExtensions"
}

// +k8s:openapi-gen=true
type ManifestVersionKindProvisioning struct {
	// enabled declares whether provisioning manages resources of this kind.
	Enabled *bool `json:"enabled,omitempty"`
}

// NewManifestVersionKindProvisioning creates a new ManifestVersionKindProvisioning object.
func NewManifestVersionKindProvisioning() *ManifestVersionKindProvisioning {
	return &ManifestVersionKindProvisioning{
		Enabled: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindProvisioning.
func (ManifestVersionKindProvisioning) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindProvisioning"
}

// +k8s:openapi-gen=true
type ManifestVersionKindUI struct {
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

// NewManifestVersionKindUI creates a new ManifestVersionKindUI object.
func NewManifestVersionKindUI() *ManifestVersionKindUI {
	return &ManifestVersionKindUI{}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindUI.
func (ManifestVersionKindUI) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindUI"
}

// Deprecated: custom routes are moved to the openapi section
// +k8s:openapi-gen=true
type ManifestVersionRoutes struct {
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

// NewManifestVersionRoutes creates a new ManifestVersionRoutes object.
func NewManifestVersionRoutes() *ManifestVersionRoutes {
	return &ManifestVersionRoutes{}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionRoutes.
func (ManifestVersionRoutes) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionRoutes"
}

// +k8s:openapi-gen=true
type ManifestVersionOpenAPI struct {
	// The path values are relative to the version root (eg, they do NOT include /apis/{group}/{version})
	Paths      map[string]interface{}                    `json:"paths"`
	Components *V1alpha1ManifestVersionOpenAPIComponents `json:"components,omitempty"`
}

// NewManifestVersionOpenAPI creates a new ManifestVersionOpenAPI object.
func NewManifestVersionOpenAPI() *ManifestVersionOpenAPI {
	return &ManifestVersionOpenAPI{
		Paths: map[string]interface{}{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionOpenAPI.
func (ManifestVersionOpenAPI) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionOpenAPI"
}

// +k8s:openapi-gen=true
type KindPermission struct {
	Group    string   `json:"group"`
	Resource string   `json:"resource"`
	Actions  []string `json:"actions"`
}

// NewKindPermission creates a new KindPermission object.
func NewKindPermission() *KindPermission {
	return &KindPermission{
		Actions: []string{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for KindPermission.
func (KindPermission) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.KindPermission"
}

// +k8s:openapi-gen=true
type OperatorInfo struct {
	// URL is the URL of the operator's HTTPS endpoint, including port if non-standard (443).
	// It should be a URL which the API server can access.
	Url *string `json:"url,omitempty"`
	// Webhooks contains information about the various webhook paths.
	Webhooks *OperatorWebhookProperties `json:"webhooks,omitempty"`
}

// NewOperatorInfo creates a new OperatorInfo object.
func NewOperatorInfo() *OperatorInfo {
	return &OperatorInfo{}
}

// OpenAPIModelName returns the OpenAPI model name for OperatorInfo.
func (OperatorInfo) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.OperatorInfo"
}

// +k8s:openapi-gen=true
type OperatorWebhookProperties struct {
	ConversionPath *string `json:"conversionPath,omitempty"`
	ValidationPath *string `json:"validationPath,omitempty"`
	MutationPath   *string `json:"mutationPath,omitempty"`
}

// NewOperatorWebhookProperties creates a new OperatorWebhookProperties object.
func NewOperatorWebhookProperties() *OperatorWebhookProperties {
	return &OperatorWebhookProperties{
		ConversionPath: (func(input string) *string { return &input })("/convert"),
		ValidationPath: (func(input string) *string { return &input })("/validate"),
		MutationPath:   (func(input string) *string { return &input })("/mutate"),
	}
}

// OpenAPIModelName returns the OpenAPI model name for OperatorWebhookProperties.
func (OperatorWebhookProperties) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.OperatorWebhookProperties"
}

// +k8s:openapi-gen=true
type Role struct {
	// Title will be used as the role title in grafana
	Title string `json:"title"`
	// Description is used as the role description in grafana, displayed in the UI and API responses
	Description string     `json:"description"`
	Kinds       []RoleKind `json:"kinds,omitempty"`
	// Routes is a list of route names to match.
	// To match the same route in multiple versions, it should share the same name.
	Routes []string `json:"routes,omitempty"`
}

// NewRole creates a new Role object.
func NewRole() *Role {
	return &Role{}
}

// OpenAPIModelName returns the OpenAPI model name for Role.
func (Role) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.Role"
}

// +k8s:openapi-gen=true
type RoleKind interface{}

// +k8s:openapi-gen=true
type RoleKindWithPermissionSet struct {
	Kind          string                                 `json:"kind"`
	PermissionSet RoleKindWithPermissionSetPermissionSet `json:"permissionSet"`
}

// NewRoleKindWithPermissionSet creates a new RoleKindWithPermissionSet object.
func NewRoleKindWithPermissionSet() *RoleKindWithPermissionSet {
	return &RoleKindWithPermissionSet{
		PermissionSet: RoleKindWithPermissionSetPermissionSetViewer,
	}
}

// OpenAPIModelName returns the OpenAPI model name for RoleKindWithPermissionSet.
func (RoleKindWithPermissionSet) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.RoleKindWithPermissionSet"
}

// +k8s:openapi-gen=true
type RoleKindWithVerbs struct {
	Kind  string   `json:"kind"`
	Verbs []string `json:"verbs"`
}

// NewRoleKindWithVerbs creates a new RoleKindWithVerbs object.
func NewRoleKindWithVerbs() *RoleKindWithVerbs {
	return &RoleKindWithVerbs{
		Verbs: []string{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for RoleKindWithVerbs.
func (RoleKindWithVerbs) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.RoleKindWithVerbs"
}

// +k8s:openapi-gen=true
type Spec struct {
	// AppName is the unique ID of the app
	AppName string `json:"appName"`
	// AppDisplayName is the display name of the app, which can contain any printable characters
	AppDisplayName string `json:"appDisplayName"`
	Group          string `json:"group"`
	// Embed configures declarative embeddings by resource name (the lowercase plural) within this app's group.
	// Custom embedding builders omit their entry and define their content version in Go.
	Embed map[string]ResourceEmbed `json:"embed,omitempty"`
	// Versions is the list of versions for this manifest, in order.
	Versions []ManifestVersion `json:"versions"`
	// PreferredVersion is the preferred version for API use. If empty, it will use the latest from versions.
	PreferredVersion *string `json:"preferredVersion,omitempty"`
	// ExtraPermissions contains additional permissions needed for an app's backend component to operate.
	// Apps implicitly have all permissions for kinds they managed (defined in `kinds`).
	ExtraPermissions *V1alpha1SpecExtraPermissions `json:"extraPermissions,omitempty"`
	// DryRunKinds is ignored. grafana-app-sdk's manifest operator read it to validate kinds without
	// installing them as CustomResourceDefinitions; v3 does not install kinds, and keeps the field
	// so that manifests written for grafana-app-sdk still decode.
	DryRunKinds *bool `json:"dryRunKinds,omitempty"`
	// Operator has information about the operator being run for the app, if there is one.
	// When present, it can indicate to the API server the URL and paths for webhooks, if applicable.
	// This is only required if you run your app as an operator and any of your kinds support webhooks for validation,
	// mutation, or conversion.
	Operator *OperatorInfo `json:"operator,omitempty"`
	// Roles contains information for new user roles associated with this app.
	// It is a map of the role name (e.g. "dashboard:reader") to the set of permissions on resources managed by this app.
	Roles map[string]Role `json:"roles,omitempty"`
	// RoleBindings binds the roles specified in Roles to groups.
	// Basic groups are "anonymous", "viewer", "editor", and "admin".
	// Additional groups are specified under "additional"
	RoleBindings *V1alpha1SpecRoleBindings `json:"roleBindings,omitempty"`
}

// NewSpec creates a new Spec object.
func NewSpec() *Spec {
	return &Spec{
		Versions:    []ManifestVersion{},
		DryRunKinds: (func(input bool) *bool { return &input })(false),
	}
}

// OpenAPIModelName returns the OpenAPI model name for Spec.
func (Spec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.Spec"
}

// +k8s:openapi-gen=true
type V1alpha1ManifestVersionOpenAPIComponents struct {
	Schemas   map[string]interface{} `json:"schemas,omitempty"`
	Responses map[string]interface{} `json:"responses,omitempty"`
	Examples  map[string]interface{} `json:"examples,omitempty"`
}

// NewV1alpha1ManifestVersionOpenAPIComponents creates a new V1alpha1ManifestVersionOpenAPIComponents object.
func NewV1alpha1ManifestVersionOpenAPIComponents() *V1alpha1ManifestVersionOpenAPIComponents {
	return &V1alpha1ManifestVersionOpenAPIComponents{}
}

// OpenAPIModelName returns the OpenAPI model name for V1alpha1ManifestVersionOpenAPIComponents.
func (V1alpha1ManifestVersionOpenAPIComponents) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.V1alpha1ManifestVersionOpenAPIComponents"
}

// +k8s:openapi-gen=true
type V1alpha1SpecExtraPermissions struct {
	// accessKinds is a list of KindPermission objects for accessing additional kinds provided by other apps.
	// They are granted to the app's own identity, and delegated on tokens issued on behalf of a caller.
	AccessKinds []KindPermission `json:"accessKinds"`
	// delegatedAccessKinds is a list of KindPermission objects delegated on tokens issued on behalf of a caller only,
	// where they narrow what the caller may do. They are never granted to the app's own identity.
	DelegatedAccessKinds []KindPermission `json:"delegatedAccessKinds,omitempty"`
}

// NewV1alpha1SpecExtraPermissions creates a new V1alpha1SpecExtraPermissions object.
func NewV1alpha1SpecExtraPermissions() *V1alpha1SpecExtraPermissions {
	return &V1alpha1SpecExtraPermissions{
		AccessKinds: []KindPermission{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for V1alpha1SpecExtraPermissions.
func (V1alpha1SpecExtraPermissions) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.V1alpha1SpecExtraPermissions"
}

// +k8s:openapi-gen=true
type V1alpha1SpecRoleBindings struct {
	Viewer     []string            `json:"viewer,omitempty"`
	Editor     []string            `json:"editor,omitempty"`
	Admin      []string            `json:"admin,omitempty"`
	Additional map[string][]string `json:"additional,omitempty"`
}

// NewV1alpha1SpecRoleBindings creates a new V1alpha1SpecRoleBindings object.
func NewV1alpha1SpecRoleBindings() *V1alpha1SpecRoleBindings {
	return &V1alpha1SpecRoleBindings{}
}

// OpenAPIModelName returns the OpenAPI model name for V1alpha1SpecRoleBindings.
func (V1alpha1SpecRoleBindings) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.V1alpha1SpecRoleBindings"
}

// +k8s:openapi-gen=true
type ManifestVersionKindScope string

const (
	ManifestVersionKindScopeNamespaced ManifestVersionKindScope = "Namespaced"
	ManifestVersionKindScopeCluster    ManifestVersionKindScope = "Cluster"
)

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindScope.
func (ManifestVersionKindScope) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindScope"
}

// +k8s:openapi-gen=true
type ManifestVersionKindNamingStrategyOwnerOwners string

const (
	ManifestVersionKindNamingStrategyOwnerOwnersUser      ManifestVersionKindNamingStrategyOwnerOwners = "user"
	ManifestVersionKindNamingStrategyOwnerOwnersTeam      ManifestVersionKindNamingStrategyOwnerOwners = "team"
	ManifestVersionKindNamingStrategyOwnerOwnersNamespace ManifestVersionKindNamingStrategyOwnerOwners = "namespace"
)

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindNamingStrategyOwnerOwners.
func (ManifestVersionKindNamingStrategyOwnerOwners) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.ManifestVersionKindNamingStrategyOwnerOwners"
}

// +k8s:openapi-gen=true
type SearchFieldType string

const (
	SearchFieldTypeString  SearchFieldType = "string"
	SearchFieldTypeInt64   SearchFieldType = "int64"
	SearchFieldTypeDouble  SearchFieldType = "double"
	SearchFieldTypeBoolean SearchFieldType = "boolean"
	SearchFieldTypeDate    SearchFieldType = "date"
)

// OpenAPIModelName returns the OpenAPI model name for SearchFieldType.
func (SearchFieldType) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.SearchFieldType"
}

// +k8s:openapi-gen=true
type SearchFieldCapabilities string

const (
	SearchFieldCapabilitiesFilter   SearchFieldCapabilities = "filter"
	SearchFieldCapabilitiesText     SearchFieldCapabilities = "text"
	SearchFieldCapabilitiesPartial  SearchFieldCapabilities = "partial"
	SearchFieldCapabilitiesSort     SearchFieldCapabilities = "sort"
	SearchFieldCapabilitiesFacet    SearchFieldCapabilities = "facet"
	SearchFieldCapabilitiesRetrieve SearchFieldCapabilities = "retrieve"
	SearchFieldCapabilitiesUnranked SearchFieldCapabilities = "unranked"
)

// OpenAPIModelName returns the OpenAPI model name for SearchFieldCapabilities.
func (SearchFieldCapabilities) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.SearchFieldCapabilities"
}

// +k8s:openapi-gen=true
type RoleKindWithPermissionSetPermissionSet string

const (
	RoleKindWithPermissionSetPermissionSetViewer RoleKindWithPermissionSetPermissionSet = "viewer"
	RoleKindWithPermissionSetPermissionSetEditor RoleKindWithPermissionSetPermissionSet = "editor"
	RoleKindWithPermissionSetPermissionSetAdmin  RoleKindWithPermissionSetPermissionSet = "admin"
)

// OpenAPIModelName returns the OpenAPI model name for RoleKindWithPermissionSetPermissionSet.
func (RoleKindWithPermissionSetPermissionSet) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.api.groupdefinition.v1alpha1.RoleKindWithPermissionSetPermissionSet"
}
