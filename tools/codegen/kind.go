package codegen

import (
	"cmp"

	"cuelang.org/go/cue"
)

// Kind is a common interface declaration for code generation.
// Any type parser should be able to parse a kind into this definition to supply
// to various common Jennies in the codegen package.
//
// Deprecated: use GroupDefinition instead
type Kind interface {
	Name() string
	Properties() KindProperties
	Versions() []KindVersion
	Version(version string) *KindVersion
}

// KindProperties is the collection of properties for a Kind which are used for code generation
type KindProperties struct {
	// Kind is the unique-within-the-group name of the kind
	Kind string `json:"kind"`
	// Group is the group the Kind is a part of
	Group string `json:"group"`
	// ManifestGroup is the group shortname used by the GroupDefinition this Kind belongs to
	ManifestGroup string `json:"manifestGroup"`
	// MachineName is the machine version of the Kind, which follows the regex: /^[a-z]+[a-z0-9]*$/
	MachineName string `json:"machineName"`
	// PluralMachineName is the plural of the MachineName
	PluralMachineName string `json:"pluralMachineName"`
	// PluralName is the plural of the Kind
	PluralName string `json:"pluralName"`
	// Resource is the lowercase API resource name the Kind is served under
	Resource string `json:"resource"`
	// Current is the version string of the version considered to be "current".
	// This does not have to be the latest, but determines preference when generating code.
	Current                string                      `json:"current"`
	Scope                  string                      `json:"scope"`
	UserReadable           bool                        `json:"userReadable"`
	FolderScoped           bool                        `json:"folderScoped"`
	Validation             KindAdmissionCapability     `json:"validation"`
	Mutation               KindAdmissionCapability     `json:"mutation"`
	Conversion             bool                        `json:"conversion"`
	ConversionWebhookProps ConversionWebhookProperties `json:"conversionWebhookProps"`
	// Codegen contains code-generation directives for the codegen pipeline
	Codegen KindCodegenProperties `json:"codegen"`
}

type ConversionWebhookProperties struct {
	URL string `json:"url"`
}

type KindAdmissionCapabilityOperation string

const (
	AdmissionCapabilityOperationCreate  KindAdmissionCapabilityOperation = "CREATE"
	AdmissionCapabilityOperationUpdate  KindAdmissionCapabilityOperation = "UPDATE"
	AdmissionCapabilityOperationDelete  KindAdmissionCapabilityOperation = "DELETE"
	AdmissionCapabilityOperationConnect KindAdmissionCapabilityOperation = "CONNECT"
	AdmissionCapabilityOperationAny     KindAdmissionCapabilityOperation = "*"
)

type KindAdmissionCapability struct {
	Operations []KindAdmissionCapabilityOperation `json:"operations"`
}

// KindCodegenProperties contains code generation directives for a Kind or KindVersion
type KindCodegenProperties struct {
	TS KindCodegenTSProperties `json:"ts"`
	Go KindCodegenGoProperties `json:"go"`
}

type KindCodegenTSProperties struct {
	Enabled bool                `json:"enabled"`
	Config  KindCodegenTSConfig `json:"config"`
}

type KindCodegenGoProperties struct {
	Enabled bool           `json:"enabled"`
	Config  map[string]any `json:"config"`
}

// KindCodegenTSConfig is the TypeScript configuration options for codegen,
// modeled after the cog TS codegen options.
type KindCodegenTSConfig struct {
	ImportsMap        map[string]string `json:"importsMap"`
	EnumsAsUnionTypes bool              `json:"enumsAsUnionTypes"`
}

type AdditionalPrinterColumn struct {
	Name        string  `json:"name"`
	Type        string  `json:"type"`
	Format      *string `json:"format,omitempty"`
	Description *string `json:"description,omitempty"`
	Priority    *int32  `json:"priority"`
	JSONPath    string  `json:"jsonPath"`
}

