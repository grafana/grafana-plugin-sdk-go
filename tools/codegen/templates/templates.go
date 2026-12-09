package templates

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

//go:embed *.tmpl operator/*.tmpl app/*.tmpl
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
	templateCodec, _                  = template.ParseFS(templates, "codec.tmpl")
	templateLineage, _                = template.ParseFS(templates, "lineage.tmpl")
	templateThemaCodec, _             = template.ParseFS(templates, "themacodec.tmpl")
	templateWrappedType, _            = template.ParseFS(templates, "wrappedtype.tmpl")
	templateTSType, _                 = template.ParseFS(templates, "tstype.tmpl")
	templateConstants, _              = template.ParseFS(templates, "constants.tmpl")
	templateGoResourceClient, _       = template.ParseFS(templates, "resourceclient.tmpl")
	templateGoVersionedRouteClient, _ = template.ParseFS(templates, "client.tmpl")
	templateRuntimeObject, _          = template.ParseFS(templates, "runtimeobject.tmpl")

	templateWatcher, _ = template.ParseFS(templates, "app/watcher.tmpl")
	templateApp, _     = template.ParseFS(templates, "app/app.tmpl")

	templateOperatorKubeconfig, _ = template.ParseFS(templates, "operator/kubeconfig.tmpl")
	templateOperatorMain, _       = template.ParseFS(templates, "operator/main.tmpl")
	templateOperatorConfig, _     = template.ParseFS(templates, "operator/config.tmpl")

	templateManifestGoFile, _ = template.New("manifest_go.tmpl").Funcs(funcMap).ParseFS(templates, "manifest_go.tmpl")
)

var (
	// GoTypeString is a CustomMetadataFieldGoType for "string" go types
	GoTypeString = CustomMetadataFieldGoType{
		GoType: "string",
		SetFuncTemplate: func(inputVarName string, setToVarName string) string {
			return fmt.Sprintf("%s = %s", setToVarName, inputVarName)
		},
		GetFuncTemplate: func(varName string) string {
			return fmt.Sprintf("return %s", varName)
		},
	}
	// GoTypeInt is a CustomMetadataFieldGoType for "int" go types
	GoTypeInt = CustomMetadataFieldGoType{
		GoType: "int",
		SetFuncTemplate: func(inputVarName string, setToVarName string) string {
			return fmt.Sprintf("%s = strconv.Itoa(%s)", setToVarName, inputVarName)
		},
		GetFuncTemplate: func(varName string) string {
			return fmt.Sprintf("i, _ := strconv.Atoi(%s)\nreturn i", varName)
		},
		AdditionalImports: []string{"strconv"},
	}
	// GoTypeTime is a CustomMetadataFieldGoType for "time.Time" go types
	GoTypeTime = CustomMetadataFieldGoType{
		GoType: "time.Time",
		SetFuncTemplate: func(inputVarName string, setToVarName string) string {
			return fmt.Sprintf("%s = %s.Format(time.RFC3339)", setToVarName, inputVarName)
		},
		GetFuncTemplate: func(varName string) string {
			return fmt.Sprintf("parsed, _ := time.Parse(time.RFC3339, %s)\nreturn parsed", varName)
		},
		AdditionalImports: []string{"time"},
	}
)

