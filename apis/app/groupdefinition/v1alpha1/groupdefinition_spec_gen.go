// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// +k8s:openapi-gen=true
type VersionDefinition struct {
	// Name is the version name string, such as "v1" or "v1alpha1"
	Name string `json:"name"`
	// Rewrite declares an identical version. Runtime rewriting is not yet supported.
	Rewrite *string `json:"rewrite,omitempty"`
	// Served dictates whether this version is served by the API server.
	// A version cannot be removed from a manifest until it is no longer served.
	Served *bool `json:"served,omitempty"`
	// Define custom routes (cluster, namespaced, and sub-resources) and additional schemas
	Openapi *VersionOpenAPI `json:"openapi,omitempty"`
}

// NewVersionDefinition creates a new VersionDefinition object.
func NewVersionDefinition() *VersionDefinition {
	return &VersionDefinition{
		Served: (func(input bool) *bool { return &input })(true),
	}
}

// OpenAPIModelName returns the OpenAPI model name for VersionDefinition.
func (VersionDefinition) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.VersionDefinition"
}

// +k8s:openapi-gen=true
type VersionOpenAPI struct {
	// The path values are relative to the version root (eg, they do NOT include /apis/{group}/{version})
	Paths      map[string]interface{}            `json:"paths"`
	Components *V1alpha1VersionOpenAPIComponents `json:"components,omitempty"`
}

// NewVersionOpenAPI creates a new VersionOpenAPI object.
func NewVersionOpenAPI() *VersionOpenAPI {
	return &VersionOpenAPI{
		Paths: map[string]interface{}{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for VersionOpenAPI.
func (VersionOpenAPI) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.VersionOpenAPI"
}

// Shared properties, hooks and version-specific definitions of a kind.
// +k8s:openapi-gen=true
type KindDefinition struct {
	Plural   string `json:"plural"`
	Resource string `json:"resource"`
	// Omission makes this kind namespaced.
	ClusterScoped *ClusterScopedKind `json:"clusterScoped,omitempty"`
	// folderScoped controls whether resources of this kind are scoped to folders.
	// Only meaningful when namespaced is true; for cluster-scoped kinds the field is ignored.
	// Defaults to true (folder-scoped).
	FolderScoped *bool `json:"folderScoped,omitempty"`
	// Schemas and field mappings keyed by concrete API version.
	Versions     map[string]VersionedKindDefinition `json:"versions"`
	Capabilities *KindCapabilities                  `json:"capabilities,omitempty"`
	Hooks        *KindHooks                         `json:"hooks,omitempty"`
	// fixedNames are names of objects of this kind that are never stored: the app
	// answers requests for them itself. A route at exactly <plural>/<name> is
	// allowed for each.
	FixedNames []string `json:"fixedNames,omitempty"`
	// namingStrategy declares what the name of an object of this kind means, and that
	// access to the object follows from it.
	NamingStrategy *ManifestVersionKindNamingStrategy `json:"namingStrategy,omitempty"`
}

// NewKindDefinition creates a new KindDefinition object.
func NewKindDefinition() *KindDefinition {
	return &KindDefinition{
		FolderScoped: (func(input bool) *bool { return &input })(true),
		Versions:     map[string]VersionedKindDefinition{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for KindDefinition.
func (KindDefinition) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.KindDefinition"
}

// +k8s:openapi-gen=true
type ClusterScopedKind struct {
	// Allow end users to get and list this cluster-scoped kind.
	UserReadable bool `json:"userReadable"`
}

// NewClusterScopedKind creates a new ClusterScopedKind object.
func NewClusterScopedKind() *ClusterScopedKind {
	return &ClusterScopedKind{
		UserReadable: false,
	}
}

// OpenAPIModelName returns the OpenAPI model name for ClusterScopedKind.
func (ClusterScopedKind) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ClusterScopedKind"
}

// +k8s:openapi-gen=true
type VersionedKindDefinition struct {
	SelectableFields []string      `json:"selectableFields,omitempty"`
	SearchFields     []SearchField `json:"searchFields,omitempty"`
	// Embed defines the embedding document independently of search fields.
	Embed *ManifestVersionKindEmbed `json:"embed,omitempty"`
	// Schemas is the components.schemas section of an OpenAPI document describing this Kind.
	// It must contain an entry matching the kind name.
	// Other fields may be present to be referenced by $ref tags in a schema,
	// and references should lead with '#/components/schemas/' just as they would in a standard OpenAPI document.
	// If route responses in the `routes` section reference a definition in '#/components/schemas',
	// that schema definition must exist in this section.
	Schemas ManifestVersionKindSchema `json:"schemas"`
	// Health controls the health endpoint and its details schema.
	Health *ManifestVersionKindHealth `json:"health,omitempty"`
	// Query enables the datasource query subresource.
	Query                    *ManifestVersionKindQuery  `json:"query,omitempty"`
	Secure                   []SecureValue              `json:"secure,omitempty"`
	AdditionalPrinterColumns []AdditionalPrinterColumns `json:"additionalPrinterColumns,omitempty"`
	// Routes is a map of subresource route path to spec3.PathProps description of the route.
	// Currently the spec3.PathProps is not explicitly typed, but typing will be enfoced in the future.
	// Invalid payloads will not be parsed correctly and may cause undefined behavior.
	Routes map[string]interface{} `json:"routes,omitempty"`
}

// NewVersionedKindDefinition creates a new VersionedKindDefinition object.
func NewVersionedKindDefinition() *VersionedKindDefinition {
	return &VersionedKindDefinition{}
}

// OpenAPIModelName returns the OpenAPI model name for VersionedKindDefinition.
func (VersionedKindDefinition) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.VersionedKindDefinition"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.SearchField"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindEmbed"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindEmbedField"
}

// +k8s:openapi-gen=true
type ManifestVersionKindSchema map[string]interface{}

// OpenAPIModelName returns the OpenAPI model name for ManifestVersionKindSchema.
func (ManifestVersionKindSchema) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindSchema"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindHealth"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindQuery"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.SecureValue"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.AdditionalPrinterColumns"
}

// KindCapabilities applies to every version of this kind.
// +k8s:openapi-gen=true
type KindCapabilities struct {
	Embed        *ResourceEmbed                   `json:"embed,omitempty"`
	Storage      *ManifestVersionKindStorage      `json:"storage,omitempty"`
	Search       *ManifestVersionKindSearch       `json:"search,omitempty"`
	Provisioning *ManifestVersionKindProvisioning `json:"provisioning,omitempty"`
	Ui           *ManifestVersionKindUI           `json:"ui,omitempty"`
}

// NewKindCapabilities creates a new KindCapabilities object.
func NewKindCapabilities() *KindCapabilities {
	return &KindCapabilities{}
}

// OpenAPIModelName returns the OpenAPI model name for KindCapabilities.
func (KindCapabilities) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.KindCapabilities"
}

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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ResourceEmbed"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindStorage"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindSearch"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindProvisioning"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindUI"
}