type SearchField struct {
	Name             string   `json:"name"`
	Path             string   `json:"path,omitempty"`
	Type             string   `json:"type"`
	Array            bool     `json:"array,omitempty"`
	Capabilities     []string `json:"capabilities"`
	EmitZeroIfAbsent bool     `json:"emitZeroIfAbsent,omitempty"`
	Description      string   `json:"description,omitempty"`
}

// KindSearch controls which search endpoints are served for a kind.
type KindSearch struct {
	// Endpoint controls whether the kind serves the /search endpoint.
	Endpoint bool `json:"endpoint"`
	// Trash controls whether the kind serves the /trash endpoint.
	Trash bool `json:"trash"`
	// Hybrid controls whether the kind serves the /search/hybrid endpoint.
	// Unlike the other two it is off unless the kind opts in.
	Hybrid bool `json:"hybrid"`
	// Global controls whether the kind is included in the namespace-wide search index.
	// Off unless the kind opts in.
	Global bool `json:"global"`
}

// KindExtensions declares how other Grafana features treat a kind.
// TODO: keep untyped keys for app-defined extensions, such as "kgatlas.ext.grafana.app".
type KindExtensions struct {
	Provisioning *KindProvisioning `json:"provisioning,omitempty"`
	UI           *KindUI           `json:"ui,omitempty"`
}

// KindProvisioning declares whether provisioning (Git Sync) manages a kind.
type KindProvisioning struct {
	Enabled bool `json:"enabled"`
}

// KindUI declares how user interfaces display a kind.
type KindUI struct {
	Icon        string `json:"icon,omitempty"`
	Route       string `json:"route,omitempty"`
	CreateRoute string `json:"createRoute,omitempty"`
	Label       string `json:"label,omitempty"`
	LabelPlural string `json:"labelPlural,omitempty"`
}

// KindEmbed defines the embedding document independently of search fields.
// Kinds with a custom embedding builder omit this configuration.
type KindEmbed struct {
	// Fields supplies inputs, in declaration order, used only to generate the text to be embedded.
	// Declaring an embedding field does not enable filtering embeddings by that field.
	Fields []EmbedField `json:"fields"`
}

// EmbedField supplies text for the embedding document without exposing a search field.
type EmbedField struct {
	Name string `json:"name"`
	// Path supplies a string or string array from the resource and must not be empty.
	Path string `json:"path"`
}

// CustomRouteRequest represents the request part of a custom route definition.
type CustomRouteRequest struct {
	// Parameters are the parameters of the route, as OpenAPI describes them: each says where it is.
	Parameters []CustomRouteParam `json:"parameters,omitempty"`
	// Query is the schema of the route's query parameters, whose fields are the parameters.
	//
	// Deprecated: declare the parameters with In "query" instead, and read them with QuerySchema.
	Query cue.Value `json:"query,omitempty"`
	Body  cue.Value `json:"body,omitempty"`
}

// CustomRouteParam is one parameter of a custom route, described as OpenAPI's parameter object
// describes it.
type CustomRouteParam struct {
	// Name is the name of the parameter. A path parameter's is a parameter in the route's path.
	Name string `json:"name"`
	// In is where the parameter is: "path", "query", "header" or "cookie".
	In          string `json:"in"`
	Description string `json:"description,omitempty"`
	// Required is whether the request has to carry the parameter. A path parameter always does, and
	// the others default to not.
	Required   *bool `json:"required,omitempty"`
	Deprecated bool  `json:"deprecated,omitempty"`
	// Example is an example value, which has to satisfy Schema.
	Example any `json:"example,omitempty"`
	// Schema is the type of the parameter, which is a string when it is not declared.
	Schema cue.Value `json:"schema,omitempty"`
}

const (
	CustomRouteParamInPath   = "path"
	CustomRouteParamInQuery  = "query"
	CustomRouteParamInHeader = "header"
	CustomRouteParamInCookie = "cookie"
)

