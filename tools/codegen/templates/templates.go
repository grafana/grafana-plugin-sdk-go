package templates

import (
	"embed"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

//go:embed *.tmpl
var templates embed.FS

//go:embed custom/*.tmpl
var cogTemplates embed.FS

func GetCogTemplates() embed.FS {
	return cogTemplates
}

var (
	funcMap = template.FuncMap{
		"list": func(items ...any) []any {
			return items
		},
		// goString renders s as a valid, fully-escaped Go double-quoted string
		// literal (including the surrounding quotes). strconv.Quote escapes quotes,
		// newlines, backslashes and control characters, so descriptions sourced
		// from multi-line CUE doc comments produce parseable Go.
		"goString": strconv.Quote,
		// goBoolPtr renders a *bool as a Go expression that evaluates to a *bool.
		// A nil pointer renders as "nil".
		"goBoolPtr": func(b *bool) string {
			if b == nil {
				return "nil"
			}
			return "new(" + strconv.FormatBool(*b) + ")"
		},
	}

	templateResourceObject, _      = template.ParseFS(templates, "resourceobject.tmpl")
	templateGoObject               = template.Must(template.ParseFS(templates, "goobject.tmpl"))
	templateKind                   = template.Must(template.ParseFS(templates, "kind.tmpl"))
	templateWrappedType, _         = template.ParseFS(templates, "wrappedtype.tmpl")
	templateTSType, _              = template.ParseFS(templates, "tstype.tmpl")
	templateConstants, _           = template.ParseFS(templates, "constants.tmpl")
	templateGoResourceClient       = clientTemplate("resourceclient.tmpl")
	templateGoVersionedRouteClient = clientTemplate("client.tmpl")
	templateRuntimeObject, _       = template.ParseFS(templates, "runtimeobject.tmpl")

	templateManifestGoFile = template.Must(template.New("manifest_go.tmpl").Funcs(funcMap).ParseFS(templates, "manifest_go.tmpl"))
)

// ResourceObjectTemplateMetadata is the metadata required by the Resource Object template
type ResourceObjectTemplateMetadata struct {
	HasSecureValues  bool
	Package          string
	TypeName         string
	SpecTypeName     string
	ObjectTypeName   string
	ObjectShortName  string
	OpenAPIModelName string
	Subresources     []SubresourceMetadata
}

// SubresourceMetadata is subresource information used in templates
type SubresourceMetadata struct {
	Name     string
	TypeName string
	JSONName string
	Comment  string
}

// GoObjectMetadata describes a kind whose types are written in Go.
type GoObjectMetadata struct {
	Package string
	Kind    string
	// Declared holds the types, functions and methods the author's package declares.
	Declared  map[string]bool
	SpecField string
	SpecType  string
	Imports   map[string]string
	// Copied are the suffixes of the types that need deep copy methods.
	Copied    []string
	HasStatus bool
	SecureMap bool
	Models    []GoObjectModel
	// TypesPackage is set when the types are in another package, which Aliases refer to.
	TypesPackage string
	Aliases      []string
}

// GoObjectModel is a type that needs an OpenAPI model name.
type GoObjectModel struct{ Type, Name string }

// Missing reports whether the template writes <Kind><suffix>. Methods cannot be added to types of
// another package.
func (m GoObjectMetadata) Missing(suffix string) bool {
	return m.TypesPackage == "" && !m.Declared[m.Kind+suffix]
}

// MissingNew reports whether the template writes New<Kind>.
func (m GoObjectMetadata) MissingNew() bool {
	return m.TypesPackage != "" || !m.Declared["New"+m.Kind]
}

// WriteGoObject executes the Go object template.
func WriteGoObject(metadata GoObjectMetadata, out io.Writer) error {
	return templateGoObject.Execute(out, metadata)
}

// WriteResourceObject executes the Resource Object template, and writes out the generated go code to out
func WriteResourceObject(metadata ResourceObjectTemplateMetadata, out io.Writer) error {
	return templateResourceObject.Execute(out, metadata)
}

type ResourceTSTemplateMetadata struct {
	HasSecureValues bool
	TypeName        string
	FilePrefix      string
	Subresources    []SubresourceMetadata
}

func WriteResourceTSType(metadata ResourceTSTemplateMetadata, out io.Writer) error {
	return templateTSType.Execute(out, metadata)
}

// KindMetadata is the metadata required by the resource.Kind template
type KindMetadata struct {
	Package string
	Group   string
	Version string
	Kind    string
	// Resource is the lowercase API resource name.
	Resource         string
	ClusterScoped    bool
	SelectableFields []KindSelectableField
	FuncPrefix       string
}

// UnionFieldAccess describes how to read a selectable field that lives inside a
// CUE disjunction. cog generates each disjunction as a Go struct with one
// optional pointer field per variant, so access is "check each variant pointer".
// If a variant is the `null` literal, cog will not include the variant as a field;
// When the disjunction is `<any> | null`, cog will collapse this into the `*<any>`
// type, rather than a type with each disjunction as a field. When this is the case,
// CollapsedNullToSingle should be set to `true`.
type UnionFieldAccess struct {
	UnionFieldPath string
	UnionOptional  bool
	Variants       []UnionVariantAccess
	// CollapsedNullToSingle is true if the disjunction was a single variant + null,
	// which is collapsed to a single returned variant as `null` is not a branch type
	CollapsedNullToSingle bool
}

type UnionVariantAccess struct {
	// VariantField is the Go field name on the union struct (e.g. "Foo" for
	// named #Foo, or "TypeA" for an anonymous variant whose discriminator is
	// type: "A" — matches cog's anonymous-variant naming).
	VariantField string
	// FieldInVariant is the Go field name within the variant struct, or empty
	// when ConstantValue is set.
	FieldInVariant         string
	FieldInVariantOptional bool
	// ConstantValue, when non-empty, is the literal string to return when this
	// variant pointer is non-nil (used for selecting a discriminator field).
	ConstantValue string
}

type KindSelectableField struct {
	Field                string
	Optional             bool
	Type                 string
	OptionalFieldsInPath []string
	// Union, when set, replaces the flat path-based emission with per-variant
	// pointer checks.
	Union *UnionFieldAccess

	// GoValue is the expression that reads the field from a type written in Go, and GoNilChecks are
	// the pointers on the way to it. The other properties derive the names from the schema.
	GoValue     string
	GoNilChecks []string
}

func (KindMetadata) ToObjectPath(s string) string {
	if len(s) > 0 && s[0] == '.' {
		s = s[1:]
	}
	split := strings.Split(s, ".")
	parts := make([]string, 0, len(split))
	for i, part := range split {
		if i == 0 && part == "metadata" {
			part = "ObjectMeta"
		}
		if len(part) > 0 {
			part = strings.ToUpper(part[:1]) + part[1:]
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ".")
}

// WriteKind executes the resource.Kind template, and writes out the generated go code to out
func WriteKind(metadata KindMetadata, out io.Writer) error {
	return templateKind.Execute(out, metadata)
}

// WrappedTypeMetadata is the metadata required by the wrappedtype go code template
type WrappedTypeMetadata struct {
	Package     string
	TypeName    string
	CUEFile     string
	CUESelector string
}

// WriteWrappedType executes the wrappedtype go template, and writes out the generated go code to out
func WriteWrappedType(metadata WrappedTypeMetadata, out io.Writer) error {
	return templateWrappedType.Execute(out, metadata)
}

type ManifestGoFileMetadata struct {
	// CoreApp writes a function that returns the group.
	CoreApp      bool
	NameSuffix   string
	Package      string
	ManifestData sdkmanifest.GroupDefinition
}

func (ManifestGoFileMetadata) ToAdmissionOperationName(input sdkmanifest.AdmissionOperation) string {
	switch strings.ToUpper(string(input)) {
	case string(sdkmanifest.AdmissionOperationCreate):
		return "AdmissionOperationCreate"
	case string(sdkmanifest.AdmissionOperationUpdate):
		return "AdmissionOperationUpdate"
	case string(sdkmanifest.AdmissionOperationDelete):
		return "AdmissionOperationDelete"
	case string(sdkmanifest.AdmissionOperationConnect):
		return "AdmissionOperationConnect"
	case string(sdkmanifest.AdmissionOperationAny):
		return "AdmissionOperationAny"
	default:
		return fmt.Sprintf("AdmissionOperation(\"%s\")", input)
	}
}

func (ManifestGoFileMetadata) ToJSONString(input any) string {
	j, _ := json.Marshal(input, jsonv1.DefaultOptionsV1())
	return string(j)
}

func (ManifestGoFileMetadata) ToJSONBacktickString(input any) string {
	j, _ := json.Marshal(input, jsonv1.DefaultOptionsV1())
	return "`" + strings.ReplaceAll(string(j), "`", "` + \"`\" + `") + "`"
}

func (ManifestGoFileMetadata) ToPackageName(input string) string {
	return ToPackageName(input)
}

// HasVersionSchemas reports whether any kind has a resource or health details schema.
// Used by the manifest Go template to avoid emitting an empty var () block.
func (m ManifestGoFileMetadata) HasVersionSchemas() bool {
	for _, def := range m.ManifestData.Kinds {
		for _, k := range def.Versions {
			if k.Schema != nil || (k.Health != nil && len(k.Health.Details) > 0) || k.Query != nil {
				return true
			}
		}
	}
	return false
}

func WriteManifestGoFile(metadata ManifestGoFileMetadata, out io.Writer) error {
	return templateManifestGoFile.Execute(out, metadata)
}

type ConstantsMetadata struct {
	// Declared holds the names the package declares already.
	Declared map[string]bool

	Package string
	Group   string
	Version string
}

func WriteConstantsFile(metadata ConstantsMetadata, out io.Writer) error {
	return templateConstants.Execute(out, metadata)
}

type clientRoute struct {
	GoClientCustomRoute
	Receiver      string
	Parameter     string
	RequestMethod string
	Argument      string
}

func clientTemplate(name string) *template.Template {
	t := template.New(name).Funcs(template.FuncMap{
		"kindRoute": func(r GoClientCustomRoute, kind string) clientRoute {
			return clientRoute{r, kind + "Client", "identifier resource.Identifier", "TypedClient.SubresourceRequest", "identifier"}
		},
		"namespacedRoute": func(r GoClientCustomRoute) clientRoute {
			return clientRoute{r, "CustomRouteClient", "namespace string", "NamespacedRequest", "namespace"}
		},
		"clusterRoute": func(r GoClientCustomRoute) clientRoute {
			return clientRoute{r, "CustomRouteClient", "", "ClusteredRequest", ""}
		},
	})
	return template.Must(t.ParseFS(templates, name, "clientroute.tmpl"))
}

type GoResourceClientMetadata struct {
	PackageName  string
	KindName     string
	KindPrefix   string
	Subresources []GoResourceClientSubresource
	Imports      map[string]string
	// GoTypes is whether the package also holds types written in Go.
	GoTypes      bool
	CustomRoutes []GoClientCustomRoute
}

type GoClientCustomRoute struct {
	TypeName string
	// ResponseType is the Go type the route's client method returns, which is the generated
	// <TypeName>Response unless the route returns the resource of a kind.
	ResponseType string
	Path         string
	Method       string
	HasParams    bool
	HasBody      bool
	// GoParams reports that the author declares the type of the parameters.
	GoParams bool
	// PathParams are the parameters in Path, in the order they appear.
	PathParams []GoCustomRouteParamValues
}

// GoCustomRouteParamValues is a route parameter: its name in the route, and the Go field that holds it.
type GoCustomRouteParamValues struct {
	Key       string
	FieldName string
}

type GoResourceClientSubresource struct {
	FieldName   string
	Subresource string
	// TypeName is the Go type of the field.
	TypeName string
}

func WriteGoResourceClient(metadata GoResourceClientMetadata, out io.Writer) error {
	reserved := []string{"TypedClient", "Get", "List", "ListAll", "Create", "Update", "Patch", "Delete", "SubresourceRequest"}
	slices.SortFunc(metadata.Subresources, func(a, b GoResourceClientSubresource) int {
		return strings.Compare(a.Subresource, b.Subresource)
	})
	for _, sub := range metadata.Subresources {
		reserved = append(reserved, "Update"+sub.FieldName)
	}
	if err := prepareRoutes(reserved, metadata.CustomRoutes); err != nil {
		return fmt.Errorf("%sClient: %w", metadata.KindName, err)
	}
	return templateGoResourceClient.Execute(out, metadata)
}

type GoCustomRouteClientMetadata struct {
	// GoTypes is whether the package also holds types written in Go.
	GoTypes          bool
	PackageName      string
	NamespacedRoutes []GoClientCustomRoute
	ClusterRoutes    []GoClientCustomRoute
	Group            string
	Version          string
}

func WriteGoCustomRouteClient(metadata GoCustomRouteClientMetadata, out io.Writer) error {
	if err := prepareRoutes([]string{"CustomRouteClient", "NamespacedRequest", "ClusteredRequest"}, metadata.NamespacedRoutes, metadata.ClusterRoutes); err != nil {
		return fmt.Errorf("CustomRouteClient: %w", err)
	}
	return templateGoVersionedRouteClient.Execute(out, metadata)
}

// A generated method would silently hide a promoted method with the same name.
func prepareRoutes(reserved []string, groups ...[]GoClientCustomRoute) error {
	used := make(map[string]bool)
	for _, name := range reserved {
		used[name] = true
	}
	for _, routes := range groups {
		slices.SortFunc(routes, func(a, b GoClientCustomRoute) int {
			if a.Path != b.Path {
				return strings.Compare(a.Path, b.Path)
			}
			return strings.Compare(a.Method, b.Method)
		})
		for _, route := range routes {
			if used[route.TypeName] {
				return fmt.Errorf("route %s %s conflicts with client member %s", route.Method, route.Path, route.TypeName)
			}
			used[route.TypeName] = true
		}
	}
	return nil
}

type RuntimeObjectWrapperMetadata struct {
	PackageName            string
	WrapperTypeName        string
	TypeName               string
	OpenAPIModelName       string
	HasObjectMeta          bool
	HasListMeta            bool
	AddDeepCopyForTypeName bool
}

func WriteRuntimeObjectWrapper(metadata RuntimeObjectWrapperMetadata, out io.Writer) error {
	return templateRuntimeObject.Execute(out, metadata)
}

// goKeywords is the set of Go reserved keywords that cannot be used as package names
var goKeywords = map[string]struct{}{
	"break":       {},
	"case":        {},
	"chan":        {},
	"const":       {},
	"continue":    {},
	"default":     {},
	"defer":       {},
	"else":        {},
	"fallthrough": {},
	"for":         {},
	"func":        {},
	"go":          {},
	"goto":        {},
	"if":          {},
	"import":      {},
	"interface":   {},
	"map":         {},
	"package":     {},
	"range":       {},
	"return":      {},
	"select":      {},
	"struct":      {},
	"switch":      {},
	"type":        {},
	"var":         {},
}

// ToPackageName sanitizes an input into a deterministic allowed go package name.
// It is used to turn kind names or versions into package names when performing go code generation.
func ToPackageName(input string) string {
	pkgName := regexp.MustCompile(`([^A-Za-z0-9_])`).ReplaceAllString(input, "_")
	if _, ok := goKeywords[pkgName]; ok {
		return pkgName + "_pkg"
	}
	return pkgName
}

// ManifestNameSuffix distinguishes generated manifests for multiple API groups.
func ManifestNameSuffix(group string) string {
	parts := strings.FieldsFunc(group, func(r rune) bool { return r == '.' || r == '-' || r == '_' })
	for i, part := range parts {
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, "")
}
