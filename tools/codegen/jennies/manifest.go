//nolint:dupl
package jennies

import (
	"bytes"
	"cmp"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/format"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"cuelang.org/go/cue"
	"golang.org/x/tools/imports"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/codejen"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/templates"
	sdkapi "github.com/grafana/grafana-plugin-sdk-go/v3/api"
	"github.com/grafana/grafana-plugin-sdk-go/v3/apis/api/groupdefinition/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	sdkroutes "github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

const (
	keyAPIVersion = "apiVersion"
	keyKind       = "kind"
	keyMetadata   = "metadata"
	keySpec       = "spec"
)

type ManifestOutputEncoder func(any) ([]byte, error)

// ManifestGenerator generates a JSON/YAML GroupDefinition v1alpha1 object, whose kind
// schemas are OpenAPI documents.
type ManifestGenerator struct {
	Encoder       ManifestOutputEncoder
	FileExtension string
	// FileName overrides the generated manifest's filename. When empty, the filename
	// defaults to "<appName>-manifest.<FileExtension>".
	FileName       string
	IncludeSchemas bool
}

func (*ManifestGenerator) JennyName() string {
	return "ManifestGenerator"
}

// Generate creates the manifest go file for the provided app manifest
// nolint:dupl
func (m *ManifestGenerator) Generate(appManifest codegen.GroupDefinition) (codejen.Files, error) {
	manifestData, err := buildManifestData(appManifest, m.IncludeSchemas)
	if err != nil {
		return nil, err
	}

	if manifestData.Group == "" {
		if len(manifestData.Versions) > 0 {
			// API Resource kinds that have no group are not allowed, error at this point
			return nil, errors.New("all APIResource kinds must have a non-empty group")
		}
		// No kinds, make an assumption for the group name
		manifestData.Group = fmt.Sprintf("%s.ext.grafana.app", manifestData.AppName)
	}

	manifestSpec, err := v1alpha1.SpecFromGroupDefinition(*manifestData)
	if err != nil {
		return nil, err
	}

	// Make into kubernetes format
	output := make(map[string]any)
	output[keyAPIVersion] = v1alpha1.GroupVersion.String()
	output[keyKind] = "GroupDefinition"
	output[keyMetadata] = map[string]string{
		"name": manifestData.AppName,
	}
	output[keySpec] = manifestSpec

	files := make(codejen.Files, 0, 1)
	out, err := m.Encoder(output)
	if err != nil {
		return nil, err
	}
	fileName := m.FileName
	if fileName == "" {
		fileName = fmt.Sprintf("%s-manifest.%s", manifestData.AppName, m.FileExtension)
	}
	files = append(files, codejen.File{
		RelativePath: fileName,
		Data:         out,
		From:         []codejen.NamedJenny{m},
	})

	return files, nil
}

type ManifestGoGenerator struct {
	UniqueNames        bool
	Package            string
	ProjectRepo        string
	CodegenPath        string
	DestinationPath    string
	GroupByKind        bool
	IncludeSchemas     bool
	SkipImportsProcess bool
}

func (*ManifestGoGenerator) JennyName() string {
	return "ManifestGoGenerator"
}

func (g *ManifestGoGenerator) Generate(appManifest codegen.GroupDefinition) (codejen.Files, error) {
	manifestData, err := buildManifestData(appManifest, g.IncludeSchemas)
	if err != nil {
		return nil, err
	}

	if manifestData.Group == "" {
		if len(manifestData.Versions) > 0 {
			// API Resource kinds that have no group are not allowed, error at this point
			return nil, errors.New("all APIResource kinds must have a non-empty group")
		}
		// No kinds, make an assumption for the group name
		manifestData.Group = fmt.Sprintf("%s.ext.grafana.app", manifestData.AppName)
	}

	openAPIVersions := make(map[string]bool)
	for _, version := range appManifest.Versions() {
		routes := externalRoutes(version)
		openAPIVersions[version.Name()] = len(routes.Cluster)+len(routes.Namespaced)+len(routes.Schemas) > 0
	}
	buf := bytes.Buffer{}
	suffix := ""
	if g.UniqueNames {
		suffix = templates.ManifestNameSuffix(manifestData.Group)
	}
	err = templates.WriteManifestGoFile(templates.ManifestGoFileMetadata{
		NameSuffix:      suffix,
		Package:         g.Package,
		OpenAPIVersions: openAPIVersions,
		ManifestData:    *manifestData,
	}, &buf)
	if err != nil {
		return nil, err
	}

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return nil, err
	}

	if !g.SkipImportsProcess {
		formatted, err = imports.Process("", formatted, &imports.Options{
			Comments: true,
		})
		if err != nil {
			return nil, err
		}
	}

	fileGroup := appManifest.Properties().Group
	if g.UniqueNames {
		fileGroup = manifestData.Group
	}
	files := make(codejen.Files, 0, 1)
	files = append(files, codejen.File{
		Data:         formatted,
		RelativePath: filepath.Join(g.DestinationPath, fmt.Sprintf("%s_manifest_gen.go", fileGroup)),
		From:         []codejen.NamedJenny{g},
	})

	return files, nil
}