type CustomRouteResponseMetadata struct {
	TypeMeta   bool `json:"typeMeta"`
	ListMeta   bool `json:"listMeta"`
	ObjectMeta bool `json:"objectMeta"`
}

// CustomRouteAuthz represents the declared authorization attributes of a custom route.
// Each set field is emitted as an openAPI extension on the generated route.
type CustomRouteAuthz struct {
	// Resource is the resource the authz check is performed against.
	Resource string `json:"resource"`
	// Subresource is the subresource the authz check is performed against, if applicable.
	Subresource *string `json:"subresource,omitempty"`
	// Verb is the verb the authz check is performed with, if it differs from the one implied by the route's method.
	Verb *string `json:"verb,omitempty"`
}

// CustomRoute represents a single custom route definition for a specific HTTP method.
type CustomRoute struct {
	// Name is the deprecated spelling of OperationID. Once the manifest is parsed it holds the
	// route's identifier, whichever of the two the route declared.
	Name string `json:"name"`
	// OperationID identifies the route: it is the operationId of the generated OpenAPI operation,
	// and names the generated Go types and client method.
	OperationID string             `json:"operationId,omitempty"`
	Summary     string             `json:"summary,omitempty"`
	Description string             `json:"description,omitempty"`
	Request     CustomRouteRequest `json:"request"`
	Response    cue.Value          `json:"response"`
	// ResponseKind is the name of a kind in the same version whose resource the route returns. The
	// route then declares no Response: it references the kind's schema, and generates no response type.
	ResponseKind     string                      `json:"responseKind,omitempty"`
	ResponseMetadata CustomRouteResponseMetadata `json:"responseMetadata"`
	Extensions       map[string]any              `json:"extensions,omitempty"`
	// Authz is the optional declared authorization information for the route. If nil,
	// no authz openAPI extensions are added to the generated route.
	Authz *CustomRouteAuthz `json:"authz,omitempty"`
	// AllowMissingParent serves the route of an object even when no object is stored under its name.
	AllowMissingParent bool `json:"allowMissingParent,omitempty"`
	// LongRunning declares that the route's requests may last as long as a watch, so the host's
	// request timeout does not end them.
	LongRunning bool `json:"longRunning,omitempty"`
}

// ID is the identifier of the route: its operationId, or else its deprecated name.
func (r CustomRoute) ID() string {
	return cmp.Or(r.OperationID, r.Name)
}

type KindVersion struct {
	Version string `json:"version"`
	// Schema is the CUE schema for the version
	// This should eventually be changed to JSONSchema/OpenAPI(/AST?)
	Schema                   cue.Value                         `json:"schema"` // TODO: this should eventually be OpenAPI/JSONSchema (ast or bytes?)
	Codegen                  KindCodegenProperties             `json:"codegen"`
	Served                   bool                              `json:"served"`
	SelectableFields         []string                          `json:"selectableFields"`
	Validation               KindAdmissionCapability           `json:"validation"`
	Mutation                 KindAdmissionCapability           `json:"mutation"`
	AdditionalPrinterColumns []AdditionalPrinterColumn         `json:"additionalPrinterColumns"`
	SearchFields             []SearchField                     `json:"searchFields,omitempty"`
	Routes                   map[string]map[string]CustomRoute `json:"routes,omitempty"`
}

// AnyKind is a simple implementation of Kind
type AnyKind struct {
	Props       KindProperties
	AllVersions []KindVersion
}

func (a *AnyKind) Name() string {
	return a.Props.Kind
}

func (a *AnyKind) Properties() KindProperties {
	return a.Props
}

func (a *AnyKind) Versions() []KindVersion {
	return a.AllVersions
}

func (a *AnyKind) Version(v string) *KindVersion {
	for i := 0; i < len(a.AllVersions); i++ {
		if v == a.AllVersions[i].Version {
			return &a.AllVersions[i]
		}
	}
	return nil
}
