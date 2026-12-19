package templates

import (
	"embed"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkapi "github.com/grafana/grafana-plugin-sdk-go/v3/api"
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
		"refString": func(ref spec.Ref) string {
			return ref.String()
		},
		// goString renders s as a valid, fully-escaped Go double-quoted string
		// literal (including the surrounding quotes). strconv.Quote escapes quotes,
		// newlines, backslashes and control characters, so descriptions sourced
		// from multi-line CUE doc comments produce parseable Go.
		"goString": strconv.Quote,
		"goValue":  goValue,
		// goBoolPtr renders a *bool as a Go expression that evaluates to a *bool.
		// A nil pointer renders as "nil".
		"goBoolPtr": func(b *bool) string {
			if b == nil {
				return "nil"
			}
			return "new(" + strconv.FormatBool(*b) + ")"
		},
	}

	templateResourceObject, _         = template.ParseFS(templates, "resourceobject.tmpl")
	templateSchema, _                 = template.ParseFS(templates, "schema.tmpl")
	templateWrappedType, _            = template.ParseFS(templates, "wrappedtype.tmpl")
	templateTSType, _                 = template.ParseFS(templates, "tstype.tmpl")
	templateConstants, _              = template.ParseFS(templates, "constants.tmpl")
	templateGoResourceClient, _       = template.ParseFS(templates, "resourceclient.tmpl")
	templateGoVersionedRouteClient, _ = template.ParseFS(templates, "client.tmpl")
	templateRuntimeObject, _          = template.ParseFS(templates, "runtimeobject.tmpl")

	templateManifestGoFile, _ = template.New("manifest_go.tmpl").Funcs(funcMap).ParseFS(templates, "manifest_go.tmpl")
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