//nolint:revive,gocognit,funlen,gocyclo
func buildManifestData(m codegen.GroupDefinition, includeSchemas bool) (*sdkapi.GroupDefinition, error) {
	manifest := sdkapi.GroupDefinition{
		AppName:          m.Properties().AppName,
		AppDisplayName:   m.Properties().AppDisplayName,
		Group:            m.Properties().FullGroup,
		Versions:         make([]sdkapi.ManifestVersion, 0),
		PreferredVersion: m.Properties().PreferredVersion,
	}

	manifest.AppName = m.Name()
	manifest.Group = m.Properties().FullGroup
	if m.Properties().Embed != nil {
		manifest.Embed = make(map[string]sdkapi.ManifestResourceEmbed, len(m.Properties().Embed))
		for resource, embed := range m.Properties().Embed {
			manifest.Embed[resource] = sdkapi.ManifestResourceEmbed{ReembedVersion: embed.ReembedVersion}
		}
	}

	hasAnyValidation := false
	hasAnyMutation := false
	hasAnyConversion := false

	for _, version := range m.Versions() {
		ver := sdkapi.ManifestVersion{
			Name:   version.Name(),
			Served: version.Properties().Served,
			Kinds:  make([]sdkapi.ManifestVersionKind, len(version.Kinds())),
		}
		kindRouteSchemas := newRouteSchemaSet()
		for i, kind := range version.Kinds() {
			if kind.Conversion {
				hasAnyConversion = true
			}

			mvkind, err := processKindVersion(kind, version.Name(), includeSchemas, kindRouteSchemas)
			if err != nil {
				return nil, err
			}
			if len(kind.Validation.Operations) > 0 {
				hasAnyValidation = true
			}
			if len(kind.Mutation.Operations) > 0 {
				hasAnyMutation = true
			}

			ver.Kinds[i] = mvkind
		}
		// routes
		routes := &ver.Routes //nolint:staticcheck // Routes is deprecated but still emitted alongside OpenAPI
		routesAdditionalSchemas := make(map[string]spec.SchemaProps)
		// The resources of the kinds that routes return are components of the version
		responseKinds, err := routeResponseKinds(version)
		if err != nil {
			return nil, err
		}
		for _, name := range slices.Sorted(maps.Keys(responseKinds)) {
			resourceSchemas, err := kindResourceSchemas(responseKinds[name])
			if err != nil {
				return nil, err
			}
			for key, schema := range resourceSchemas {
				routesAdditionalSchemas[key] = schema.SchemaProps
			}
		}
		if len(version.Routes().Namespaced) > 0 {
			routes.Namespaced = make(map[string]spec3.PathProps)
			for sourcePath, sourceMethodsMap := range version.Routes().Namespaced {
				targetPathProps, additional, err := buildPathPropsFromMethods(sourcePath, sourceMethodsMap)
				if err != nil {
					return nil, fmt.Errorf("custom routes error for namespaced path '%s' on version %s: %w", sourcePath, version.Name(), err)
				}
				routes.Namespaced[sourcePath] = targetPathProps
				if len(additional) > 0 {
					maps.Copy(routesAdditionalSchemas, additional)
				}
			}
		}
		if len(version.Routes().Cluster) > 0 {
			routes.Cluster = make(map[string]spec3.PathProps)
			for sourcePath, sourceMethodsMap := range version.Routes().Cluster {
				targetPathProps, additional, err := buildPathPropsFromMethods(sourcePath, sourceMethodsMap)
				if err != nil {
					return nil, fmt.Errorf("custom routes error for cluster path '%s' on version %s: %w", sourcePath, version.Name(), err)
				}
				routes.Cluster[sourcePath] = targetPathProps
				if len(additional) > 0 {
					maps.Copy(routesAdditionalSchemas, additional)
				}
			}
		}
		if len(routesAdditionalSchemas) > 0 {
			routes.Schemas = make(map[string]spec.Schema)
			for key, val := range routesAdditionalSchemas {
				routes.Schemas[key] = spec.Schema{
					SchemaProps: val,
				}
			}
		}
		if err := mergeExternalVersionRoutes(&ver, externalRoutes(version)); err != nil {
			return nil, fmt.Errorf("external routes for version %s: %w", version.Name(), err)
		}
		if err := buildVersionOpenAPI(&ver, kindRouteSchemas); err != nil {
			return nil, fmt.Errorf("version %s: %w", version.Name(), err)
		}
		manifest.Versions = append(manifest.Versions, ver)
	}

	for _, name := range slices.Sorted(maps.Keys(m.Properties().VersionRewrites)) {
		manifest.Versions = append(manifest.Versions, sdkapi.ManifestVersion{Name: name, Rewrite: m.Properties().VersionRewrites[name]})
	}
	slices.SortFunc(manifest.Versions, func(a, b sdkapi.ManifestVersion) int { return strings.Compare(a.Name, b.Name) })

	if extra := m.Properties().ExtraPermissions; len(extra.AccessKinds) > 0 || len(extra.DelegatedAccessKinds) > 0 {
		manifest.ExtraPermissions = &sdkapi.Permissions{
			AccessKinds:          toKindPermissions(extra.AccessKinds),
			DelegatedAccessKinds: toKindPermissions(extra.DelegatedAccessKinds),
		}
	}

	operatorURL, err := resolveOperatorURL(m.Properties())
	if err != nil {
		return nil, err
	}
	if operatorURL != nil {
		conversionPath, validationPath, mutationPath := operatorWebhookPaths(m.Properties())
		webhooks := sdkapi.ManifestOperatorWebhookProperties{}
		if hasAnyConversion {
			webhooks.ConversionPath = conversionPath
		}
		if hasAnyValidation {
			webhooks.ValidationPath = validationPath
		}
		if hasAnyMutation {
			webhooks.MutationPath = mutationPath
		}
		manifest.Operator = &sdkapi.ManifestOperatorInfo{
			URL:      *operatorURL,
			Webhooks: &webhooks,
		}
	}

	// Roles and RoleBindings
	// Generate default Roles and RoleBindings if none were specified
	// TODO: should this be in the jenny, or the parser?
	roles := m.Properties().Roles
	bindings := m.Properties().RoleBindings
	if m.Properties().Roles == nil {
		var defaultBindings codegen.GroupDefinitionPropertiesRoleBindings
		roles, defaultBindings = buildDefaultManifestRolesAndBindings(m)
		if bindings == nil {
			bindings = &defaultBindings
		}
	}
	manifest.Roles = make(map[string]sdkapi.ManifestRole)
	for k, v := range roles {
		converted := sdkapi.ManifestRole{
			Title:       v.Title,
			Description: v.Description,
			Kinds:       make([]sdkapi.ManifestRoleKind, len(v.Kinds)),
			Routes:      make([]string, len(v.Routes)),
		}
		for idx, kind := range v.Kinds {
			converted.Kinds[idx] = sdkapi.ManifestRoleKind{
				Kind:          kind.Kind,
				PermissionSet: kind.PermissionSet,
				Verbs:         kind.Verbs,
			}
		}
		copy(converted.Routes, v.Routes)
		manifest.Roles[k] = converted
	}
	if bindings != nil {
		manifest.RoleBindings = &sdkapi.ManifestRoleBindings{
			Viewer:     bindings.Viewer,
			Editor:     bindings.Editor,
			Admin:      bindings.Admin,
			Additional: bindings.Additional,
		}
	}

	return &manifest, errors.Join(
		validateManifestRoles(manifest),
		manifest.Validate(),
		sdkroutes.Validate(&manifest, sdkroutes.Options{}),
	)
}

// resolveOperatorURL determines the operator URL from the manifest properties.
// The structured operator.url takes precedence over the deprecated operatorURL,
// but if both are set they must have the same value. It returns nil if neither is set.
func resolveOperatorURL(props codegen.GroupDefinitionProperties) (*string, error) {
	var structuredURL *string
	if props.Operator != nil {
		structuredURL = props.Operator.URL
	}
	deprecatedURL := props.OperatorURL //nolint:staticcheck // fallback support for the deprecated field is the purpose of this function

	if structuredURL != nil && deprecatedURL != nil && *structuredURL != *deprecatedURL {
		return nil, fmt.Errorf("operatorURL (%q) and operator.url (%q) are both set but differ; set only operator.url", *deprecatedURL, *structuredURL)
	}
	if structuredURL != nil {
		return structuredURL, nil
	}
	return deprecatedURL, nil
}

