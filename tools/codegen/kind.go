package codegen

import "cuelang.org/go/cue"

// KindCodegenProperties configures Go and TypeScript generation.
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

// AdditionalPrinterColumn is a column in the table view of a kind's objects.
type AdditionalPrinterColumn struct {
	Name        string  `json:"name"`
	Type        string  `json:"type"`
	Format      *string `json:"format,omitempty"`
	Description *string `json:"description,omitempty"`
	Priority    *int32  `json:"priority,omitempty"`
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
	Body       cue.Value          `json:"body,omitempty"`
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
	// GoSchema is the OpenAPI schema of a parameter that is a field of a Go type.
	GoSchema map[string]any `json:"-"`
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
	// Verb is the verb the authz check is performed with, if it differs from the one implied by the route's method.
	Verb *string `json:"verb,omitempty"`
}

// CustomRoute represents a single custom route definition for a specific HTTP method.
type CustomRoute struct {
	// OperationID identifies the route: it is the operationId of the generated OpenAPI operation,
	// and names the generated Go types and client method.
	OperationID string             `json:"operationId"`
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
	// AnyMethod is set on the GET route that a route declared with the method "*" becomes: it
	// answers every method, and is published, typed and given a client as a GET route.
	AnyMethod bool `json:"-"`
	// Go holds the route's types that the version's Go package declares.
	Go GoRoute `json:"-"`
}
