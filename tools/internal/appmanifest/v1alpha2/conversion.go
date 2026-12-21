package v1alpha2

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/appmanifest/internal/manifestutil"
	grouputil "github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/manifestutil"
	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// ToManifestData is a function which converts this specific version of the AppManifestSpec (v1alpha2)
// to the generic ManifestData type for temporary import into a sdkapp.PluginManifest.
// nolint:gocognit,funlen,gocyclo
func (s *AppManifestSpec) ToManifestData() (ManifestData, error) {
	data := ManifestData{
		AppName:        s.AppName,
		AppDisplayName: s.AppDisplayName,
		Group:          s.Group,
		Versions:       make([]sdkapp.VersionDefinition, len(s.Versions)),
	}
	unusedEmbed := maps.Clone(s.Embed)
	callbacks := make(map[string]bool)
	// Versions
	for idx, version := range s.Versions {
		v := sdkapp.VersionDefinition{
			Name:   version.Name,
			Served: true,
		}
		if version.Rewrite != nil {
			if version.Served != nil || len(version.Kinds) > 0 || version.Routes != nil || version.Openapi != nil {
				return ManifestData{}, fmt.Errorf("rewrite version %q must only declare name and rewrite", version.Name)
			}
			if *version.Rewrite == "" {
				return ManifestData{}, fmt.Errorf("rewrite version %q has an empty target", version.Name)
			}
			data.Versions[idx] = sdkapp.VersionDefinition{Name: version.Name, Rewrite: *version.Rewrite}
			continue
		}
		if version.Served != nil {
			v.Served = *version.Served
		}

		for _, kind := range version.Kinds {
			k := sdkapp.ResolvedKind{
				Kind:   kind.Kind,
				Plural: kind.Kind + "s", Resource: strings.ToLower(kind.Kind) + "s",
				SelectableFields: kind.SelectableFields,
			}
			if kind.Scope == "Cluster" {
				k.ClusterScoped = &sdkapp.ClusterScopedKind{UserReadable: kind.UserReadable != nil && *kind.UserReadable}
			}
			k.FolderScoped = kind.FolderScoped
			if kind.Query != nil {
				k.Query = &sdkapp.ManifestVersionKindQuery{Endpoint: kind.Query.Endpoint}
			}
			if kind.Health != nil {
				k.Health = &sdkapp.ManifestVersionKindHealth{Endpoint: kind.Health.Endpoint}
				if kind.Health.Details != nil {
					var err error
					k.Health.Details, err = sdkapp.VersionSchemaFromMap(maps.Clone(map[string]any(*kind.Health.Details)), "HealthCheckDetails")
					if err != nil {
						return ManifestData{}, fmt.Errorf("health.details for %s: %w", kind.Kind, err)
					}
				}
			}
			if kind.Storage != nil {
				k.Capabilities.Storage = &sdkapp.ManifestVersionKindStorage{ListKeys: kind.Storage.ListKeys}
			}
			k.FixedNames = slices.Clone(kind.FixedNames)
			k.NamingStrategy = namingStrategyToManifestData(kind.NamingStrategy)
			if kind.Plural != nil {
				k.Plural = capitalize(*kind.Plural)
				k.Resource = strings.ToLower(*kind.Plural)
			}
			if kind.Resource != nil {
				k.Resource = *kind.Resource
			}
			enabled := kind.Conversion != nil && *kind.Conversion
			if previous, exists := callbacks[kind.Kind]; exists && previous != enabled {
				return ManifestData{}, fmt.Errorf("kind %s conversion does not match across versions", kind.Kind)
			}
			if enabled {
				k.Hooks.Conversions = []sdkapp.ObjectConversion{{Engine: "plugin"}}
			}
			callbacks[kind.Kind] = enabled
			if a := kind.Admission; a != nil {
				pluginHook := func(ops []AppManifestAdmissionOperation) sdkapp.AdmissionHook {
					h := sdkapp.AdmissionHook{Default: &sdkapp.HookHandler{Engine: "plugin"}}
					for _, op := range ops {
						h.Operations = append(h.Operations, sdkapp.AdmissionOperation(op))
					}
					return h
				}
				if a.Validation != nil && len(a.Validation.Operations) > 0 {
					k.Hooks.Validation = []sdkapp.AdmissionHook{pluginHook(a.Validation.Operations)}
				}
				if a.Mutation != nil && len(a.Mutation.Operations) > 0 {
					k.Hooks.Mutation = new(pluginHook(a.Mutation.Operations))
				}
			}
			// PrinterColumns
			if kind.AdditionalPrinterColumns != nil {
				k.AdditionalPrinterColumns = make([]sdkapp.ManifestVersionKindAdditionalPrinterColumn, len(kind.AdditionalPrinterColumns))
				for i, col := range kind.AdditionalPrinterColumns {
					translated := sdkapp.ManifestVersionKindAdditionalPrinterColumn{
						Name:     col.Name,
						Type:     col.Type,
						JSONPath: col.JsonPath,
					}
					if col.Format != nil {
						translated.Format = *col.Format
					}
					if col.Description != nil {
						translated.Description = *col.Description
					}
					if col.Priority != nil {
						copied := *col.Priority
						translated.Priority = &copied
					}
					k.AdditionalPrinterColumns[i] = translated
				}
			}
			for _, value := range kind.Secure {
				entry := sdkapp.ManifestVersionKindSecureValue{Key: value.Key}
				if value.Description != nil {
					entry.Description = *value.Description
				}
				k.SecureValues = append(k.SecureValues, entry)
			}
			// SearchFields
			if len(kind.SearchFields) > 0 {
				k.SearchFields = make([]sdkapp.ManifestVersionKindSearchField, len(kind.SearchFields))
				for i, sf := range kind.SearchFields {
					translated := sdkapp.ManifestVersionKindSearchField{
						Name:         sf.Name,
						Type:         string(sf.Type),
						Capabilities: make([]string, len(sf.Capabilities)),
					}
					for ci, c := range sf.Capabilities {
						translated.Capabilities[ci] = string(c)
					}
					if sf.Path != nil {
						translated.Path = *sf.Path
					}
					if sf.Array != nil {
						translated.Array = *sf.Array
					}
					if sf.EmitZeroIfAbsent != nil {
						translated.EmitZeroIfAbsent = *sf.EmitZeroIfAbsent
					}
					if sf.Description != nil {
						translated.Description = *sf.Description
					}
					k.SearchFields[i] = translated
				}
			}
			// Search endpoints
			if kind.Search != nil {
				k.Capabilities.Search = &sdkapp.ManifestVersionKindSearch{
					Endpoint: kind.Search.Endpoint,
					Trash:    kind.Search.Trash,
					Hybrid:   kind.Search.Hybrid,
					Global:   kind.Search.Global,
				}
			}
			if kind.Embed != nil {
				k.Embed = &sdkapp.ManifestVersionKindEmbed{}
				if kind.Embed.Fields != nil {
					k.Embed.Fields = make([]sdkapp.ManifestVersionKindEmbedField, len(kind.Embed.Fields))
					for i, field := range kind.Embed.Fields {
						k.Embed.Fields[i].Name = field.Name
						k.Embed.Fields[i].Path = field.Path
					}
				}
			}
			if kind.Extensions != nil {
				if kind.Extensions.Provisioning != nil {
					k.Capabilities.Provisioning = &sdkapp.ManifestVersionKindProvisioning{Enabled: kind.Extensions.Provisioning.Enabled}
				}
				if ui := kind.Extensions.Ui; ui != nil {
					k.Capabilities.UI = &sdkapp.ManifestVersionKindUI{}
					if ui.Icon != nil {
						k.Capabilities.UI.Icon = *ui.Icon
					}
					if ui.Route != nil {
						k.Capabilities.UI.Route = *ui.Route
					}
					if ui.CreateRoute != nil {
						k.Capabilities.UI.CreateRoute = *ui.CreateRoute
					}
					if ui.Label != nil {
						k.Capabilities.UI.Label = *ui.Label
					}
					if ui.LabelPlural != nil {
						k.Capabilities.UI.LabelPlural = *ui.LabelPlural
					}
				}
			}
			// Schema
			if kind.Schemas != nil {
				toParse := make(map[string]any)
				maps.Copy(toParse, kind.Schemas)
				if _, ok := toParse[kind.Kind]; !ok && len(toParse) > 0 {
					return ManifestData{}, fmt.Errorf("schemas for %v must contain an entry named '%v'", kind.Kind, kind.Kind)
				}

				var err error
				k.Schema, err = sdkapp.VersionSchemaFromMap(toParse, k.Kind)
				if err != nil {
					return ManifestData{}, err
				}
			}
			// Routes
			if len(kind.Routes) > 0 {
				k.Routes = make(map[string]spec3.PathProps)
				marshaled, err := json.Marshal(kind.Routes, jsonv1.DefaultOptionsV1())
				if err != nil {
					return ManifestData{}, err
				}
				err = json.Unmarshal(marshaled, &k.Routes, jsonv1.DefaultOptionsV1())
				if err != nil {
					return ManifestData{}, err
				}
			}
			if data.Kinds == nil {
				data.Kinds = map[string]sdkapp.KindDefinition{}
			}
			if embed, ok := s.Embed[k.Resource]; ok {
				delete(unusedEmbed, k.Resource)
				k.Capabilities.Embed = &sdkapp.ManifestResourceEmbed{ReembedVersion: int(embed.ReembedVersion)}
			}
			if err := grouputil.AddVersion(data.Kinds, version.Name, k); err != nil {
				return ManifestData{}, err
			}
		}

		routes := manifestutil.LegacyRoutes{}
		if version.Routes != nil {
			if len(version.Routes.Namespaced) > 0 {
				routes.Namespaced = make(map[string]spec3.PathProps)
				marshaled, err := json.Marshal(version.Routes.Namespaced, jsonv1.DefaultOptionsV1())
				if err != nil {
					return ManifestData{}, err
				}
				err = json.Unmarshal(marshaled, &routes.Namespaced, jsonv1.DefaultOptionsV1())
				if err != nil {
					return ManifestData{}, err
				}
			}
			if len(version.Routes.Cluster) > 0 {
				routes.Cluster = make(map[string]spec3.PathProps)
				marshaled, err := json.Marshal(version.Routes.Cluster, jsonv1.DefaultOptionsV1())
				if err != nil {
					return ManifestData{}, err
				}
				err = json.Unmarshal(marshaled, &routes.Cluster, jsonv1.DefaultOptionsV1())
				if err != nil {
					return ManifestData{}, err
				}
			}
			if len(version.Routes.Schemas) > 0 {
				routes.Schemas = make(map[string]spec.Schema)
				marshaled, err := json.Marshal(version.Routes.Schemas, jsonv1.DefaultOptionsV1())
				if err != nil {
					return ManifestData{}, err
				}
				err = json.Unmarshal(marshaled, &routes.Schemas, jsonv1.DefaultOptionsV1())
				if err != nil {
					return ManifestData{}, err
				}
			}
		}

		if version.Openapi != nil {
			raw, err := json.Marshal(version.Openapi, jsonv1.DefaultOptionsV1())
			if err != nil {
				return ManifestData{}, err
			}
			if err := json.Unmarshal(raw, &v.OpenAPI, jsonv1.DefaultOptionsV1()); err != nil {
				return ManifestData{}, err
			}
			// paths is always serialized (it is required), so normalize an empty map back to nil
			if len(v.OpenAPI.Paths) == 0 {
				v.OpenAPI.Paths = nil
			}
		}
		if version.Openapi != nil {
			manifestutil.PreserveOperationExtensions(v.OpenAPI.Paths, version.Openapi.Paths)
		}
		if version.Routes != nil {
			manifestutil.PreserveOperationExtensions(routes.Namespaced, version.Routes.Namespaced)
			manifestutil.PreserveOperationExtensions(routes.Cluster, version.Routes.Cluster)
		}
		for _, kind := range version.Kinds {
			manifestutil.PreserveOperationExtensions(data.Kinds[kind.Kind].Versions[version.Name].Routes, kind.Routes)
		}
		manifestutil.NormalizeLegacyRoutes(&v, routes, data.Kinds)
		data.Versions[idx] = v
	}
	if len(unusedEmbed) > 0 {
		return ManifestData{}, fmt.Errorf("embed configuration references unknown resource %q", slices.Sorted(maps.Keys(unusedEmbed))[0])
	}
	if s.PreferredVersion != nil {
		data.PreferredVersion = *s.PreferredVersion
	} else {
		// Preserve the legacy last-version default, but aliases cannot be preferred.
		for _, version := range s.Versions {
			if version.Rewrite == nil {
				data.PreferredVersion = version.Name
			}
		}
	}
	// Permissions
	if s.ExtraPermissions != nil && (s.ExtraPermissions.AccessKinds != nil || s.ExtraPermissions.DelegatedAccessKinds != nil) {
		data.ExtraPermissions = &Permissions{
			AccessKinds:          kindPermissionsToManifestData(s.ExtraPermissions.AccessKinds),
			DelegatedAccessKinds: kindPermissionsToManifestData(s.ExtraPermissions.DelegatedAccessKinds),
		}
	}
	// Roles and RoleBindings
	if s.Roles != nil {
		data.Roles = make(map[string]ManifestRole)
		for k, v := range s.Roles {
			converted := ManifestRole{
				Title:       v.Title,
				Description: v.Description,
				Kinds:       make([]ManifestRoleKind, len(v.Kinds)),
				Routes:      make([]string, len(v.Routes)),
			}
			for idx, k2 := range v.Kinds {
				switch knd := k2.(type) {
				case AppManifestRoleKindWithPermissionSet:
					perms := string(knd.PermissionSet)
					converted.Kinds[idx] = ManifestRoleKind{
						Kind:          knd.Kind,
						PermissionSet: &perms,
					}
				case AppManifestRoleKindWithVerbs:
					verbs := make([]string, len(knd.Verbs))
					copy(verbs, knd.Verbs)
					converted.Kinds[idx] = ManifestRoleKind{
						Kind:  knd.Kind,
						Verbs: verbs,
					}
				case map[string]any:
					kindVal, ok := knd["kind"]
					if !ok {
						return ManifestData{}, fmt.Errorf("unable to parse roles: missing kind in role %s, kind index %d", k, idx)
					}
					kindStr, ok := kindVal.(string)
					if !ok {
						return ManifestData{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d (expected 'kind' type string, got %v)", k, idx, reflect.TypeOf(kindVal))
					}
					roleKind := ManifestRoleKind{
						Kind: kindStr,
					}
					if permSetVal, ok := knd["permissionSet"]; ok {
						str, ok := permSetVal.(string)
						if !ok {
							return ManifestData{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d (expected 'permissionSet' type string, got %v)", k, idx, reflect.TypeOf(permSetVal))
						}
						roleKind.PermissionSet = &str
					} else if verbVals, ok := knd["verbs"]; ok {
						verbs, ok := verbVals.([]any)
						if !ok {
							return ManifestData{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d (expected 'verbs' type []any, got %v)", k, idx, reflect.TypeOf(verbVals))
						}
						roleKind.Verbs = make([]string, len(verbs))
						for vidx, verb := range verbs {
							v, ok := verb.(string)
							if !ok {
								return ManifestData{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d, verbs index %d (expected element type 'string', got %v)", k, idx, vidx, reflect.TypeOf(verb))
							}
							roleKind.Verbs[vidx] = v
						}
					}
					converted.Kinds[idx] = roleKind
				default:
					return ManifestData{}, fmt.Errorf("unable to parse roles: invalid kind type %v for role %s, kind index %d", reflect.TypeOf(knd), k, idx)
				}
			}
			copy(converted.Routes, v.Routes)
			data.Roles[k] = converted
		}
	}
	if s.RoleBindings != nil {
		data.RoleBindings = &RoleBindings{
			Viewer:     s.RoleBindings.Viewer,
			Editor:     s.RoleBindings.Editor,
			Admin:      s.RoleBindings.Admin,
			Additional: s.RoleBindings.Additional,
		}
	}
	return data, data.Validate()
}

// SpecFromManifestData is a function which converts an instance of ManifestData
// to this specific version of the AppManifestSpec (v1alpha2).
// nolint:gocognit,funlen,gocyclo
func SpecFromManifestData(data ManifestData) (*AppManifestSpec, error) {
	// Legacy AppManifest can express only a kind-wide plugin callback.
	callbacks := make(map[string]bool)
	for name, kind := range data.Kinds {
		h := kind.Hooks
		legacy := func(a sdkapp.AdmissionHook) bool {
			return a.Default != nil && a.Default.Engine == "plugin" && len(a.Versions) == 0
		}
		if h.Mutation != nil && !legacy(*h.Mutation) || len(h.Validation) > 1 || len(h.Validation) == 1 && !legacy(h.Validation[0]) {
			return nil, fmt.Errorf("legacy AppManifest cannot represent %s admission hooks", name)
		}
		for _, r := range kind.Hooks.Conversions {
			if r.Engine == "plugin" && r.Source == "" && r.Target == "" {
				callbacks[name] = true
			}
		}
		if len(kind.Hooks.Conversions) > 0 && !callbacks[name] {
			return nil, fmt.Errorf("legacy AppManifest cannot represent %s conversion without a plugin default", name)
		}
	}
	manifestSpec := AppManifestSpec{
		AppName:        data.AppName,
		AppDisplayName: data.AppDisplayName,
		Group:          data.Group,
		Versions:       make([]AppManifestManifestVersion, 0),
	}
	for _, kind := range data.Kinds {
		if embed := kind.Capabilities.Embed; embed != nil {
			if manifestSpec.Embed == nil {
				manifestSpec.Embed = make(map[string]AppManifestResourceEmbed)
			}
			manifestSpec.Embed[kind.Resource] = AppManifestResourceEmbed{ReembedVersion: int64(embed.ReembedVersion)}
		}
	}
	if data.PreferredVersion != "" {
		manifestSpec.PreferredVersion = &data.PreferredVersion
	}
	// Versions
	for _, version := range data.Versions {
		if version.Rewrite != "" {
			manifestSpec.Versions = append(manifestSpec.Versions, AppManifestManifestVersion{Name: version.Name, Rewrite: &version.Rewrite})
			continue
		}
		ver := AppManifestManifestVersion{
			Name:   version.Name,
			Served: &version.Served,
			Kinds:  make([]AppManifestManifestVersionKind, 0),
		}
		for _, kind := range data.GroupDefinition().ResolveKinds(version) {
			scope := "Namespaced"
			var userReadable *bool
			if kind.ClusterScoped != nil {
				scope = "Cluster"
				userReadable = &kind.ClusterScoped.UserReadable
			}
			k := AppManifestManifestVersionKind{
				Kind:             kind.Kind,
				Scope:            AppManifestManifestVersionKindScope(scope),
				SelectableFields: kind.SelectableFields,
				Conversion:       new(callbacks[kind.Kind]),
				UserReadable:     userReadable,
				FolderScoped:     kind.FolderScoped,
			}
			if kind.Query != nil {
				endpoint := kind.Query.Endpoint
				if endpoint == nil {
					endpoint = new(true)
				}
				k.Query = &AppManifestManifestVersionKindQuery{Endpoint: endpoint}
			}
			if kind.Health != nil {
				endpoint := kind.Health.Endpoint
				if endpoint == nil {
					endpoint = new(true)
				}
				k.Health = &AppManifestManifestVersionKindHealth{Endpoint: endpoint}
				if kind.Health.Details != nil {
					details := AppManifestManifestVersionKindSchema(kind.Health.Details.AsOpenAPI3SchemasMap())
					k.Health.Details = &details
				}
			}
			if kind.Capabilities.Storage != nil {
				k.Storage = &AppManifestManifestVersionKindStorage{ListKeys: kind.Capabilities.Storage.ListKeys}
			}
			k.FixedNames = slices.Clone(kind.FixedNames)
			k.NamingStrategy = namingStrategyFromManifestData(kind.NamingStrategy)
			if kind.Schema != nil {
				k.Schemas = kind.Schema.AsOpenAPI3SchemasMap()
			}
			if kind.Plural != "" {
				k.Plural = &kind.Plural
			}
			if kind.Resource != "" {
				k.Resource = &kind.Resource
			}
			if h := kind.Hooks; h.Mutation != nil || len(h.Validation) > 0 {
				k.Admission = &AppManifestAdmissionCapabilities{}
				operations := func(h sdkapp.AdmissionHook) []AppManifestAdmissionOperation {
					var ops []AppManifestAdmissionOperation
					for _, op := range h.Operations {
						ops = append(ops, AppManifestAdmissionOperation(op))
					}
					return ops
				}
				if h.Mutation != nil {
					k.Admission.Mutation = &AppManifestMutationCapability{Operations: operations(*h.Mutation)}
				}
				if len(h.Validation) > 0 {
					k.Admission.Validation = &AppManifestValidationCapability{Operations: operations(h.Validation[0])}
				}
			}
			if len(kind.AdditionalPrinterColumns) > 0 {
				k.AdditionalPrinterColumns = make([]AppManifestAdditionalPrinterColumns, len(kind.AdditionalPrinterColumns))
				for i := 0; i < len(kind.AdditionalPrinterColumns); i++ {
					k.AdditionalPrinterColumns[i] = AppManifestAdditionalPrinterColumns{
						Name:        kind.AdditionalPrinterColumns[i].Name,
						Type:        kind.AdditionalPrinterColumns[i].Type,
						Format:      &kind.AdditionalPrinterColumns[i].Format,
						Description: &kind.AdditionalPrinterColumns[i].Description,
						Priority:    kind.AdditionalPrinterColumns[i].Priority,
						JsonPath:    kind.AdditionalPrinterColumns[i].JSONPath,
					}
				}
			}
			for _, value := range kind.SecureValues {
				entry := AppManifestSecureValue{Key: value.Key}
				if value.Description != "" {
					description := value.Description
					entry.Description = &description
				}
				k.Secure = append(k.Secure, entry)
			}
			if len(kind.SearchFields) > 0 {
				k.SearchFields = make([]AppManifestSearchField, len(kind.SearchFields))
				for i, sf := range kind.SearchFields {
					translated := AppManifestSearchField{
						Name:         sf.Name,
						Type:         AppManifestSearchFieldType(sf.Type),
						Capabilities: make([]AppManifestSearchFieldCapabilities, len(sf.Capabilities)),
					}
					for ci, c := range sf.Capabilities {
						translated.Capabilities[ci] = AppManifestSearchFieldCapabilities(c)
					}
					if sf.Path != "" {
						translated.Path = &sf.Path
					}
					if sf.Array {
						translated.Array = &sf.Array
					}
					if sf.EmitZeroIfAbsent {
						translated.EmitZeroIfAbsent = &sf.EmitZeroIfAbsent
					}
					if sf.Description != "" {
						translated.Description = &sf.Description
					}
					k.SearchFields[i] = translated
				}
			}
			if kind.Capabilities.Search != nil {
				k.Search = &AppManifestManifestVersionKindSearch{
					Endpoint: kind.Capabilities.Search.Endpoint,
					Trash:    kind.Capabilities.Search.Trash,
					Hybrid:   kind.Capabilities.Search.Hybrid,
					Global:   kind.Capabilities.Search.Global,
				}
			}
			if kind.Embed != nil {
				k.Embed = NewAppManifestManifestVersionKindEmbed()
				if kind.Embed.Fields != nil {
					k.Embed.Fields = make([]AppManifestManifestVersionKindEmbedField, len(kind.Embed.Fields))
					for i, field := range kind.Embed.Fields {
						k.Embed.Fields[i].Name = field.Name
						k.Embed.Fields[i].Path = field.Path
					}
				}
			}
			if kind.Capabilities.Provisioning != nil || kind.Capabilities.UI != nil {
				k.Extensions = &AppManifestManifestVersionKindExtensions{}
				if kind.Capabilities.Provisioning != nil {
					k.Extensions.Provisioning = &AppManifestManifestVersionKindProvisioning{Enabled: kind.Capabilities.Provisioning.Enabled}
				}
				if ui := kind.Capabilities.UI; ui != nil {
					k.Extensions.Ui = &AppManifestManifestVersionKindUI{}
					if ui.Icon != "" {
						k.Extensions.Ui.Icon = &ui.Icon
					}
					if ui.Route != "" {
						k.Extensions.Ui.Route = &ui.Route
					}
					if ui.CreateRoute != "" {
						k.Extensions.Ui.CreateRoute = &ui.CreateRoute
					}
					if ui.Label != "" {
						k.Extensions.Ui.Label = &ui.Label
					}
					if ui.LabelPlural != "" {
						k.Extensions.Ui.LabelPlural = &ui.LabelPlural
					}
				}
			}
			// Routes
			if kind.Routes != nil {
				routes, err := manifestutil.PathsToMap(kind.Routes)
				if err != nil {
					return nil, err
				}
				k.Routes = routes
			}
			ver.Kinds = append(ver.Kinds, k)
		}
		if !version.OpenAPI.IsZero() {
			raw, err := json.Marshal(version.OpenAPI, jsonv1.DefaultOptionsV1())
			if err != nil {
				return nil, err
			}
			// Preserve large integers instead of rounding them through float64.
			if err := json.Unmarshal(raw, &ver.Openapi, jsonv1.DefaultOptionsV1(),

				json.WithUnmarshalers(json.UnmarshalFromFunc(func(dec *jsontext.Decoder, value *any) error {
					if dec.PeekKind() != '0' {
						return errors.ErrUnsupported
					}
					raw, err := dec.ReadValue()
					if err == nil {
						*value = jsonv1.Number(raw)
					}
					return err
				}))); err != nil {
				return nil, err
			}
			manifestutil.RestoreOperationExtensions(ver.Openapi.Paths, version.OpenAPI.Paths)
			// paths is required by the schema, so never serialize it as null
			if ver.Openapi.Paths == nil {
				ver.Openapi.Paths = map[string]any{}
			}
		}

		// Routes
		manifestSpec.Versions = append(manifestSpec.Versions, ver)
	}
	// Permissions
	if data.ExtraPermissions != nil && (data.ExtraPermissions.AccessKinds != nil || data.ExtraPermissions.DelegatedAccessKinds != nil) {
		manifestSpec.ExtraPermissions = &AppManifestV1alpha2SpecExtraPermissions{
			// accessKinds is required in the spec, so it is never null.
			AccessKinds:          kindPermissionsFromManifestData(data.ExtraPermissions.AccessKinds),
			DelegatedAccessKinds: kindPermissionsFromManifestData(data.ExtraPermissions.DelegatedAccessKinds),
		}
		if manifestSpec.ExtraPermissions.AccessKinds == nil {
			manifestSpec.ExtraPermissions.AccessKinds = []AppManifestKindPermission{}
		}
	}
	// Roles and RoleBindings
	if data.Roles != nil {
		manifestSpec.Roles = make(map[string]AppManifestRole)
		for k, v := range data.Roles {
			converted := AppManifestRole{
				Title:       v.Title,
				Description: v.Description,
				Kinds:       make([]AppManifestRoleKind, len(v.Kinds)),
				Routes:      make([]string, len(v.Routes)),
			}
			for idx, knd := range v.Kinds {
				if knd.PermissionSet != nil {
					converted.Kinds[idx] = AppManifestRoleKindWithPermissionSet{
						Kind:          knd.Kind,
						PermissionSet: AppManifestRoleKindWithPermissionSetPermissionSet(*knd.PermissionSet),
					}
					continue
				}
				verbs := make([]string, len(knd.Verbs))
				copy(verbs, knd.Verbs)
				converted.Kinds[idx] = AppManifestRoleKindWithVerbs{
					Kind:  knd.Kind,
					Verbs: verbs,
				}
			}
			copy(converted.Routes, v.Routes)
			manifestSpec.Roles[k] = converted
		}
	}
	if data.RoleBindings != nil {
		manifestSpec.RoleBindings = &AppManifestV1alpha2SpecRoleBindings{
			Viewer:     data.RoleBindings.Viewer,
			Editor:     data.RoleBindings.Editor,
			Admin:      data.RoleBindings.Admin,
			Additional: data.RoleBindings.Additional,
		}
	}

	return &manifestSpec, nil
}

// capitalize upper-cases the first letter of s, as Plural is the capitalized form of the resource name
func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func namingStrategyToManifestData(in *AppManifestManifestVersionKindNamingStrategy) *sdkapp.ManifestKindNamingStrategy {
	if in == nil {
		return nil
	}
	out := &sdkapp.ManifestKindNamingStrategy{Mode: in.Mode}
	if in.Owner != nil {
		out.Owner = &sdkapp.ManifestKindNamingStrategyOwner{
			Owners:        make([]resource.Owner, 0, len(in.Owner.Owners)),
			AllowOrgAdmin: in.Owner.AllowOrgAdmin != nil && *in.Owner.AllowOrgAdmin,
		}
		for _, owner := range in.Owner.Owners {
			out.Owner.Owners = append(out.Owner.Owners, resource.Owner(owner))
		}
	}
	return out
}

func namingStrategyFromManifestData(in *sdkapp.ManifestKindNamingStrategy) *AppManifestManifestVersionKindNamingStrategy {
	if in == nil {
		return nil
	}
	out := &AppManifestManifestVersionKindNamingStrategy{Mode: in.Mode}
	if in.Owner != nil {
		out.Owner = &AppManifestManifestVersionKindNamingStrategyOwner{
			Owners: make([]AppManifestManifestVersionKindNamingStrategyOwnerOwners, 0, len(in.Owner.Owners)),
		}
		for _, owner := range in.Owner.Owners {
			out.Owner.Owners = append(out.Owner.Owners, AppManifestManifestVersionKindNamingStrategyOwnerOwners(owner))
		}
		if in.Owner.AllowOrgAdmin {
			out.Owner.AllowOrgAdmin = new(true)
		}
	}
	return out
}

// kindPermissionsToManifestData converts spec kind permissions to sdkapp.KindPermission, keeping a nil list nil.
func kindPermissionsToManifestData(in []AppManifestKindPermission) []sdkapp.KindPermission {
	if in == nil {
		return nil
	}
	out := make([]sdkapp.KindPermission, len(in))
	for idx, access := range in {
		perm := sdkapp.KindPermission{
			Group:    access.Group,
			Resource: access.Resource,
			Actions:  make([]sdkapp.KindPermissionAction, len(access.Actions)),
		}
		for aidx, action := range access.Actions {
			perm.Actions[aidx] = sdkapp.KindPermissionAction(action)
		}
		out[idx] = perm
	}
	return out
}

// kindPermissionsFromManifestData converts sdkapp.KindPermission to spec kind permissions, keeping a nil list nil.
func kindPermissionsFromManifestData(in []sdkapp.KindPermission) []AppManifestKindPermission {
	if in == nil {
		return nil
	}
	out := make([]AppManifestKindPermission, len(in))
	for idx, access := range in {
		perm := AppManifestKindPermission{
			Group:    access.Group,
			Resource: access.Resource,
			Actions:  make([]string, len(access.Actions)),
		}
		for aidx, action := range access.Actions {
			perm.Actions[aidx] = string(action)
		}
		out[idx] = perm
	}
	return out
}