// operatorWebhookPaths returns the conversion, validation, and mutation webhook paths
// from the manifest properties, falling back to the default paths when not configured.
func operatorWebhookPaths(props codegen.GroupDefinitionProperties) (conversionPath, validationPath, mutationPath string) {
	conversionPath = "/convert"
	validationPath = "/validate"
	mutationPath = "/mutate"
	if props.Operator == nil || props.Operator.Webhooks == nil {
		return conversionPath, validationPath, mutationPath
	}
	if props.Operator.Webhooks.ConversionPath != "" {
		conversionPath = props.Operator.Webhooks.ConversionPath
	}
	if props.Operator.Webhooks.ValidationPath != "" {
		validationPath = props.Operator.Webhooks.ValidationPath
	}
	if props.Operator.Webhooks.MutationPath != "" {
		mutationPath = props.Operator.Webhooks.MutationPath
	}
	return conversionPath, validationPath, mutationPath
}

// joinKindNames joins a sorted list of kind plural names into a
// human-readable English string with correct punctuation:
//
//	[]              -> ""
//	["As"]          -> "As"
//	["As", "Bs"]    -> "As and Bs"
//	["As","Bs","Cs"] -> "As, Bs, and Cs"
func joinKindNames(names []string) string {
	var b strings.Builder
	for i, k := range names {
		if i > 0 {
			if len(names) > 2 {
				_, _ = b.WriteString(",")
			}
			if i == len(names)-1 {
				_, _ = b.WriteString(" and ")
			} else {
				_, _ = b.WriteString(" ")
			}
		}
		_, _ = b.WriteString(k)
	}
	return b.String()
}

func buildDefaultManifestRolesAndBindings(m codegen.GroupDefinition) (map[string]codegen.GroupDefinitionPropertiesRole, codegen.GroupDefinitionPropertiesRoleBindings) {
	viewer := sdkapi.ManifestRolePermissionSetViewer
	editor := sdkapi.ManifestRolePermissionSetEditor
	admin := sdkapi.ManifestRolePermissionSetAdmin
	readerKinds := make(map[string]struct{})
	editorKinds := make(map[string]struct{})
	adminKinds := make(map[string]struct{})
	readerRoleKinds := make([]codegen.GroupDefinitionPropertiesRoleKind, 0)
	editorRoleKinds := make([]codegen.GroupDefinitionPropertiesRoleKind, 0)
	adminRoleKinds := make([]codegen.GroupDefinitionPropertiesRoleKind, 0)
	kindListMap := make(map[string]struct{}, 0)
	for _, v := range m.Versions() {
		for _, k := range v.Kinds() {
			if _, ok := readerKinds[k.Kind]; !ok {
				readerKinds[k.Kind] = struct{}{}
				readerRoleKinds = append(readerRoleKinds, codegen.GroupDefinitionPropertiesRoleKind{
					Kind:          k.Kind,
					PermissionSet: &viewer,
				})
			}
			if _, ok := editorKinds[k.Kind]; !ok {
				editorKinds[k.Kind] = struct{}{}
				editorRoleKinds = append(editorRoleKinds, codegen.GroupDefinitionPropertiesRoleKind{
					Kind:          k.Kind,
					PermissionSet: &editor,
				})
			}
			if _, ok := adminKinds[k.Kind]; !ok {
				adminKinds[k.Kind] = struct{}{}
				adminRoleKinds = append(adminRoleKinds, codegen.GroupDefinitionPropertiesRoleKind{
					Kind:          k.Kind,
					PermissionSet: &admin,
				})
			}
			kindListMap[k.PluralName] = struct{}{}
		}
	}
	readerKey := fmt.Sprintf("%s:reader", strings.ToLower(m.Name()))
	editorKey := fmt.Sprintf("%s:editor", strings.ToLower(m.Name()))
	adminKey := fmt.Sprintf("%s:admin", strings.ToLower(m.Name()))
	kindList := make([]string, 0, len(kindListMap))
	for k := range kindListMap {
		kindList = append(kindList, k)
	}
	slices.Sort(kindList)
	allKindsDesc := joinKindNames(kindList)
	roles := map[string]codegen.GroupDefinitionPropertiesRole{
		readerKey: {
			Title:       fmt.Sprintf("%s Reader", m.Properties().AppDisplayName),
			Description: fmt.Sprintf("Read %s", allKindsDesc),
			Kinds:       readerRoleKinds,
		},
		editorKey: {
			Title:       fmt.Sprintf("%s Editor", m.Properties().AppDisplayName),
			Description: fmt.Sprintf("Create, Read, Update, and Delete %s", allKindsDesc),
			Kinds:       editorRoleKinds,
		},
		adminKey: {
			Title:       fmt.Sprintf("%s Admin", m.Properties().AppDisplayName),
			Description: fmt.Sprintf("Allows all actions on %s", allKindsDesc),
			Kinds:       adminRoleKinds,
		},
	}

	bindings := codegen.GroupDefinitionPropertiesRoleBindings{
		Viewer: []string{readerKey},
		Editor: []string{editorKey},
		Admin:  []string{adminKey},
	}

	return roles, bindings
}

func getRouteNames(p *spec3.PathProps) []string {
	routes := make([]string, 0)
	if p.Get != nil {
		routes = append(routes, p.Get.OperationId)
	}
	if p.Post != nil {
		routes = append(routes, p.Post.OperationId)
	}
	if p.Put != nil {
		routes = append(routes, p.Put.OperationId)
	}
	if p.Patch != nil {
		routes = append(routes, p.Patch.OperationId)
	}
	if p.Delete != nil {
		routes = append(routes, p.Delete.OperationId)
	}
	if p.Options != nil {
		routes = append(routes, p.Options.OperationId)
	}
	if p.Head != nil {
		routes = append(routes, p.Head.OperationId)
	}
	return routes
}

func validateManifestRoles(manifest sdkapi.GroupDefinition) error {
	routes := make(map[string]struct{})
	for _, v := range manifest.Versions {
		for _, k := range v.Kinds {
			for _, r := range k.Routes {
				for _, rr := range getRouteNames(&r) {
					routes[rr] = struct{}{}
				}
			}
		}
		versionRoutes := v.Routes //nolint:staticcheck // Routes is deprecated but still registers version-level handlers
		for _, r := range versionRoutes.Namespaced {
			for _, rr := range getRouteNames(&r) {
				routes[rr] = struct{}{}
			}
		}
		for _, r := range versionRoutes.Cluster {
			for _, rr := range getRouteNames(&r) {
				routes[rr] = struct{}{}
			}
		}
	}
	var errs error
	for name, role := range manifest.Roles {
		for _, r := range role.Routes {
			if _, ok := routes[r]; !ok {
				errs = errors.Join(errs, fmt.Errorf("invalid role %s: route %s does not exist in manifest", name, r))
			}
		}
	}
	return errs
}