// ResourceObjectTemplateMetadata is the metadata required by the Resource Object template
type ResourceObjectTemplateMetadata struct {
	HasSecureValues      bool
	Package              string
	TypeName             string
	SpecTypeName         string
	ObjectTypeName       string
	ObjectShortName      string
	OpenAPIModelName     string
	Subresources         []SubresourceMetadata
	CustomMetadataFields []ObjectMetadataField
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
	HasSecureValues bool
	Package         string
	Group           string
	Version         string
	Kind            string
	Plural          string
	// Resource is the lowercase API resource name. It is only emitted if it differs from the lowercased Plural.
	Resource         string
	Scope            string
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

// WriteCodec executes the Generic Resource Codec template, and writes out the generated go code to out
func WriteCodec(metadata SchemaMetadata, out io.Writer) error {
	return templateCodec.Execute(out, metadata)
}

// WriteThemaCodec executes the Thema-specific Codec template, and writes out the generated go code to out
func WriteThemaCodec(metadata ResourceObjectTemplateMetadata, out io.Writer) error {
	return templateThemaCodec.Execute(out, metadata)
}

// LineageMetadata is the metadata required by the lineage go code template
type LineageMetadata struct {
	Package           string
	TypeName          string
	CUEFile           string
	CUESelector       string
	SchemaPackagePath string
	SchemaPackageName string
	ObjectTypeName    string
	Subresources      []SubresourceMetadata
}

// WriteLineageGo executes the lineage go template, and writes out the generated go code to out
func WriteLineageGo(metadata LineageMetadata, out io.Writer) error {
	return templateLineage.Execute(out, metadata)
}

type ObjectMetadataField struct {
	JSONName  string
	FieldName string
	GoType    CustomMetadataFieldGoType
}

// CustomMetadataFieldGoType is a struct that contains information and codegen functions for a Go type which needs
// setters and getters in a resource.Object implementation
// TODO: do we need the approach to be this generic/is there a less-confusing way to implement this?
type CustomMetadataFieldGoType struct {
	// GoType is the type string (ex. "string", "time.Time")
	GoType string
	// SetFuncTemplate should return a go template string that sets the value.
	// inputVarName is the name of the variable in the SetX function (which has type of GoType),
	// and setToVarName is the name of the string-type variable which it must be set to
	SetFuncTemplate func(inputVarName string, setToVarName string) string
	// GetFuncTemplate should return a go template string that gets the value as the appropriate go type.
	// fromStringVarName is the string-type variable name which the value is currently stored as
	GetFuncTemplate func(fromStringVarName string) string
	// AdditionalImports is a list of any additional imports needed for the Get/Set functions or type (such as "time")
	AdditionalImports []string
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

type WatcherMetadata struct {
	codegen.KindProperties
	PackageName      string
	Repo             string
	CodegenPath      string
	Version          string
	KindPackage      string
	KindsAreGrouped  bool
	KindPackageAlias string
}

func (WatcherMetadata) ToPackageName(input string) string {
	return ToPackageName(input)
}

func WriteWatcher(metadata WatcherMetadata, out io.Writer) error {
	if metadata.KindPackageAlias == "" {
		metadata.KindPackageAlias = metadata.MachineName
	}
	metadata.KindPackageAlias = ToPackageName(metadata.KindPackageAlias)
	return templateWatcher.Execute(out, metadata)
}

func WriteOperatorKubeConfig(out io.Writer) error {
	return templateOperatorKubeconfig.Execute(out, nil)
}

type OperatorMainMetadata struct {
	PackageName     string
	ProjectName     string
	Repo            string
	CodegenPath     string
	WatcherPackage  string
	KindsAreGrouped bool
}

func (OperatorMainMetadata) ToPackageName(input string) string {
	return ToPackageName(input)
}

func (OperatorMainMetadata) ToPackageNameVariable(input string) string {
	return strings.ReplaceAll(ToPackageName(input), "_", "")
}

func (OperatorMainMetadata) GroupToPackageName(input string) string {
	return ToPackageName(strings.Split(input, ".")[0])
}

func WriteOperatorMain(metadata OperatorMainMetadata, out io.Writer) error {
	return templateOperatorMain.Execute(out, metadata)
}

func WriteOperatorConfig(out io.Writer) error {
	return templateOperatorConfig.Execute(out, nil)
}

type ManifestGoFileMetadata struct {
	Package              string
	Repo                 string
	CodegenPath          string
	KindsAreGrouped      bool
	ManifestData         app.ManifestData
	TypeVersions         []app.ManifestVersion
	OpenAPIVersions      map[string]bool
	CodegenManifestGroup string
}

func (m ManifestGoFileMetadata) GeneratedTypeVersions() []app.ManifestVersion {
	if m.TypeVersions != nil {
		return m.TypeVersions
	}
	return m.ManifestData.Versions
}

func (ManifestGoFileMetadata) ToAdmissionOperationName(input app.AdmissionOperation) string {
	switch strings.ToUpper(string(input)) {
	case string(app.AdmissionOperationCreate):
		return "AdmissionOperationCreate"
	case string(app.AdmissionOperationUpdate):
		return "AdmissionOperationUpdate"
	case string(app.AdmissionOperationDelete):
		return "AdmissionOperationDelete"
	case string(app.AdmissionOperationConnect):
		return "AdmissionOperationConnect"
	case string(app.AdmissionOperationAny):
		return "AdmissionOperationAny"
	default:
		return fmt.Sprintf("AdmissionOperation(\"%s\")", input)
	}
}

func (ManifestGoFileMetadata) ToJSONString(input any) string {
	j, _ := json.Marshal(input)
	return string(j)
}

func (ManifestGoFileMetadata) ToJSONBacktickString(input any) string {
	j, _ := json.Marshal(input)
	return "`" + strings.ReplaceAll(string(j), "`", "` + \"`\" + `") + "`"
}

func (ManifestGoFileMetadata) ToPackageName(input string) string {
	return ToPackageName(input)
}

func (ManifestGoFileMetadata) KindToPackageName(input string) string {
	return ToPackageName(strings.ToLower(input))
}

func (m ManifestGoFileMetadata) GetPackageName(kind, version string) string {
	if m.KindsAreGrouped {
		return ToPackageName(version)
	}
	return fmt.Sprintf("%s%s", m.KindToPackageName(kind), ToPackageName(version))
}

func (ManifestGoFileMetadata) GroupToPackageName(input string) string {
	return ToPackageName(strings.Split(input, ".")[0])
}

func (ManifestGoFileMetadata) GoKindName(kind string) string {
	if len(kind) > 0 {
		return strings.ToUpper(kind[:1]) + kind[1:]
	}
	return strings.ToUpper(kind)
}

func (ManifestGoFileMetadata) ExportedFieldName(name string) string {
	sanitized := regexp.MustCompile("[^A-Za-z0-9_]").ReplaceAllString(name, "")
	if len(sanitized) > 1 {
		return strings.ToUpper(sanitized[:1]) + sanitized[1:]
	}
	return strings.ToUpper(sanitized)
}

func (m ManifestGoFileMetadata) Packages() []string {
	pkgs := make([]string, 0)
	if m.KindsAreGrouped {
		gvs := make(map[string]string)
		for _, v := range m.GeneratedTypeVersions() {
			routes := v.Routes //nolint:staticcheck // Routes is deprecated but still decides which version packages are imported
			if m.OpenAPIVersions[v.Name] && len(v.Kinds)+len(routes.Cluster)+len(routes.Namespaced) == 0 {
				continue
			}
			gvs[fmt.Sprintf("%s/%s", m.GroupToPackageName(m.CodegenManifestGroup), ToPackageName(v.Name))] = ToPackageName(v.Name)
		}
		for pkg, alias := range gvs {
			pkgs = append(pkgs, fmt.Sprintf("%s \"%s\"", alias, filepath.Join(m.Repo, m.CodegenPath, pkg)))
		}
	} else {
		for _, v := range m.GeneratedTypeVersions() {
			for _, k := range v.Kinds {
				pkgs = append(pkgs, fmt.Sprintf("%s%s \"%s\"", m.KindToPackageName(k.Kind), ToPackageName(v.Name), filepath.Join(m.Repo, m.CodegenPath, m.KindToPackageName(k.Kind), ToPackageName(v.Name))))
			}
			routes := v.Routes //nolint:staticcheck // Routes is deprecated but still decides which version packages are imported
			if len(routes.Namespaced) > 0 || len(routes.Cluster) > 0 {
				pkgs = append(pkgs, fmt.Sprintf("%s \"%s\"", ToPackageName(v.Name), filepath.Join(m.Repo, m.CodegenPath, m.GroupToPackageName(m.CodegenManifestGroup), ToPackageName(v.Name))))
			}
		}
	}
	// Sort for consistent output
	slices.Sort(pkgs)
	return pkgs
}

// ReturnsKind returns true if the operation responds with the resource of a kind of the version, by
// referencing its schema (responseKind), rather than with a response type of its own. No Go response
// type is generated for such an operation.
func (ManifestGoFileMetadata) ReturnsKind(version app.ManifestVersion, op *spec3.Operation) bool {
	if op == nil || op.Responses == nil {
		return false
	}
	responses := make([]*spec3.Response, 0, len(op.Responses.StatusCodeResponses)+1)
	responses = append(responses, op.Responses.Default)
	for _, r := range op.Responses.StatusCodeResponses {
		responses = append(responses, r)
	}
	for _, r := range responses {
		if r == nil {
			continue
		}
		for _, content := range r.Content {
			if content == nil || content.Schema == nil {
				continue
			}
			ref, found := strings.CutPrefix(content.Schema.Ref.String(), "#/components/schemas/")
			if found && slices.ContainsFunc(version.Kinds, func(k app.ManifestVersionKind) bool { return k.Kind == ref }) {
				return true
			}
		}
	}
	return false
}

// HasQueryParams returns true if the operation declares a query parameter, which is the only kind of
// parameter that has a generated Go request params type.
func (ManifestGoFileMetadata) HasQueryParams(op *spec3.Operation) bool {
	if op == nil {
		return false
	}
	return slices.ContainsFunc(op.Parameters, func(p *spec3.Parameter) bool { return p != nil && p.In == "query" })
}

func (ManifestGoFileMetadata) StripLeadingSlash(path string) string {
	for len(path) > 0 && path[0] == '/' {
		path = path[1:]
	}
	return path
}

// HasVersionSchemas returns true if any kind in any version has a non-nil schema.
// Used by the manifest Go template to avoid emitting an empty var () block.
func (m ManifestGoFileMetadata) HasVersionSchemas() bool {
	for _, v := range m.ManifestData.Versions {
		for _, k := range v.Kinds {
			if k.Schema != nil {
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

type AppMetadata struct {
	PackageName         string
	ProjectName         string
	Repo                string
	CodegenPath         string
	WatcherPackage      string
	ManifestPackagePath string
	KindsAreGrouped     bool
	Resources           []AppMetadataKind
}

type AppMetadataKind struct {
	codegen.KindProperties
	Versions []string
}

type extendedAppMetadata struct {
	AppMetadata
	GVToKindAll     map[schema.GroupVersion][]codegen.KindProperties
	GVToKindCurrent map[schema.GroupVersion][]codegen.KindProperties
}

func (AppMetadata) ToPackageName(input string) string {
	return ToPackageName(input)
}

func (AppMetadata) ToPackageNameVariable(input string) string {
	return strings.ReplaceAll(ToPackageName(input), "_", "")
}

func (AppMetadata) GroupToPackageName(input string) string {
	return ToPackageName(strings.Split(input, ".")[0])
}

func WriteAppGoFile(metadata AppMetadata, out io.Writer) error {
	md := extendedAppMetadata{
		AppMetadata:     metadata,
		GVToKindAll:     make(map[schema.GroupVersion][]codegen.KindProperties),
		GVToKindCurrent: make(map[schema.GroupVersion][]codegen.KindProperties),
	}
	for _, k := range md.Resources {
		gv := schema.GroupVersion{Group: k.Group, Version: k.Current}
		l, ok := md.GVToKindCurrent[gv]
		if !ok {
			l = make([]codegen.KindProperties, 0)
		}
		l = append(l, k.KindProperties)
		md.GVToKindCurrent[gv] = l
		for _, v := range k.Versions {
			gv := schema.GroupVersion{Group: k.Group, Version: v}
			l, ok := md.GVToKindAll[gv]
			if !ok {
				l = make([]codegen.KindProperties, 0)
			}
			l = append(l, k.KindProperties)
			md.GVToKindAll[gv] = l
		}
	}
	return templateApp.Execute(out, md)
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
	ParamValues    []GoCustomRouteParamValues
}

// GoImport is a package a generated file imports, with the name it is imported as.
type GoImport struct {
	Alias string
	Path  string
}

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
	for i := 0; i < len(metadata.CustomRoutes); i++ {
		slices.SortFunc(metadata.CustomRoutes[i].ParamValues, func(a GoCustomRouteParamValues, b GoCustomRouteParamValues) int {
			return strings.Compare(a.FieldName, b.FieldName)
		})
	}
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
	for i := 0; i < len(metadata.NamespacedRoutes); i++ {
		slices.SortFunc(metadata.NamespacedRoutes[i].ParamValues, func(a GoCustomRouteParamValues, b GoCustomRouteParamValues) int {
			return strings.Compare(a.FieldName, b.FieldName)
		})
	}
	for i := 0; i < len(metadata.ClusterRoutes); i++ {
		slices.SortFunc(metadata.ClusterRoutes[i].ParamValues, func(a GoCustomRouteParamValues, b GoCustomRouteParamValues) int {
			return strings.Compare(a.FieldName, b.FieldName)
		})
	}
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