// +k8s:openapi-gen=true
type KindHooks struct {
	Mutation    *AdmissionHook     `json:"mutation,omitempty"`
	Validation  []AdmissionHook    `json:"validation,omitempty"`
	Conversions []ObjectConversion `json:"conversions,omitempty"`
}

// NewKindHooks creates a new KindHooks object.
func NewKindHooks() *KindHooks {
	return &KindHooks{}
}

// OpenAPIModelName returns the OpenAPI model name for KindHooks.
func (KindHooks) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.KindHooks"
}

// +k8s:openapi-gen=true
type AdmissionHook struct {
	Operations []AdmissionOperation   `json:"operations"`
	Default    *HookHandler           `json:"default,omitempty"`
	Versions   map[string]HookHandler `json:"versions,omitempty"`
}

// NewAdmissionHook creates a new AdmissionHook object.
func NewAdmissionHook() *AdmissionHook {
	return &AdmissionHook{
		Operations: []AdmissionOperation{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for AdmissionHook.
func (AdmissionHook) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.AdmissionHook"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.AdmissionOperation"
}

// +k8s:openapi-gen=true
type HookHandler struct {
	Engine      string  `json:"engine"`
	Description *string `json:"description,omitempty"`
	Script      *string `json:"script,omitempty"`
	Field       *string `json:"field,omitempty"`
	Message     *string `json:"message,omitempty"`
}

// NewHookHandler creates a new HookHandler object.
func NewHookHandler() *HookHandler {
	return &HookHandler{}
}

// OpenAPIModelName returns the OpenAPI model name for HookHandler.
func (HookHandler) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.HookHandler"
}

// A plugin rule without source and target is the default for this kind.
// +k8s:openapi-gen=true
type ObjectConversion struct {
	Source      *string `json:"source,omitempty"`
	Target      *string `json:"target,omitempty"`
	Description *string `json:"description,omitempty"`
	Engine      string  `json:"engine"`
	Script      *string `json:"script,omitempty"`
}

// NewObjectConversion creates a new ObjectConversion object.
func NewObjectConversion() *ObjectConversion {
	return &ObjectConversion{}
}

// OpenAPIModelName returns the OpenAPI model name for ObjectConversion.
func (ObjectConversion) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ObjectConversion"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindNamingStrategy"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindNamingStrategyOwner"
}

// +k8s:openapi-gen=true
type Spec struct {
	Group string `json:"group"`
	// Versions is the list of versions for this manifest, in order.
	Versions []VersionDefinition `json:"versions"`
	// Kind definitions keyed by kind name.
	Kinds map[string]KindDefinition `json:"kinds,omitempty"`
	// PreferredVersion is the preferred version for API use. If empty, it will use the latest from versions.
	PreferredVersion *string `json:"preferredVersion,omitempty"`
}

// NewSpec creates a new Spec object.
func NewSpec() *Spec {
	return &Spec{
		Versions: []VersionDefinition{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for Spec.
func (Spec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.Spec"
}

// +k8s:openapi-gen=true
type V1alpha1VersionOpenAPIComponents struct {
	Schemas   map[string]interface{} `json:"schemas,omitempty"`
	Responses map[string]interface{} `json:"responses,omitempty"`
	Examples  map[string]interface{} `json:"examples,omitempty"`
}

// NewV1alpha1VersionOpenAPIComponents creates a new V1alpha1VersionOpenAPIComponents object.
func NewV1alpha1VersionOpenAPIComponents() *V1alpha1VersionOpenAPIComponents {
	return &V1alpha1VersionOpenAPIComponents{}
}

// OpenAPIModelName returns the OpenAPI model name for V1alpha1VersionOpenAPIComponents.
func (V1alpha1VersionOpenAPIComponents) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.V1alpha1VersionOpenAPIComponents"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.SearchFieldType"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.SearchFieldCapabilities"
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
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.groupdefinition.v1alpha1.ManifestVersionKindNamingStrategyOwnerOwners"
}