// manifestKindSearch translates a kind's search endpoint choices into the manifest.
// Only choices that differ from the endpoint's default are written out, keeping the
// manifest data clean; a nil pointer is interpreted as the default downstream.
// /search and /trash default to served, /search/hybrid and global index inclusion to off.
func manifestKindSearch(search codegen.KindSearch) *sdkapi.ManifestVersionKindSearch {
	if search.Endpoint && search.Trash && !search.Hybrid && !search.Global {
		return nil
	}
	out := &sdkapi.ManifestVersionKindSearch{}
	if !search.Endpoint {
		out.Endpoint = &search.Endpoint
	}
	if !search.Trash {
		out.Trash = &search.Trash
	}
	if search.Hybrid {
		out.Hybrid = &search.Hybrid
	}
	if search.Global {
		out.Global = &search.Global
	}
	return out
}

// manifestKindEmbed translates a kind's embed configuration into the manifest.
func manifestKindEmbed(embed *codegen.KindEmbed) *sdkapi.ManifestVersionKindEmbed {
	if embed == nil {
		return nil
	}
	fields := make([]sdkapi.ManifestVersionKindEmbedField, len(embed.Fields))
	for i, field := range embed.Fields {
		fields[i] = sdkapi.ManifestVersionKindEmbedField{Name: field.Name, Path: field.Path}
	}
	return &sdkapi.ManifestVersionKindEmbed{Fields: fields}
}

func manifestKindExtensions(extensions *codegen.KindExtensions) *sdkapi.ManifestVersionKindExtensions {
	if extensions == nil {
		return nil
	}
	provisioning := manifestKindProvisioning(extensions.Provisioning)
	ui := manifestKindUI(extensions.UI)
	if provisioning == nil && ui == nil {
		return nil
	}
	return &sdkapi.ManifestVersionKindExtensions{Provisioning: provisioning, UI: ui}
}

func manifestKindUI(ui *codegen.KindUI) *sdkapi.ManifestVersionKindUI {
	if ui == nil || *ui == (codegen.KindUI{}) {
		return nil
	}
	return &sdkapi.ManifestVersionKindUI{
		Icon:        ui.Icon,
		Route:       ui.Route,
		CreateRoute: ui.CreateRoute,
		Label:       ui.Label,
		LabelPlural: ui.LabelPlural,
	}
}

func manifestKindProvisioning(provisioning *codegen.KindProvisioning) *sdkapi.ManifestVersionKindProvisioning {
	if provisioning == nil || provisioning.Enabled {
		return nil
	}
	return &sdkapi.ManifestVersionKindProvisioning{Enabled: &provisioning.Enabled}
}

type simpleOpenAPIDoc[T any] struct {
	Components struct {
		Schemas map[string]T `json:"schemas" yaml:"schemas"`
	} `json:"components" yaml:"components"`
}

//nolint:revive,funlen,unparam,gocognit,gocyclo
func processKindVersion(vk codegen.VersionedKind, version string, includeSchema bool, routeSchemas ...*routeSchemaSet) (sdkapi.ManifestVersionKind, error) {
	if err := validateSearchFields(vk, version); err != nil {
		return sdkapi.ManifestVersionKind{}, err
	}
	if err := validateEmbedFields(vk, version); err != nil {
		return sdkapi.ManifestVersionKind{}, err
	}
	mver := sdkapi.ManifestVersionKind{
		Kind:         vk.Kind,
		SecureValues: vk.SecureValues,
		Plural:       vk.PluralName,
		Resource:     kindResource(vk),
		Scope:        vk.Scope,
		UserReadable: vk.UserReadable,
		Conversion:   vk.Conversion,
	}
	if vk.Query != nil {
		mver.Query = &sdkapi.ManifestVersionKindQuery{Endpoint: new(vk.Query.Endpoint)}
	}
	if vk.Health != nil {
		mver.Health = &sdkapi.ManifestVersionKindHealth{Endpoint: new(vk.Health.Endpoint)}
	}
	// FolderScoped defaults to true, so only carry an explicit opt-out (false) to keep
	// the manifest data clean; a nil pointer is interpreted as folder-scoped downstream.
	if !vk.FolderScoped {
		folderScoped := vk.FolderScoped
		mver.FolderScoped = &folderScoped
	}
	if vk.ListKeys != nil && !*vk.ListKeys {
		mver.Storage = &sdkapi.ManifestVersionKindStorage{ListKeys: new(false)}
	}
	mver.Search = manifestKindSearch(vk.Search)
	mver.Embed = manifestKindEmbed(vk.Embed)
	mver.Extensions = manifestKindExtensions(vk.Extensions)
	if len(vk.Mutation.Operations) > 0 {
		operations, err := sanitizeAdmissionOperations(vk.Mutation.Operations)
		if err != nil {
			return sdkapi.ManifestVersionKind{}, fmt.Errorf("mutation operations error: %w", err)
		}
		mver.Admission = &sdkapi.AdmissionCapabilities{
			Mutation: &sdkapi.MutationCapability{
				Operations: operations,
			},
		}
	}
	if len(vk.Validation.Operations) > 0 {
		if mver.Admission == nil {
			mver.Admission = &sdkapi.AdmissionCapabilities{}
		}
		operations, err := sanitizeAdmissionOperations(vk.Validation.Operations)
		if err != nil {
			return sdkapi.ManifestVersionKind{}, fmt.Errorf("validation operations error: %w", err)
		}
		mver.Admission.Validation = &sdkapi.ValidationCapability{
			Operations: operations,
		}
	}
	additionalSchemas := make(map[string]spec.SchemaProps)
	if len(vk.Routes) > 0 {
		mver.Routes = make(map[string]spec3.PathProps)
		for sourcePath, sourceMethodsMap := range vk.Routes {
			targetPathProps, newAdditionalSchemas, err := buildPathPropsFromMethods(sourcePath, sourceMethodsMap)
			if err != nil {
				return sdkapi.ManifestVersionKind{}, fmt.Errorf("custom routes error for path '%s': %w", sourcePath, err)
			}
			mver.Routes[sourcePath] = targetPathProps
			maps.Copy(additionalSchemas, newAdditionalSchemas)
		}
	}
	for _, schemas := range routeSchemas {
		for name, props := range additionalSchemas {
			if err := schemas.add("kind "+vk.Kind, name, spec.Schema{SchemaProps: props}); err != nil {
				return sdkapi.ManifestVersionKind{}, err
			}
		}
	}
	// Only include schemas if told to (manifestSchemas: false works around recursive types)
	if includeSchema {
		schemas := make(map[string]any)
		// Additional Schemas from custom routes
		for key, val := range additionalSchemas {
			schemas[key] = val
		}
		if vk.Health != nil && vk.Health.Endpoint && vk.Health.Details.Exists() && vk.Health.Details.IncompleteKind() != cue.TopKind {
			health, additional, err := cueSchemaToSpecSchemaProps(vk.Health.Details, "HealthCheckDetails")
			if err != nil {
				return sdkapi.ManifestVersionKind{}, fmt.Errorf("health.details for %s: %w", vk.Kind, err)
			}
			healthSchemas := map[string]any{"HealthCheckDetails": spec.Schema{SchemaProps: health}}
			for name, props := range additional {
				healthSchemas[name] = spec.Schema{SchemaProps: props}
			}
			mver.Health.Details, err = sdkapi.VersionSchemaFromMap(healthSchemas, "HealthCheckDetails")
			if err != nil {
				return sdkapi.ManifestVersionKind{}, err
			}
		}
		if err := kindOpenAPISchemas(vk, schemas); err != nil {
			return sdkapi.ManifestVersionKind{}, err
		}
		var err error
		mver.Schema, err = sdkapi.VersionSchemaFromMap(map[string]any{
			"components": map[string]any{
				"schemas": schemas,
			},
		}, vk.Kind)
		if err != nil {
			return sdkapi.ManifestVersionKind{}, fmt.Errorf("version schema error: %w", err)
		}
	}
	mver.SelectableFields = vk.SelectableFields
	mver.FixedNames = vk.FixedNames
	if vk.NamingStrategy != nil {
		mver.NamingStrategy = &sdkapi.ManifestKindNamingStrategy{Mode: vk.NamingStrategy.Mode}
		if vk.NamingStrategy.Owner != nil {
			mver.NamingStrategy.Owner = &sdkapi.ManifestKindNamingStrategyOwner{
				Owners:        slices.Clone(vk.NamingStrategy.Owner.Owners),
				AllowOrgAdmin: vk.NamingStrategy.Owner.AllowOrgAdmin,
			}
		}
	}
	mver.SearchFields = searchFieldsToManifest(vk.SearchFields)
	return mver, nil
}

