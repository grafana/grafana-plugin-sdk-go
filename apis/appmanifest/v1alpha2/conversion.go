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

	sdkapi "github.com/grafana/grafana-plugin-sdk-go/v3/api"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// ToManifestData is a function which converts this specific version of the AppManifestSpec (v1alpha2)
// to the generic sdkapi.GroupDefinition type for temporary import into a sdkapi.PluginManifest.
// nolint:gocognit,funlen,gocyclo
func (s *AppManifestSpec) ToManifestData() (sdkapi.GroupDefinition, error) {
	data := sdkapi.GroupDefinition{
		AppName:        s.AppName,
		AppDisplayName: s.AppDisplayName,
		Group:          s.Group,
		Versions:       make([]sdkapi.ManifestVersion, len(s.Versions)),
	}
	if s.Embed != nil {
		data.Embed = make(map[string]sdkapi.ManifestResourceEmbed, len(s.Embed))
		for r, embed := range s.Embed {
			data.Embed[r] = sdkapi.ManifestResourceEmbed{ReembedVersion: int(embed.ReembedVersion)}
		}
	}
	// Versions
	for idx, version := range s.Versions {
		v := sdkapi.ManifestVersion{
			Name:   version.Name,
			Served: true,
			Kinds:  make([]sdkapi.ManifestVersionKind, len(version.Kinds)),
		}
		if version.Rewrite != nil {
			if version.Served != nil || len(version.Kinds) > 0 || version.Routes != nil || version.Openapi != nil {
				return sdkapi.GroupDefinition{}, fmt.Errorf("rewrite version %q must only declare name and rewrite", version.Name)
			}
			if *version.Rewrite == "" {
				return sdkapi.GroupDefinition{}, fmt.Errorf("rewrite version %q has an empty target", version.Name)
			}
			data.Versions[idx] = sdkapi.ManifestVersion{Name: version.Name, Rewrite: *version.Rewrite}
			continue
		}
		if version.Served != nil {
			v.Served = *version.Served
		}

		for kidx, kind := range version.Kinds {
			k := sdkapi.ManifestVersionKind{
				Kind:             kind.Kind,
				Plural:           kind.Kind + "s",
				Resource:         strings.ToLower(kind.Kind) + "s",
				SelectableFields: kind.SelectableFields,
				Scope:            string(kind.Scope),
			}
			if kind.UserReadable != nil {
				k.UserReadable = *kind.UserReadable
			}
			k.FolderScoped = kind.FolderScoped
			if kind.Query != nil {
				k.Query = &sdkapi.ManifestVersionKindQuery{Endpoint: kind.Query.Endpoint}
			}
			if kind.Health != nil {
				k.Health = &sdkapi.ManifestVersionKindHealth{Endpoint: kind.Health.Endpoint}
				if kind.Health.Details != nil {
					var err error
					k.Health.Details, err = sdkapi.VersionSchemaFromMap(maps.Clone(map[string]any(*kind.Health.Details)), "HealthCheckDetails")
					if err != nil {
						return sdkapi.GroupDefinition{}, fmt.Errorf("health.details for %s: %w", kind.Kind, err)
					}
				}
			}
			if kind.Storage != nil {
				k.Storage = &sdkapi.ManifestVersionKindStorage{ListKeys: kind.Storage.ListKeys}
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
			if kind.Conversion != nil {
				k.Conversion = *kind.Conversion
			}
			// Admission
			if kind.Admission != nil {
				adm := sdkapi.AdmissionCapabilities{}
				if kind.Admission.Validation != nil {
					adm.Validation = &sdkapi.ValidationCapability{
						Operations: make([]sdkapi.AdmissionOperation, len(kind.Admission.Validation.Operations)),
					}
					for oidx, op := range kind.Admission.Validation.Operations {
						adm.Validation.Operations[oidx] = sdkapi.AdmissionOperation(op) // TODO: make this case-insensitive?
					}
				}
				if kind.Admission.Mutation != nil {
					adm.Mutation = &sdkapi.MutationCapability{
						Operations: make([]sdkapi.AdmissionOperation, len(kind.Admission.Mutation.Operations)),
					}
					for oidx, op := range kind.Admission.Mutation.Operations {
						adm.Mutation.Operations[oidx] = sdkapi.AdmissionOperation(op) // TODO: make this case-insensitive?
					}
				}
				k.Admission = &adm
			}
			// PrinterColumns
			if kind.AdditionalPrinterColumns != nil {
				k.AdditionalPrinterColumns = make([]sdkapi.ManifestVersionKindAdditionalPrinterColumn, len(kind.AdditionalPrinterColumns))
				for i, col := range kind.AdditionalPrinterColumns {
					translated := sdkapi.ManifestVersionKindAdditionalPrinterColumn{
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
				entry := sdkapi.ManifestVersionKindSecureValue{Key: value.Key}
				if value.Description != nil {
					entry.Description = *value.Description
				}
				k.SecureValues = append(k.SecureValues, entry)
			}
			// SearchFields
			if len(kind.SearchFields) > 0 {
				k.SearchFields = make([]sdkapi.ManifestVersionKindSearchField, len(kind.SearchFields))
				for i, sf := range kind.SearchFields {
					translated := sdkapi.ManifestVersionKindSearchField{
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
				k.Search = &sdkapi.ManifestVersionKindSearch{
					Endpoint: kind.Search.Endpoint,
					Trash:    kind.Search.Trash,
					Hybrid:   kind.Search.Hybrid,
					Global:   kind.Search.Global,
				}
			}
			if kind.Embed != nil {
				k.Embed = &sdkapi.ManifestVersionKindEmbed{}
				if kind.Embed.Fields != nil {
					k.Embed.Fields = make([]sdkapi.ManifestVersionKindEmbedField, len(kind.Embed.Fields))
					for i, field := range kind.Embed.Fields {
						k.Embed.Fields[i].Name = field.Name
						k.Embed.Fields[i].Path = field.Path
					}
				}
			}
			if kind.Extensions != nil {
				k.Extensions = &sdkapi.ManifestVersionKindExtensions{}
				if kind.Extensions.Provisioning != nil {
					k.Extensions.Provisioning = &sdkapi.ManifestVersionKindProvisioning{Enabled: kind.Extensions.Provisioning.Enabled}
				}
				if ui := kind.Extensions.Ui; ui != nil {
					k.Extensions.UI = &sdkapi.ManifestVersionKindUI{}
					if ui.Icon != nil {
						k.Extensions.UI.Icon = *ui.Icon
					}
					if ui.Route != nil {
						k.Extensions.UI.Route = *ui.Route
					}
					if ui.CreateRoute != nil {
						k.Extensions.UI.CreateRoute = *ui.CreateRoute
					}
					if ui.Label != nil {
						k.Extensions.UI.Label = *ui.Label
					}
					if ui.LabelPlural != nil {
						k.Extensions.UI.LabelPlural = *ui.LabelPlural
					}
				}
			}
			// Schema
			if kind.Schemas != nil {
				toParse := make(map[string]any)
				maps.Copy(toParse, kind.Schemas)
				if _, ok := toParse[kind.Kind]; !ok && len(toParse) > 0 {
					return sdkapi.GroupDefinition{}, fmt.Errorf("schemas for %v must contain an entry named '%v'", kind.Kind, kind.Kind)
				}

				var err error
				k.Schema, err = sdkapi.VersionSchemaFromMap(toParse, k.Kind)
				if err != nil {
					return sdkapi.GroupDefinition{}, err
				}
			}
			// Routes
			if len(kind.Routes) > 0 {
				k.Routes = make(map[string]spec3.PathProps)
				marshaled, err := json.Marshal(kind.Routes, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkapi.GroupDefinition{}, err
				}
				err = json.Unmarshal(marshaled, &k.Routes, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkapi.GroupDefinition{}, err
				}
			}
			v.Kinds[kidx] = k
		}

		// Routes
		if version.Routes != nil {
			routes := &v.Routes //nolint:staticcheck // Routes is deprecated but still populated for existing consumers
			if len(version.Routes.Namespaced) > 0 {
				routes.Namespaced = make(map[string]spec3.PathProps)
				marshaled, err := json.Marshal(version.Routes.Namespaced, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkapi.GroupDefinition{}, err
				}
				err = json.Unmarshal(marshaled, &routes.Namespaced, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkapi.GroupDefinition{}, err
				}
			}
			if len(version.Routes.Cluster) > 0 {
				routes.Cluster = make(map[string]spec3.PathProps)
				marshaled, err := json.Marshal(version.Routes.Cluster, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkapi.GroupDefinition{}, err
				}
				err = json.Unmarshal(marshaled, &routes.Cluster, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkapi.GroupDefinition{}, err
				}
			}
			if len(version.Routes.Schemas) > 0 {
				routes.Schemas = make(map[string]spec.Schema)
				marshaled, err := json.Marshal(version.Routes.Schemas, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkapi.GroupDefinition{}, err
				}
				err = json.Unmarshal(marshaled, &routes.Schemas, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkapi.GroupDefinition{}, err
				}
			}
		}

		if version.Openapi != nil {
			raw, err := json.Marshal(version.Openapi, jsonv1.DefaultOptionsV1())
			if err != nil {
				return sdkapi.GroupDefinition{}, err
			}
			if err := json.Unmarshal(raw, &v.OpenAPI, jsonv1.DefaultOptionsV1()); err != nil {
				return sdkapi.GroupDefinition{}, err
			}
			// paths is always serialized (it is required), so normalize an empty map back to nil
			if len(v.OpenAPI.Paths) == 0 {
				v.OpenAPI.Paths = nil
			}
		}
		data.Versions[idx] = v
	}
	if s.PreferredVersion != nil {
		data.PreferredVersion = *s.PreferredVersion
	} else if len(s.Versions) > 0 {
		data.PreferredVersion = s.Versions[len(s.Versions)-1].Name
	}
	// Permissions
	if s.ExtraPermissions != nil && (s.ExtraPermissions.AccessKinds != nil || s.ExtraPermissions.DelegatedAccessKinds != nil) {
		data.ExtraPermissions = &sdkapi.Permissions{
			AccessKinds:          kindPermissionsToManifestData(s.ExtraPermissions.AccessKinds),
			DelegatedAccessKinds: kindPermissionsToManifestData(s.ExtraPermissions.DelegatedAccessKinds),
		}
	}
	// Operator Info
	if s.Operator != nil {
		data.Operator = &sdkapi.ManifestOperatorInfo{}
		if s.Operator.Url != nil {
			data.Operator.URL = *s.Operator.Url
		}
		if s.Operator.Webhooks != nil {
			webhooks := sdkapi.ManifestOperatorWebhookProperties{}
			if s.Operator.Webhooks.ConversionPath != nil {
				webhooks.ConversionPath = *s.Operator.Webhooks.ConversionPath
			}
			if s.Operator.Webhooks.ValidationPath != nil {
				webhooks.ValidationPath = *s.Operator.Webhooks.ValidationPath
			}
			if s.Operator.Webhooks.MutationPath != nil {
				webhooks.MutationPath = *s.Operator.Webhooks.MutationPath
			}
			data.Operator.Webhooks = &webhooks
		}
	}
	// Roles and RoleBindings
	if s.Roles != nil {
		data.Roles = make(map[string]sdkapi.ManifestRole)
		for k, v := range s.Roles {
			converted := sdkapi.ManifestRole{
				Title:       v.Title,
				Description: v.Description,
				Kinds:       make([]sdkapi.ManifestRoleKind, len(v.Kinds)),
				Routes:      make([]string, len(v.Routes)),
			}
			for idx, k2 := range v.Kinds {
				switch knd := k2.(type) {
				case AppManifestRoleKindWithPermissionSet:
					perms := string(knd.PermissionSet)
					converted.Kinds[idx] = sdkapi.ManifestRoleKind{
						Kind:          knd.Kind,
						PermissionSet: &perms,
					}
				case AppManifestRoleKindWithVerbs:
					verbs := make([]string, len(knd.Verbs))
					copy(verbs, knd.Verbs)
					converted.Kinds[idx] = sdkapi.ManifestRoleKind{
						Kind:  knd.Kind,
						Verbs: verbs,
					}
				case map[string]any:
					kindVal, ok := knd["kind"]
					if !ok {
						return sdkapi.GroupDefinition{}, fmt.Errorf("unable to parse roles: missing kind in role %s, kind index %d", k, idx)
					}
					kindStr, ok := kindVal.(string)
					if !ok {
						return sdkapi.GroupDefinition{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d (expected 'kind' type string, got %v)", k, idx, reflect.TypeOf(kindVal))
					}
					roleKind := sdkapi.ManifestRoleKind{
						Kind: kindStr,
					}
					if permSetVal, ok := knd["permissionSet"]; ok {
						str, ok := permSetVal.(string)
						if !ok {
							return sdkapi.GroupDefinition{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d (expected 'permissionSet' type string, got %v)", k, idx, reflect.TypeOf(permSetVal))
						}
						roleKind.PermissionSet = &str
					} else if verbVals, ok := knd["verbs"]; ok {
						verbs, ok := verbVals.([]any)
						if !ok {
							return sdkapi.GroupDefinition{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d (expected 'verbs' type []any, got %v)", k, idx, reflect.TypeOf(verbVals))
						}
						roleKind.Verbs = make([]string, len(verbs))
						for vidx, verb := range verbs {
							v, ok := verb.(string)
							if !ok {
								return sdkapi.GroupDefinition{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d, verbs index %d (expected element type 'string', got %v)", k, idx, vidx, reflect.TypeOf(verb))
							}
							roleKind.Verbs[vidx] = v
						}
					}
					converted.Kinds[idx] = roleKind
				default:
					return sdkapi.GroupDefinition{}, fmt.Errorf("unable to parse roles: invalid kind type %v for role %s, kind index %d", reflect.TypeOf(knd), k, idx)
				}
			}
			copy(converted.Routes, v.Routes)
			data.Roles[k] = converted
		}
	}
	if s.RoleBindings != nil {
		data.RoleBindings = &sdkapi.ManifestRoleBindings{
			Viewer:     s.RoleBindings.Viewer,
			Editor:     s.RoleBindings.Editor,
			Admin:      s.RoleBindings.Admin,
			Additional: s.RoleBindings.Additional,
		}
	}
	return data, data.Validate()
}

// SpecFromManifestData is a function which converts an instance of sdkapi.GroupDefinition
// to this specific version of the AppManifestSpec (v1alpha2).
// nolint:gocognit,funlen,gocyclo
func SpecFromManifestData(data sdkapi.GroupDefinition) (*AppManifestSpec, error) {
	manifestSpec := AppManifestSpec{
		AppName:        data.AppName,
		AppDisplayName: data.AppDisplayName,
		Group:          data.Group,
		Versions:       make([]AppManifestManifestVersion, 0),
	}
	if data.Embed != nil {
		manifestSpec.Embed = make(map[string]AppManifestResourceEmbed, len(data.Embed))
		for r, embed := range data.Embed {
			manifestSpec.Embed[r] = AppManifestResourceEmbed{ReembedVersion: int64(embed.ReembedVersion)}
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
		for _, kind := range version.Kinds {
			k := AppManifestManifestVersionKind{
				Kind:             kind.Kind,
				Scope:            AppManifestManifestVersionKindScope(kind.Scope),
				SelectableFields: kind.SelectableFields,
				Conversion:       &kind.Conversion,
				UserReadable:     &kind.UserReadable,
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
			if kind.Storage != nil {
				k.Storage = &AppManifestManifestVersionKindStorage{ListKeys: kind.Storage.ListKeys}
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
			if kind.Admission != nil {
				k.Admission = &AppManifestAdmissionCapabilities{}
				if kind.Admission.Mutation != nil {
					k.Admission.Mutation = &AppManifestMutationCapability{
						Operations: make([]AppManifestAdmissionOperation, len(kind.Admission.Mutation.Operations)),
					}
					for i := 0; i < len(kind.Admission.Mutation.Operations); i++ {
						k.Admission.Mutation.Operations[i] = AppManifestAdmissionOperation(kind.Admission.Mutation.Operations[i])
					}
				}
				if kind.Admission.Validation != nil {
					k.Admission.Validation = &AppManifestValidationCapability{
						Operations: make([]AppManifestAdmissionOperation, len(kind.Admission.Validation.Operations)),
					}
					for i := 0; i < len(kind.Admission.Validation.Operations); i++ {
						k.Admission.Validation.Operations[i] = AppManifestAdmissionOperation(kind.Admission.Validation.Operations[i])
					}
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
			if kind.Search != nil {
				k.Search = &AppManifestManifestVersionKindSearch{
					Endpoint: kind.Search.Endpoint,
					Trash:    kind.Search.Trash,
					Hybrid:   kind.Search.Hybrid,
					Global:   kind.Search.Global,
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
			if kind.Extensions != nil {
				k.Extensions = &AppManifestManifestVersionKindExtensions{}
				if kind.Extensions.Provisioning != nil {
					k.Extensions.Provisioning = &AppManifestManifestVersionKindProvisioning{Enabled: kind.Extensions.Provisioning.Enabled}
				}
				if ui := kind.Extensions.UI; ui != nil {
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
				k.Routes = make(map[string]any)
				for path := range kind.Routes {
					k.Routes[path] = kind.Routes[path]
				}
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
			// paths is required by the schema, so never serialize it as null
			if ver.Openapi.Paths == nil {
				ver.Openapi.Paths = map[string]any{}
			}
		}

		// Routes
		routes := version.Routes //nolint:staticcheck // Routes is deprecated but still serialized for existing manifests
		if len(routes.Namespaced) > 0 || len(routes.Cluster) > 0 || len(routes.Schemas) > 0 {
			ver.Routes = NewAppManifestManifestVersionRoutes()
			if len(routes.Namespaced) > 0 {
				ver.Routes.Namespaced = make(map[string]any)
				for path := range routes.Namespaced {
					ver.Routes.Namespaced[path] = routes.Namespaced[path]
				}
			}
			if len(routes.Cluster) > 0 {
				ver.Routes.Cluster = make(map[string]any)
				for path := range routes.Cluster {
					ver.Routes.Cluster[path] = routes.Cluster[path]
				}
			}
			if len(routes.Schemas) > 0 {
				ver.Routes.Schemas = make(map[string]any)
				for path := range routes.Schemas {
					ver.Routes.Schemas[path] = routes.Schemas[path]
				}
			}
		}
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
	// Operator Info
	if data.Operator != nil {
		manifestSpec.Operator = &AppManifestOperatorInfo{
			Url: &data.Operator.URL,
		}
		if data.Operator.Webhooks != nil {
			manifestSpec.Operator.Webhooks = &AppManifestOperatorWebhookProperties{
				ConversionPath: &data.Operator.Webhooks.ConversionPath,
				ValidationPath: &data.Operator.Webhooks.ValidationPath,
				MutationPath:   &data.Operator.Webhooks.MutationPath,
			}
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

func namingStrategyToManifestData(in *AppManifestManifestVersionKindNamingStrategy) *sdkapi.ManifestKindNamingStrategy {
	if in == nil {
		return nil
	}
	out := &sdkapi.ManifestKindNamingStrategy{Mode: in.Mode}
	if in.Owner != nil {
		out.Owner = &sdkapi.ManifestKindNamingStrategyOwner{
			Owners:        make([]resource.Owner, 0, len(in.Owner.Owners)),
			AllowOrgAdmin: in.Owner.AllowOrgAdmin != nil && *in.Owner.AllowOrgAdmin,
		}
		for _, owner := range in.Owner.Owners {
			out.Owner.Owners = append(out.Owner.Owners, resource.Owner(owner))
		}
	}
	return out
}

func namingStrategyFromManifestData(in *sdkapi.ManifestKindNamingStrategy) *AppManifestManifestVersionKindNamingStrategy {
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

// kindPermissionsToManifestData converts spec kind permissions to sdkapi.KindPermission, keeping a nil list nil.
func kindPermissionsToManifestData(in []AppManifestKindPermission) []sdkapi.KindPermission {
	if in == nil {
		return nil
	}
	out := make([]sdkapi.KindPermission, len(in))
	for idx, access := range in {
		perm := sdkapi.KindPermission{
			Group:    access.Group,
			Resource: access.Resource,
			Actions:  make([]sdkapi.KindPermissionAction, len(access.Actions)),
		}
		for aidx, action := range access.Actions {
			perm.Actions[aidx] = sdkapi.KindPermissionAction(action)
		}
		out[idx] = perm
	}
	return out
}

// kindPermissionsFromManifestData converts sdkapi.KindPermission to spec kind permissions, keeping a nil list nil.
func kindPermissionsFromManifestData(in []sdkapi.KindPermission) []AppManifestKindPermission {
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