// SchemaMetadata is the metadata required by the Resource Schema template
type SchemaMetadata struct {
	Package string
	Group   string
	Version string
	Kind    string
	// Resource is the lowercase API resource name.
	Resource         string
	Namespaced       bool
	SelectableFields []SchemaMetadataSelectableField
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

type SchemaMetadataSelectableField struct {
	Field                string
	Optional             bool
	Type                 string
	OptionalFieldsInPath []string
	// Union, when set, replaces the flat path-based emission with per-variant
	// pointer checks.
	Union *UnionFieldAccess
}

func (SchemaMetadata) ToObjectPath(s string) string {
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

// WriteSchema executes the Resource Schema template, and writes out the generated go code to out
func WriteSchema(metadata SchemaMetadata, out io.Writer) error {
	return templateSchema.Execute(out, metadata)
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
	NameSuffix      string
	OpenAPIVersions map[string]bool
	Package         string
	ManifestData    sdkapi.GroupDefinition
}

func (ManifestGoFileMetadata) ToAdmissionOperationName(input sdkapi.AdmissionOperation) string {
	switch strings.ToUpper(string(input)) {
	case string(sdkapi.AdmissionOperationCreate):
		return "AdmissionOperationCreate"
	case string(sdkapi.AdmissionOperationUpdate):
		return "AdmissionOperationUpdate"
	case string(sdkapi.AdmissionOperationDelete):
		return "AdmissionOperationDelete"
	case string(sdkapi.AdmissionOperationConnect):
		return "AdmissionOperationConnect"
	case string(sdkapi.AdmissionOperationAny):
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
	for _, v := range m.ManifestData.Versions {
		for _, k := range v.Kinds {
			if k.Schema != nil || (k.Health != nil && k.Health.Details != nil) {
				return true
			}
		}
	}
	return false
}

// SortedRoleKeys returns the keys of ManifestData.Roles in sorted order
// so the template produces deterministic output.
func (m ManifestGoFileMetadata) SortedRoleKeys() []string {
	keys := slices.Collect(maps.Keys(m.ManifestData.Roles))
	slices.Sort(keys)
	return keys
}

func WriteManifestGoFile(metadata ManifestGoFileMetadata, out io.Writer) error {
	return templateManifestGoFile.Execute(out, metadata)
}

type ConstantsMetadata struct {
	Package string
	Group   string
	Version string
}

func WriteConstantsFile(metadata ConstantsMetadata, out io.Writer) error {
	return templateConstants.Execute(out, metadata)
}

type GoResourceClientMetadata struct {
	PackageName  string
	KindName     string
	KindPrefix   string
	Subresources []GoResourceClientSubresource
	CustomRoutes []GoClientCustomRoute
	Imports      []GoImport
}

type GoClientCustomRoute struct {
	TypeName string
	// ResponseType is the Go type the route's client method returns, which is the generated
	// <TypeName>Response unless the route returns the resource of a kind.
	ResponseType string
	// ResponseImport is the package of ResponseType, when it is not the package of the client.
	ResponseImport *GoImport
	Path           string
	Method         string
	HasParams      bool
	HasBody        bool
	// PathParams are the parameters in Path, in the order they appear.
	PathParams []GoCustomRouteParamValues
}

// GoImport is a package a generated file imports, with the name it is imported as.
type GoImport struct {
	Alias string
	Path  string
}

// GoCustomRouteParamValues is a route parameter: its name in the route, and the Go field that holds it.
type GoCustomRouteParamValues struct {
	Key       string
	FieldName string
}

type GoResourceClientSubresource struct {
	FieldName   string
	Subresource string
}

func WriteGoResourceClient(metadata GoResourceClientMetadata, out io.Writer) error {
	// sort custom route data for consistent output
	slices.SortFunc(metadata.Subresources, func(a, b GoResourceClientSubresource) int {
		return strings.Compare(a.Subresource, b.Subresource)
	})
	slices.SortFunc(metadata.CustomRoutes, func(a, b GoClientCustomRoute) int {
		return strings.Compare(fmt.Sprintf("%s|%s", a.Path, a.Method), fmt.Sprintf("%s|%s", b.Path, b.Method))
	})
	return templateGoResourceClient.Execute(out, metadata)
}

type GoCustomRouteClientMetadata struct {
	PackageName      string
	NamespacedRoutes []GoClientCustomRoute
	ClusterRoutes    []GoClientCustomRoute
	Group            string
	Version          string
	Imports          []GoImport
}

func WriteGoCustomRouteClient(metadata GoCustomRouteClientMetadata, out io.Writer) error {
	slices.SortFunc(metadata.NamespacedRoutes, func(a, b GoClientCustomRoute) int {
		return strings.Compare(fmt.Sprintf("%s|%s", a.Path, a.Method), fmt.Sprintf("%s|%s", b.Path, b.Method))
	})
	slices.SortFunc(metadata.ClusterRoutes, func(a, b GoClientCustomRoute) int {
		return strings.Compare(fmt.Sprintf("%s|%s", a.Path, a.Method), fmt.Sprintf("%s|%s", b.Path, b.Method))
	})
	return templateGoVersionedRouteClient.Execute(out, metadata)
}

type RuntimeObjectWrapperMetadata struct {
	PackageName               string
	WrapperTypeName           string
	TypeName                  string
	OpenAPIModelName          string
	HasObjectMeta             bool
	HasListMeta               bool
	AddDeepCopyForTypeName    bool
	KubernetesCodegenComments bool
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

// goValue emits JSON-shaped extension values as Go literals using any.
func goValue(value any) string {
	switch v := value.(type) {
	case map[string]any:
		fields := make([]string, 0, len(v))
		for _, key := range slices.Sorted(maps.Keys(v)) {
			fields = append(fields, strconv.Quote(key)+":"+goValue(v[key]))
		}
		return "map[string]any{" + strings.Join(fields, ",") + "}"
	case []any:
		items := make([]string, len(v))
		for i, item := range v {
			items[i] = goValue(item)
		}
		return "[]any{" + strings.Join(items, ",") + "}"
	default:
		return fmt.Sprintf("%#v", value)
	}
}

// ManifestNameSuffix distinguishes generated manifests for multiple API groups.
func ManifestNameSuffix(group string) string {
	parts := strings.FieldsFunc(group, func(r rune) bool { return r == '.' || r == '-' || r == '_' })
	for i, part := range parts {
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, "")
}