// kindOpenAPISchemas adds the OpenAPI schemas of a kind's version to schemas: one for each field of
// the kind's schema other than its metadata, and one for the kind itself, which references them.
func kindOpenAPISchemas(vk codegen.VersionedKind, schemas map[string]any) error {
	// Generate openAPI schemas for each non-definition field in the schema, then combine them into one OpenAPI document for the object
	// If we attempt to generate openAPI for the entire schema, definitions will be included (and listed as required fields)
	// for the object in the resulting OpenAPI document.
	// As a hack for making sure the top-level fields include `x-kubernetes-preserve-unknown-fields: true`,
	// we also convert the whole object to OpenAPI and check for additionalProperties
	oapiBytes, err := cueToOpenAPIBytes(vk.Schema, vk.Kind)
	if err != nil {
		return err
	}
	schemaProps := simpleOpenAPIDoc[map[string]any]{}
	err = json.Unmarshal(oapiBytes, &schemaProps, jsonv1.DefaultOptionsV1())
	if err != nil {
		return err
	}
	if _, ok := schemaProps.Components.Schemas[vk.Kind]; !ok {
		return fmt.Errorf("schema for kind '%s' not found", vk.Kind)
	}
	uncastKindProps, ok := schemaProps.Components.Schemas[vk.Kind]["properties"]
	if !ok {
		return fmt.Errorf("schema for kind '%s' does not contain a 'properties' key", vk.Kind)
	}
	kindProps, ok := uncastKindProps.(map[string]any)
	if !ok {
		return fmt.Errorf("schema for kind '%s' properties is not a map", vk.Kind)
	}

	it, err := vk.Schema.Fields(cue.Optional(true))
	if err != nil {
		return err // TODO: wrap error
	}
	// Schemas from the kind schema
	props := make(map[string]any)
	for it.Next() {
		field := it.Selector().String()
		if field == keyMetadata || field == keyAPIVersion || field == keyKind { //nolint:goconst
			continue // skip metadata (and apiVersion/kind if they exist)
		}
		oapiBytes, err := cueToOpenAPIBytes(it.Value(), field)
		if err != nil {
			return err
		}
		oapiProps := simpleOpenAPIDoc[map[string]any]{}
		err = json.Unmarshal(oapiBytes, &oapiProps, jsonv1.DefaultOptionsV1())
		if err != nil {
			return err
		}
		for k, v := range oapiProps.Components.Schemas {
			if entry, ok := kindProps[k]; ok {
				p, ok := entry.(map[string]any)
				if ok && p["additionalProperties"] != nil {
					v["additionalProperties"] = p["additionalProperties"]
				}
			}
			schemas[k] = v
		}
		props[field] = map[string]any{
			"$ref": "#/components/schemas/" + field,
		}
	}
	if len(vk.SecureValues) > 0 {
		value := resource.InlineSecureValue{}
		name := value.OpenAPIModelName()
		schemas[name] = value.OpenAPIDefinition().Schema
		props["secure"] = sdkapi.SecureValuesOpenAPISchemaWithReference(vk.SecureValues, spec.MustCreateRef("#/components/schemas/"+name))
	}
	schemas[vk.Kind] = map[string]any{
		"properties": props,
		"required":   []string{keySpec},
	}
	return nil
}

func searchFieldsToManifest(fields []codegen.SearchField) []sdkapi.ManifestVersionKindSearchField {
	if len(fields) == 0 {
		return nil
	}
	out := make([]sdkapi.ManifestVersionKindSearchField, len(fields))
	for i, f := range fields {
		out[i] = sdkapi.ManifestVersionKindSearchField{
			Name:             f.Name,
			Path:             f.Path,
			Type:             f.Type,
			Array:            f.Array,
			Capabilities:     f.Capabilities,
			EmitZeroIfAbsent: f.EmitZeroIfAbsent,
			Description:      f.Description,
		}
	}
	return out
}

var validAdmissionOperations = map[codegen.KindAdmissionCapabilityOperation]sdkapi.AdmissionOperation{
	codegen.AdmissionCapabilityOperationAny:     sdkapi.AdmissionOperationAny,
	codegen.AdmissionCapabilityOperationConnect: sdkapi.AdmissionOperationConnect,
	codegen.AdmissionCapabilityOperationCreate:  sdkapi.AdmissionOperationCreate,
	codegen.AdmissionCapabilityOperationDelete:  sdkapi.AdmissionOperationDelete,
	codegen.AdmissionCapabilityOperationUpdate:  sdkapi.AdmissionOperationUpdate,
}

func sanitizeAdmissionOperations(operations []codegen.KindAdmissionCapabilityOperation) ([]sdkapi.AdmissionOperation, error) {
	sanitized := make([]sdkapi.AdmissionOperation, 0)
	for _, op := range operations {
		translated, ok := validAdmissionOperations[codegen.KindAdmissionCapabilityOperation(strings.ToUpper(string(op)))]
		if !ok {
			return nil, fmt.Errorf("invalid operation %q", op)
		}
		if translated == sdkapi.AdmissionOperationAny && len(operations) > 1 {
			return nil, errors.New("cannot use any ('*') operation alongside named operations")
		}
		sanitized = append(sanitized, translated)
	}
	return sanitized, nil
}

func toKindPermissions(kinds []codegen.GroupDefinitionKindPermission) []sdkapi.KindPermission {
	if len(kinds) == 0 {
		return nil
	}
	perms := make([]sdkapi.KindPermission, len(kinds))
	for i, p := range kinds {
		perms[i] = sdkapi.KindPermission{
			Group:    p.Group,
			Resource: p.Resource,
			Actions:  toKindPermissionActions(p.Actions),
		}
	}
	return perms
}

func toKindPermissionActions(actions []string) []sdkapi.KindPermissionAction {
	a := make([]sdkapi.KindPermissionAction, len(actions))
	for i, action := range actions {
		a[i] = sdkapi.KindPermissionAction(strings.ToLower(action))
	}
	return a
}

// customRouteExtensions returns the openAPI extensions for a custom route, which are the route's
// explicitly-declared extensions plus any extensions derived from the route's authz section.
// It returns nil if the route has no extensions.
func customRouteExtensions(route codegen.CustomRoute) spec.Extensions {
	if len(route.Extensions) == 0 && route.Authz == nil && !route.AllowMissingParent && !route.LongRunning {
		return nil
	}
	extensions := make(spec.Extensions, len(route.Extensions))
	maps.Copy(extensions, route.Extensions)
	if route.Authz != nil {
		extensions[sdkroutes.ExtensionAuthzResource] = route.Authz.Resource
		if route.Authz.Subresource != nil {
			extensions[sdkroutes.ExtensionAuthzSubresource] = *route.Authz.Subresource
		}
		if route.Authz.Verb != nil {
			extensions[sdkroutes.ExtensionAuthzVerb] = *route.Authz.Verb
		}
	}
	if route.AllowMissingParent {
		extensions[sdkroutes.ExtensionAllowMissingParent] = true
	}
	if route.LongRunning {
		extensions[sdkroutes.ExtensionLongRunning] = true
	}
	return extensions
}

func buildPathPropsFromMethods(sourcePath string, sourceMethodsMap map[string]codegen.CustomRoute) (spec3.PathProps, map[string]spec.SchemaProps, error) {
	targetPathProps := spec3.PathProps{}
	additionalSchemas := make(map[string]spec.SchemaProps)
	for sourceMethod, sourceRoute := range sourceMethodsMap {
		upperMethod := strings.ToUpper(sourceMethod)
		if !slices.Contains([]string{"GET", "POST", "PUT", "DELETE", "PATCH"}, upperMethod) {
			return spec3.PathProps{}, nil, fmt.Errorf("unhandled HTTP method '%s' defined for custom route path '%s'", sourceMethod, sourcePath)
		}

		operationID := defaultRouteName(sourceMethod, sourcePath)
		if sourceRoute.Name != "" {
			operationID = sourceRoute.Name
		}

		targetParameters, err := customRouteParameters(sourcePath, sourceRoute.Request)
		if err != nil {
			return spec3.PathProps{}, nil, fmt.Errorf("error converting parameters for %s %s: %w", sourceMethod, sourcePath, err)
		}
		targetRequestBody, additional, err := cueSchemaToRequestBody(sourceRoute.Request.Body, operationID)
		if err != nil {
			return spec3.PathProps{}, nil, fmt.Errorf("error converting body schema for %s %s: %w", sourceMethod, sourcePath, err)
		}
		maps.Copy(additionalSchemas, additional)
		var targetResponses *spec3.Responses
		if sourceRoute.ResponseKind != "" {
			// The kind's resource is a component of the version, which the response references
			targetResponses = responsesWithSchema(&spec.Schema{
				Ref: spec.MustCreateRef("#/components/schemas/" + sourceRoute.ResponseKind)})
			additional = nil
		} else {
			targetResponses, additional, err = customRouteResponseToSpec3Responses(sourceRoute.Response, sourceRoute.ResponseMetadata, operationID)
		}
		if err != nil {
			return spec3.PathProps{}, nil, fmt.Errorf("error converting response schema for %s %s: %w", sourceMethod, sourcePath, err)
		}
		maps.Copy(additionalSchemas, additional)

		targetOperation := &spec3.Operation{
			Summary:     sourceRoute.Summary,
			Description: sourceRoute.Description,
			Parameters:  targetParameters,
			RequestBody: targetRequestBody,
			Responses:   targetResponses,
			// The operation ID is what clients generated from the OpenAPI are named for. It can
			// differ from the route's name, which names the generated Go types and schemas.
			OperationId: cmp.Or(sourceRoute.OperationID, operationID),
		}
		targetOperation.Extensions = customRouteExtensions(sourceRoute)

		switch upperMethod {
		case "GET":
			targetPathProps.Get = targetOperation
		case "POST":
			targetPathProps.Post = targetOperation
		case "PUT":
			targetPathProps.Put = targetOperation
		case "DELETE":
			targetPathProps.Delete = targetOperation
		case "PATCH":
			targetPathProps.Patch = targetOperation
		default:
			// Do nothing
		}
	}
	return targetPathProps, additionalSchemas, nil
}

// customRouteParameters builds the OpenAPI parameters of a route: the path parameters, then the
// query parameters, then the header and cookie parameters, each in name order. Path, header and
// cookie parameters are as the route declares them. The query parameters are the fields of its
// query schema, which defines their types, and whether they are required, with what the route
// declares about each of them added: its description wins over the field's doc comment.
func customRouteParameters(sourcePath string, request codegen.CustomRouteRequest) ([]*spec3.Parameter, error) {
	if err := codegen.ValidateRouteParams(sourcePath, request); err != nil {
		return nil, err
	}
	declared := slices.SortedFunc(slices.Values(request.Parameters), func(a, b codegen.CustomRouteParam) int {
		return strings.Compare(a.Name, b.Name)
	})
	byLocation := map[string][]*spec3.Parameter{}
	declaredQuery := map[string]codegen.CustomRouteParam{}
	for _, p := range declared {
		if p.In == codegen.CustomRouteParamInQuery {
			declaredQuery[p.Name] = p
			continue
		}
		param, err := specParameter(p)
		if err != nil {
			return nil, err
		}
		byLocation[p.In] = append(byLocation[p.In], param)
	}

	query, err := cueSchemaToParameters(request.QuerySchema())
	if err != nil {
		return nil, fmt.Errorf("error converting query schema: %w", err)
	}
	for _, param := range query {
		if d, ok := declaredQuery[param.Name]; ok {
			if d.Description != "" {
				param.Description = d.Description
			}
			param.Deprecated = d.Deprecated
			param.Example = d.Example
		}
	}
	return slices.Concat(
		byLocation[codegen.CustomRouteParamInPath],
		query,
		byLocation[codegen.CustomRouteParamInHeader],
		byLocation[codegen.CustomRouteParamInCookie],
	), nil
}

// specParameter is a declared parameter as an OpenAPI parameter. A path parameter is always
// required, and the others are not unless they say so. A parameter is a string unless it has a schema.
func specParameter(p codegen.CustomRouteParam) (*spec3.Parameter, error) {
	param := &spec3.Parameter{}
	param.Name = p.Name
	param.In = p.In
	param.Description = p.Description
	param.Deprecated = p.Deprecated
	param.Example = p.Example
	param.Required = p.In == codegen.CustomRouteParamInPath || (p.Required != nil && *p.Required)
	param.Schema = spec.StringProperty()
	if p.Schema.Exists() {
		props, _, err := cueSchemaToSpecSchemaProps(p.Schema, "")
		if err != nil {
			return nil, fmt.Errorf("error converting the schema of %s parameter %q: %w", p.In, p.Name, err)
		}
		param.Schema = &spec.Schema{SchemaProps: props}
	}
	return param, nil
}

func cueSchemaToParameters(v cue.Value) ([]*spec3.Parameter, error) {
	if !v.Exists() {
		return nil, nil
	}
	if err := v.Err(); err != nil {
		return nil, fmt.Errorf("input CUE value for query params has error: %w", err)
	}

	schemaProps, _, err := cueSchemaToSpecSchemaProps(v, "")
	if err != nil {
		return nil, fmt.Errorf("error converting query param CUE schema to OpenAPI props: %w", err)
	}

	if schemaProps.Type == nil || !slices.Contains(schemaProps.Type, "object") || schemaProps.Properties == nil {
		return []*spec3.Parameter{}, nil
	}

	// Extract and sort property keys for deterministic order
	paramNames := make([]string, 0, len(schemaProps.Properties))
	for name := range schemaProps.Properties {
		paramNames = append(paramNames, name)
	}
	slices.Sort(paramNames)

	parameters := make([]*spec3.Parameter, 0, len(paramNames))
	// Iterate through sorted names
	for _, paramName := range paramNames {
		paramSchema := schemaProps.Properties[paramName] // Get schema using sorted name
		required := slices.Contains(schemaProps.Required, paramName)

		param := &spec3.Parameter{}
		param.Name = paramName
		param.In = "query"
		param.Description = paramSchema.Description
		param.Required = required
		param.Schema = &paramSchema
		parameters = append(parameters, param)
	}
	return parameters, nil
}

func cueSchemaToRequestBody(v cue.Value, refPrefix string) (*spec3.RequestBody, map[string]spec.SchemaProps, error) {
	if !v.Exists() {
		return nil, nil, nil
	}
	if err := v.Err(); err != nil {
		return nil, nil, fmt.Errorf("input CUE value for request body has error: %w", err)
	}

	schemaProps, additionalSchemas, err := cueSchemaToSpecSchemaProps(v, refPrefix)
	if err != nil {
		return nil, nil, fmt.Errorf("error converting request body CUE schema to OpenAPI props: %w", err)
	}

	requestBody := &spec3.RequestBody{
		Required:    len(schemaProps.Required) > 0,
		Description: schemaProps.Description,
		Content: map[string]*spec3.MediaType{
			"application/json": {
				MediaTypeProps: spec3.MediaTypeProps{
					Schema: &spec.Schema{SchemaProps: schemaProps},
				},
			},
		},
	}
	return requestBody, additionalSchemas, nil
}

func customRouteResponseToSpec3Responses(responseSchema cue.Value, metadata codegen.CustomRouteResponseMetadata, refPrefix string) (*spec3.Responses, map[string]spec.SchemaProps, error) {
	if !responseSchema.Exists() {
		return nil, nil, nil
	}
	if err := responseSchema.Err(); err != nil {
		return nil, nil, fmt.Errorf("input CUE value for response has error: %w", err)
	}
	if !metadata.TypeMeta && (metadata.ListMeta || metadata.ObjectMeta) {
		return nil, nil, errors.New("TypeMeta must be true if ObjectMeta or ListMeta is true")
	}

	schemaProps, additionalSchemas, err := cueSchemaToSpecSchemaProps(responseSchema, refPrefix)
	if err != nil {
		return nil, nil, fmt.Errorf("error converting response CUE schema to OpenAPI props: %w", err)
	}
	// An empty response schema (e.g. `response: {}`) has no properties
	if schemaProps.Properties == nil && (metadata.TypeMeta || metadata.ObjectMeta || metadata.ListMeta) {
		schemaProps.Properties = make(map[string]spec.Schema)
	}
	if metadata.TypeMeta {
		schemaProps.Properties[keyAPIVersion] = apiVersionPropSchema
		schemaProps.Properties[keyKind] = kindPropSchema
		schemaProps.Required = append(schemaProps.Required, keyAPIVersion, keyKind)
	}
	if metadata.ObjectMeta {
		if _, exists := schemaProps.Properties[keyMetadata]; exists {
			return nil, nil, errors.New("response schema already contains 'metadata' key, cannot add ObjectMeta")
		}
		schemaProps.Properties[keyMetadata] = objectMetaPropSchema
		schemaProps.Required = append(schemaProps.Required, keyMetadata)
	} else if metadata.ListMeta {
		if _, exists := schemaProps.Properties[keyMetadata]; exists {
			return nil, nil, errors.New("response schema already contains 'metadata' key, cannot add ListMeta")
		}
		schemaProps.Properties[keyMetadata] = listMetaPropSchema
		schemaProps.Required = append(schemaProps.Required, keyMetadata)
	}

	responses := responsesWithSchema(&spec.Schema{SchemaProps: schemaProps})
	return responses, additionalSchemas, nil
}

// responsesWithSchema is the responses of a route whose default response is JSON of the schema.
func responsesWithSchema(schema *spec.Schema) *spec3.Responses {
	response := spec3.Response{
		Description: "Default OK response",
		Content: map[string]*spec3.MediaType{
			"application/json": {
				MediaTypeProps: spec3.MediaTypeProps{
					Schema: schema,
				},
			},
		},
		Extensions: spec.Extensions{},
	}
	return &spec3.Responses{
		Default: &response,
	}
}

func cueSchemaToSpecSchemaProps(v cue.Value, refPrefix string) (spec.SchemaProps, map[string]spec.SchemaProps, error) {
	kindKey := "__APPSDKKIND__"
	oapiBytes, err := cueToOpenAPIBytes(v, kindKey)
	if err != nil {
		return spec.SchemaProps{}, nil, err
	}
	schemaProps := simpleOpenAPIDoc[spec.SchemaProps]{}
	err = json.Unmarshal(oapiBytes, &schemaProps, jsonv1.DefaultOptionsV1())
	if err != nil {
		return spec.SchemaProps{}, nil, err
	}
	if _, ok := schemaProps.Components.Schemas[kindKey]; !ok {
		return spec.SchemaProps{}, nil, fmt.Errorf("schema for kind '%s' not found", kindKey)
	}
	schemas := make(map[string]spec.SchemaProps)
	response := prefixReferences(schemaProps.Components.Schemas[kindKey], refPrefix, schemas)
	delete(schemaProps.Components.Schemas, kindKey)
	for k, val := range schemaProps.Components.Schemas {
		schemas[fmt.Sprintf("%s%s", refPrefix, k)] = prefixReferences(val, refPrefix, schemas)
	}
	return response, schemas, nil
}

func prefixReferences(sch spec.SchemaProps, prefix string, rootSchemas map[string]spec.SchemaProps) spec.SchemaProps {
	if sch.Ref.String() != "" {
		ref := sch.Ref.String()
		parts := strings.Split(ref, "/")
		// References to types that already exist aren't prefixed
		if _, ok := rootSchemas[parts[len(parts)-1]]; !ok {
			parts[len(parts)-1] = prefix + parts[len(parts)-1]
		}
		sch.Ref = spec.MustCreateRef(strings.Join(parts, "/"))
	}
	for key, props := range sch.Properties {
		props.SchemaProps = prefixReferences(props.SchemaProps, prefix, rootSchemas)
		sch.Properties[key] = props
	}
	if sch.AdditionalProperties != nil && sch.AdditionalProperties.Schema != nil {
		sch.AdditionalProperties.Schema.SchemaProps = prefixReferences(sch.AdditionalProperties.Schema.SchemaProps, prefix, rootSchemas)
	}
	for _, group := range [][]spec.Schema{sch.AllOf, sch.OneOf, sch.AnyOf} {
		for idx := range group {
			group[idx].SchemaProps = prefixReferences(group[idx].SchemaProps, prefix, rootSchemas)
		}
	}
	if sch.Items != nil {
		if sch.Items.Schema != nil {
			sch.Items.Schema.SchemaProps = prefixReferences(sch.Items.Schema.SchemaProps, prefix, rootSchemas)
		}
		if len(sch.Items.Schemas) > 0 {
			for idx, item := range sch.Items.Schemas {
				item.SchemaProps = prefixReferences(item.SchemaProps, prefix, rootSchemas)
				sch.Items.Schemas[idx] = item
			}
		}
	}
	return sch
}

var (
	kindPropSchema = spec.Schema{
		Description: "Kind is a string value representing the REST resource this object represents. Servers may infer this from the endpoint the client submits requests to. Cannot be updated. In CamelCase. More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#types-kinds",
		Type:        []string{"string"},
		Format:      "",
	}

	apiVersionPropSchema = spec.Schema{
		Description: "APIVersion defines the versioned schema of this representation of an object. Servers should convert recognized schemas to the latest internal value, and may reject unrecognized values. More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#resources",
		Type:        []string{"string"},
		Format:      "",
	}

	objectMetaPropSchema = spec.Schema{
		Type: []string{"object"},
		Properties: map[string]spec.Schema{
			"namespace": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"string"},
				},
			},
			"name": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"string"},
				},
			},
			"generateName": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"string"},
				},
			},
			"resourceVersion": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"string"},
				},
			},
			"generation": {
				SchemaProps: spec.SchemaProps{
					Type:   []string{"integer"},
					Format: "int64",
				},
			},
			"uid": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"string"},
				},
			},
			"selfLink": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"string"},
				},
			},
			"creationTimestamp": {
				SchemaProps: spec.SchemaProps{
					Type:   []string{"string"},
					Format: "date-time",
				},
			},
			"deletionTimestamp": {
				SchemaProps: spec.SchemaProps{
					Type:   []string{"string"},
					Format: "date-time",
				},
			},
			"deletionGracePeriodSeconds": {
				SchemaProps: spec.SchemaProps{
					Type:   []string{"integer"},
					Format: "int64",
				},
			},
			"labels": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"object"},
					AdditionalProperties: &spec.SchemaOrBool{
						Allows: true,
						Schema: &spec.Schema{
							Type: []string{"string"},
						},
					},
				},
			},
			"annotations": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"object"},
					AdditionalProperties: &spec.SchemaOrBool{
						Allows: true,
						Schema: &spec.Schema{
							Type: []string{"string"},
						},
					},
				},
			},
			"ownerReferences": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"array"},
					Items: &spec.SchemaOrArray{
						Schema: &spec.Schema{
							Type: []string{"object"},
							Properties: map[string]spec.Schema{
								keyAPIVersion: {
									SchemaProps: spec.SchemaProps{
										Type: []string{"string"},
									},
								},
								keyKind: {
									SchemaProps: spec.SchemaProps{
										Type: []string{"string"},
									},
								},
								"name": {
									SchemaProps: spec.SchemaProps{
										Type: []string{"string"},
									},
								},
								"uid": {
									SchemaProps: spec.SchemaProps{
										Type: []string{"string"},
									},
								},
								"controller": {
									SchemaProps: spec.SchemaProps{
										Type: []string{"boolean"},
									},
								},
								"blockOwnerDeletion": {
									SchemaProps: spec.SchemaProps{
										Type: []string{"boolean"},
									},
								},
							},
							Required: []string{keyAPIVersion, keyKind, "name", "uid"},
						},
					},
				},
			},
			"finalizers": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"array"},
					Items: &spec.SchemaOrArray{
						Schema: &spec.Schema{
							Type: []string{"string"},
						},
					},
				},
			},
			"managedFields": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"array"},
					Items: &spec.SchemaOrArray{
						Schema: &spec.Schema{
							Type: []string{"object"},
							Properties: map[string]spec.Schema{
								"manager": {
									SchemaProps: spec.SchemaProps{
										Type: []string{"string"},
									},
								},
								"operation": {
									SchemaProps: spec.SchemaProps{
										Type: []string{"string"},
									},
								},
								keyAPIVersion: {
									SchemaProps: spec.SchemaProps{
										Type: []string{"string"},
									},
								},
								"time": {
									SchemaProps: spec.SchemaProps{
										Type:   []string{"string"},
										Format: "date-time",
									},
								},
								"fieldsType": {
									SchemaProps: spec.SchemaProps{
										Type: []string{"string"},
									},
								},
								"fieldsV1": {
									SchemaProps: spec.SchemaProps{
										Type: []string{"object"},
									},
								},
								"subresource": {
									SchemaProps: spec.SchemaProps{
										Type: []string{"string"},
									},
								},
							},
						},
					},
				},
			},
		},
		Extensions: spec.Extensions{
			sdkapi.OpenAPIExtensionUsesKubernetesObjectMeta: true,
		},
	}

	listMetaPropSchema = spec.Schema{
		Type: []string{"object"},
		Properties: map[string]spec.Schema{
			"selfLink": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"string"},
				},
			},
			"resourceVersion": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"string"},
				},
			},
			"continue": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"string"},
				},
			},
			"remainingItemCount": {
				SchemaProps: spec.SchemaProps{
					Type: []string{"integer"},
				},
			},
		},
		Extensions: spec.Extensions{
			sdkapi.OpenAPIExtensionUsesKubernetesListMeta: true,
		},
	}
)
