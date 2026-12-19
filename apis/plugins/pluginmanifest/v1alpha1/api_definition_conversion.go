package v1alpha1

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

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// ToAPIDefinition is a function which converts this specific version of the APIDefinitionSpec (v1alpha1)
// to the generic app.APIDefinition type for use inside a plugin.Manifest.
// nolint:gocognit,funlen,gocyclo
func (s *APIDefinitionSpec) ToAPIDefinition() (app.APIDefinition, error) {
	data := app.APIDefinition{
		AppName:        s.AppName,
		AppDisplayName: s.AppDisplayName,
		Group:          s.Group,
		Versions:       make([]app.ManifestVersion, len(s.Versions)),
	}
	if s.Embed != nil {
		data.Embed = make(map[string]app.ManifestResourceEmbed, len(s.Embed))
		for r, embed := range s.Embed {
			data.Embed[r] = app.ManifestResourceEmbed{ReembedVersion: int(embed.ReembedVersion)}
		}
	}
	// Versions
	for idx, version := range s.Versions {
		v := app.ManifestVersion{
			Name:   version.Name,
			Served: true,
			Kinds:  make([]app.ManifestVersionKind, len(version.Kinds)),
		}
		if version.Rewrite != nil {
			if version.Served != nil || len(version.Kinds) > 0 || version.Routes != nil || version.Openapi != nil {
				return app.APIDefinition{}, fmt.Errorf("rewrite version %q must only declare name and rewrite", version.Name)
			}
			if *version.Rewrite == "" {
				return app.APIDefinition{}, fmt.Errorf("rewrite version %q has an empty target", version.Name)
			}
			data.Versions[idx] = app.ManifestVersion{Name: version.Name, Rewrite: *version.Rewrite}
			continue
		}
		if version.Served != nil {
			v.Served = *version.Served
		}

		for kidx, kind := range version.Kinds {
			k := app.ManifestVersionKind{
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
				k.Query = &app.ManifestVersionKindQuery{Endpoint: kind.Query.Endpoint}
			}
			if kind.Health != nil {
				k.Health = &app.ManifestVersionKindHealth{Endpoint: kind.Health.Endpoint}
				if kind.Health.Details != nil {
					var err error
					k.Health.Details, err = app.VersionSchemaFromMap(maps.Clone(map[string]any(*kind.Health.Details)), "HealthCheckDetails")
					if err != nil {
						return app.APIDefinition{}, fmt.Errorf("health.details for %s: %w", kind.Kind, err)
					}
				}
			}
			if kind.Storage != nil {
				k.Storage = &app.ManifestVersionKindStorage{ListKeys: kind.Storage.ListKeys}
			}
			k.FixedNames = slices.Clone(kind.FixedNames)
			k.NamingStrategy = namingStrategyToAPIDefinition(kind.NamingStrategy)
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
				adm := app.AdmissionCapabilities{}
				if kind.Admission.Validation != nil {
					adm.Validation = &app.ValidationCapability{
						Operations: make([]app.AdmissionOperation, len(kind.Admission.Validation.Operations)),
					}
					for oidx, op := range kind.Admission.Validation.Operations {
						adm.Validation.Operations[oidx] = app.AdmissionOperation(op) // TODO: make this case-insensitive?
					}
				}
				if kind.Admission.Mutation != nil {
					adm.Mutation = &app.MutationCapability{
						Operations: make([]app.AdmissionOperation, len(kind.Admission.Mutation.Operations)),
					}
					for oidx, op := range kind.Admission.Mutation.Operations {
						adm.Mutation.Operations[oidx] = app.AdmissionOperation(op) // TODO: make this case-insensitive?
					}
				}
				k.Admission = &adm
			}
			// PrinterColumns
			if kind.AdditionalPrinterColumns != nil {
				k.AdditionalPrinterColumns = make([]app.ManifestVersionKindAdditionalPrinterColumn, len(kind.AdditionalPrinterColumns))
				for i, col := range kind.AdditionalPrinterColumns {
					translated := app.ManifestVersionKindAdditionalPrinterColumn{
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
				entry := app.ManifestVersionKindSecureValue{Key: value.Key}
				if value.Description != nil {
					entry.Description = *value.Description
				}
				k.SecureValues = append(k.SecureValues, entry)
			}
			// SearchFields
			if len(kind.SearchFields) > 0 {
				k.SearchFields = make([]app.ManifestVersionKindSearchField, len(kind.SearchFields))
				for i, sf := range kind.SearchFields {
					translated := app.ManifestVersionKindSearchField{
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
				k.Search = &app.ManifestVersionKindSearch{
					Endpoint: kind.Search.Endpoint,
					Trash:    kind.Search.Trash,
					Hybrid:   kind.Search.Hybrid,
					Global:   kind.Search.Global,
				}
			}
			if kind.Embed != nil {
				k.Embed = &app.ManifestVersionKindEmbed{}
				if kind.Embed.Fields != nil {
					k.Embed.Fields = make([]app.ManifestVersionKindEmbedField, len(kind.Embed.Fields))
					for i, field := range kind.Embed.Fields {
						k.Embed.Fields[i].Name = field.Name
						k.Embed.Fields[i].Path = field.Path
					}
				}
			}
			if kind.Extensions != nil {
				k.Extensions = &app.ManifestVersionKindExtensions{}
				if kind.Extensions.Provisioning != nil {
					k.Extensions.Provisioning = &app.ManifestVersionKindProvisioning{Enabled: kind.Extensions.Provisioning.Enabled}
				}
				if ui := kind.Extensions.Ui; ui != nil {
					k.Extensions.UI = &app.ManifestVersionKindUI{}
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
					return app.APIDefinition{}, fmt.Errorf("schemas for %v must contain an entry named '%v'", kind.Kind, kind.Kind)
				}

				var err error
				k.Schema, err = app.VersionSchemaFromMap(toParse, k.Kind)
				if err != nil {
					return app.APIDefinition{}, err
				}
			}
			// Routes
			if len(kind.Routes) > 0 {
				k.Routes = make(map[string]spec3.PathProps)
				marshaled, err := json.Marshal(kind.Routes, jsonv1.DefaultOptionsV1())
				if err != nil {
					return app.APIDefinition{}, err
				}
				err = json.Unmarshal(marshaled, &k.Routes, jsonv1.DefaultOptionsV1())
				if err != nil {
					return app.APIDefinition{}, err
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
					return app.APIDefinition{}, err
				}
				err = json.Unmarshal(marshaled, &routes.Namespaced, jsonv1.DefaultOptionsV1())
				if err != nil {
					return app.APIDefinition{}, err
				}
			}
			if len(version.Routes.Cluster) > 0 {
				routes.Cluster = make(map[string]spec3.PathProps)
				marshaled, err := json.Marshal(version.Routes.Cluster, jsonv1.DefaultOptionsV1())
				if err != nil {
					return app.APIDefinition{}, err
				}
				err = json.Unmarshal(marshaled, &routes.Cluster, jsonv1.DefaultOptionsV1())
				if err != nil {
					return app.APIDefinition{}, err
				}
			}
			if len(version.Routes.Schemas) > 0 {
				routes.Schemas = make(map[string]spec.Schema)
				marshaled, err := json.Marshal(version.Routes.Schemas, jsonv1.DefaultOptionsV1())
				if err != nil {
					return app.APIDefinition{}, err
				}
				err = json.Unmarshal(marshaled, &routes.Schemas, jsonv1.DefaultOptionsV1())
				if err != nil {
					return app.APIDefinition{}, err
				}
			}
		}

		if version.Openapi != nil {
			raw, err := json.Marshal(version.Openapi, jsonv1.DefaultOptionsV1())
			if err != nil {
				return app.APIDefinition{}, err
			}
			if err := json.Unmarshal(raw, &v.OpenAPI, jsonv1.DefaultOptionsV1()); err != nil {
				return app.APIDefinition{}, err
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
		data.ExtraPermissions = &app.Permissions{
			AccessKinds:          kindPermissionsToAPIDefinition(s.ExtraPermissions.AccessKinds),
			DelegatedAccessKinds: kindPermissionsToAPIDefinition(s.ExtraPermissions.DelegatedAccessKinds),
		}
	}
	// Operator Info
	if s.Operator != nil {
		data.Operator = &app.ManifestOperatorInfo{}
		if s.Operator.Url != nil {
			data.Operator.URL = *s.Operator.Url
		}
		if s.Operator.Webhooks != nil {
			webhooks := app.ManifestOperatorWebhookProperties{}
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
		data.Roles = make(map[string]app.ManifestRole)
		for k, v := range s.Roles {
			converted := app.ManifestRole{
				Title:       v.Title,
				Description: v.Description,
				Kinds:       make([]app.ManifestRoleKind, len(v.Kinds)),
				Routes:      make([]string, len(v.Routes)),
			}
			for idx, k2 := range v.Kinds {
				switch knd := k2.(type) {
				case APIDefinitionRoleKindWithPermissionSet:
					perms := string(knd.PermissionSet)
					converted.Kinds[idx] = app.ManifestRoleKind{
						Kind:          knd.Kind,
						PermissionSet: &perms,
					}
				case APIDefinitionRoleKindWithVerbs:
					verbs := make([]string, len(knd.Verbs))
					copy(verbs, knd.Verbs)
					converted.Kinds[idx] = app.ManifestRoleKind{
						Kind:  knd.Kind,
						Verbs: verbs,
					}
				case map[string]any:
					kindVal, ok := knd["kind"]
					if !ok {
						return app.APIDefinition{}, fmt.Errorf("unable to parse roles: missing kind in role %s, kind index %d", k, idx)
					}
					kindStr, ok := kindVal.(string)
					if !ok {
						return app.APIDefinition{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d (expected 'kind' type string, got %v)", k, idx, reflect.TypeOf(kindVal))
					}
					roleKind := app.ManifestRoleKind{
						Kind: kindStr,
					}
					if permSetVal, ok := knd["permissionSet"]; ok {
						str, ok := permSetVal.(string)
						if !ok {
							return app.APIDefinition{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d (expected 'permissionSet' type string, got %v)", k, idx, reflect.TypeOf(permSetVal))
						}
						roleKind.PermissionSet = &str
					} else if verbVals, ok := knd["verbs"]; ok {
						verbs, ok := verbVals.([]any)
						if !ok {
							return app.APIDefinition{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d (expected 'verbs' type []any, got %v)", k, idx, reflect.TypeOf(verbVals))
						}
						roleKind.Verbs = make([]string, len(verbs))
						for vidx, verb := range verbs {
							v, ok := verb.(string)
							if !ok {
								return app.APIDefinition{}, fmt.Errorf("unable to parse roles: invalid kind in role %s, kind index %d, verbs index %d (expected element type 'string', got %v)", k, idx, vidx, reflect.TypeOf(verb))
							}
							roleKind.Verbs[vidx] = v
						}
					}
					converted.Kinds[idx] = roleKind
				default:
					return app.APIDefinition{}, fmt.Errorf("unable to parse roles: invalid kind type %v for role %s, kind index %d", reflect.TypeOf(knd), k, idx)
				}
			}
			copy(converted.Routes, v.Routes)
			data.Roles[k] = converted
		}
	}
	if s.RoleBindings != nil {
		data.RoleBindings = &app.ManifestRoleBindings{
			Viewer:     s.RoleBindings.Viewer,
			Editor:     s.RoleBindings.Editor,
			Admin:      s.RoleBindings.Admin,
			Additional: s.RoleBindings.Additional,
		}
	}
	return data, data.Validate()
}

// SpecFromAPIDefinition is a function which converts an instance of app.APIDefinition
// to this specific version of the APIDefinitionSpec (v1alpha1).
// nolint:gocognit,funlen,gocyclo
func SpecFromAPIDefinition(data app.APIDefinition) (*APIDefinitionSpec, error) {
	manifestSpec := APIDefinitionSpec{
		AppName:        data.AppName,
		AppDisplayName: data.AppDisplayName,
		Group:          data.Group,
		Versions:       make([]APIDefinitionManifestVersion, 0),
	}
	if data.Embed != nil {
		manifestSpec.Embed = make(map[string]APIDefinitionResourceEmbed, len(data.Embed))
		for r, embed := range data.Embed {
			manifestSpec.Embed[r] = APIDefinitionResourceEmbed{ReembedVersion: int64(embed.ReembedVersion)}
		}
	}
	if data.PreferredVersion != "" {
		manifestSpec.PreferredVersion = &data.PreferredVersion
	}
	// Versions
	for _, version := range data.Versions {
		if version.Rewrite != "" {
			manifestSpec.Versions = append(manifestSpec.Versions, APIDefinitionManifestVersion{Name: version.Name, Rewrite: &version.Rewrite})
			continue
		}
		ver := APIDefinitionManifestVersion{
			Name:   version.Name,
			Served: &version.Served,
			Kinds:  make([]APIDefinitionManifestVersionKind, 0),
		}
		for _, kind := range version.Kinds {
			k := APIDefinitionManifestVersionKind{
				Kind:             kind.Kind,
				Scope:            APIDefinitionManifestVersionKindScope(kind.Scope),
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
				k.Query = &APIDefinitionManifestVersionKindQuery{Endpoint: endpoint}
			}
			if kind.Health != nil {
				endpoint := kind.Health.Endpoint
				if endpoint == nil {
					endpoint = new(true)
				}
				k.Health = &APIDefinitionManifestVersionKindHealth{Endpoint: endpoint}
				if kind.Health.Details != nil {
					details := APIDefinitionManifestVersionKindSchema(kind.Health.Details.AsOpenAPI3SchemasMap())
					k.Health.Details = &details
				}
			}
			if kind.Storage != nil {
				k.Storage = &APIDefinitionManifestVersionKindStorage{ListKeys: kind.Storage.ListKeys}
			}
			k.FixedNames = slices.Clone(kind.FixedNames)
			k.NamingStrategy = namingStrategyFromAPIDefinition(kind.NamingStrategy)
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
				k.Admission = &APIDefinitionAdmissionCapabilities{}
				if kind.Admission.Mutation != nil {
					k.Admission.Mutation = &APIDefinitionMutationCapability{
						Operations: make([]APIDefinitionAdmissionOperation, len(kind.Admission.Mutation.Operations)),
					}
					for i := 0; i < len(kind.Admission.Mutation.Operations); i++ {
						k.Admission.Mutation.Operations[i] = APIDefinitionAdmissionOperation(kind.Admission.Mutation.Operations[i])
					}
				}
				if kind.Admission.Validation != nil {
					k.Admission.Validation = &APIDefinitionValidationCapability{
						Operations: make([]APIDefinitionAdmissionOperation, len(kind.Admission.Validation.Operations)),
					}
					for i := 0; i < len(kind.Admission.Validation.Operations); i++ {
						k.Admission.Validation.Operations[i] = APIDefinitionAdmissionOperation(kind.Admission.Validation.Operations[i])
					}
				}
			}
			if len(kind.AdditionalPrinterColumns) > 0 {
				k.AdditionalPrinterColumns = make([]APIDefinitionAdditionalPrinterColumns, len(kind.AdditionalPrinterColumns))
				for i := 0; i < len(kind.AdditionalPrinterColumns); i++ {
					k.AdditionalPrinterColumns[i] = APIDefinitionAdditionalPrinterColumns{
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
				entry := APIDefinitionSecureValue{Key: value.Key}
				if value.Description != "" {
					description := value.Description
					entry.Description = &description
				}
				k.Secure = append(k.Secure, entry)
			}
			if len(kind.SearchFields) > 0 {
				k.SearchFields = make([]APIDefinitionSearchField, len(kind.SearchFields))
				for i, sf := range kind.SearchFields {
					translated := APIDefinitionSearchField{
						Name:         sf.Name,
						Type:         APIDefinitionSearchFieldType(sf.Type),
						Capabilities: make([]APIDefinitionSearchFieldCapabilities, len(sf.Capabilities)),
					}
					for ci, c := range sf.Capabilities {
						translated.Capabilities[ci] = APIDefinitionSearchFieldCapabilities(c)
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
				k.Search = &APIDefinitionManifestVersionKindSearch{
					Endpoint: kind.Search.Endpoint,
					Trash:    kind.Search.Trash,
					Hybrid:   kind.Search.Hybrid,
					Global:   kind.Search.Global,
				}
			}
			if kind.Embed != nil {
				k.Embed = NewAPIDefinitionManifestVersionKindEmbed()
				if kind.Embed.Fields != nil {
					k.Embed.Fields = make([]APIDefinitionManifestVersionKindEmbedField, len(kind.Embed.Fields))
					for i, field := range kind.Embed.Fields {
						k.Embed.Fields[i].Name = field.Name
						k.Embed.Fields[i].Path = field.Path
					}
				}
			}
			if kind.Extensions != nil {
				k.Extensions = &APIDefinitionManifestVersionKindExtensions{}
				if kind.Extensions.Provisioning != nil {
					k.Extensions.Provisioning = &APIDefinitionManifestVersionKindProvisioning{Enabled: kind.Extensions.Provisioning.Enabled}
				}
				if ui := kind.Extensions.UI; ui != nil {
					k.Extensions.Ui = &APIDefinitionManifestVersionKindUI{}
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
			ver.Routes = NewAPIDefinitionManifestVersionRoutes()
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
		manifestSpec.ExtraPermissions = &APIDefinitionV1alpha1SpecExtraPermissions{
			// accessKinds is required in the spec, so it is never null.
			AccessKinds:          kindPermissionsFromAPIDefinition(data.ExtraPermissions.AccessKinds),
			DelegatedAccessKinds: kindPermissionsFromAPIDefinition(data.ExtraPermissions.DelegatedAccessKinds),
		}
		if manifestSpec.ExtraPermissions.AccessKinds == nil {
			manifestSpec.ExtraPermissions.AccessKinds = []APIDefinitionKindPermission{}
		}
	}
	// Operator Info
	if data.Operator != nil {
		manifestSpec.Operator = &APIDefinitionOperatorInfo{
			Url: &data.Operator.URL,
		}
		if data.Operator.Webhooks != nil {
			manifestSpec.Operator.Webhooks = &APIDefinitionOperatorWebhookProperties{
				ConversionPath: &data.Operator.Webhooks.ConversionPath,
				ValidationPath: &data.Operator.Webhooks.ValidationPath,
				MutationPath:   &data.Operator.Webhooks.MutationPath,
			}
		}
	}
	// Roles and RoleBindings
	if data.Roles != nil {
		manifestSpec.Roles = make(map[string]APIDefinitionRole)
		for k, v := range data.Roles {
			converted := APIDefinitionRole{
				Title:       v.Title,
				Description: v.Description,
				Kinds:       make([]APIDefinitionRoleKind, len(v.Kinds)),
				Routes:      make([]string, len(v.Routes)),
			}
			for idx, knd := range v.Kinds {
				if knd.PermissionSet != nil {
					converted.Kinds[idx] = APIDefinitionRoleKindWithPermissionSet{
						Kind:          knd.Kind,
						PermissionSet: APIDefinitionRoleKindWithPermissionSetPermissionSet(*knd.PermissionSet),
					}
					continue
				}
				verbs := make([]string, len(knd.Verbs))
				copy(verbs, knd.Verbs)
				converted.Kinds[idx] = APIDefinitionRoleKindWithVerbs{
					Kind:  knd.Kind,
					Verbs: verbs,
				}
			}
			copy(converted.Routes, v.Routes)
			manifestSpec.Roles[k] = converted
		}
	}
	if data.RoleBindings != nil {
		manifestSpec.RoleBindings = &APIDefinitionV1alpha1SpecRoleBindings{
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

func namingStrategyToAPIDefinition(in *APIDefinitionManifestVersionKindNamingStrategy) *app.ManifestKindNamingStrategy {
	if in == nil {
		return nil
	}
	out := &app.ManifestKindNamingStrategy{Mode: in.Mode}
	if in.Owner != nil {
		out.Owner = &app.ManifestKindNamingStrategyOwner{
			Owners:        make([]resource.Owner, 0, len(in.Owner.Owners)),
			AllowOrgAdmin: in.Owner.AllowOrgAdmin != nil && *in.Owner.AllowOrgAdmin,
		}
		for _, owner := range in.Owner.Owners {
			out.Owner.Owners = append(out.Owner.Owners, resource.Owner(owner))
		}
	}
	return out
}

func namingStrategyFromAPIDefinition(in *app.ManifestKindNamingStrategy) *APIDefinitionManifestVersionKindNamingStrategy {
	if in == nil {
		return nil
	}
	out := &APIDefinitionManifestVersionKindNamingStrategy{Mode: in.Mode}
	if in.Owner != nil {
		out.Owner = &APIDefinitionManifestVersionKindNamingStrategyOwner{
			Owners: make([]APIDefinitionManifestVersionKindNamingStrategyOwnerOwners, 0, len(in.Owner.Owners)),
		}
		for _, owner := range in.Owner.Owners {
			out.Owner.Owners = append(out.Owner.Owners, APIDefinitionManifestVersionKindNamingStrategyOwnerOwners(owner))
		}
		if in.Owner.AllowOrgAdmin {
			out.Owner.AllowOrgAdmin = new(true)
		}
	}
	return out
}

// kindPermissionsToAPIDefinition converts spec kind permissions to app.KindPermission, keeping a nil list nil.
func kindPermissionsToAPIDefinition(in []APIDefinitionKindPermission) []app.KindPermission {
	if in == nil {
		return nil
	}
	out := make([]app.KindPermission, len(in))
	for idx, access := range in {
		perm := app.KindPermission{
			Group:    access.Group,
			Resource: access.Resource,
			Actions:  make([]app.KindPermissionAction, len(access.Actions)),
		}
		for aidx, action := range access.Actions {
			perm.Actions[aidx] = app.KindPermissionAction(action)
		}
		out[idx] = perm
	}
	return out
}

// kindPermissionsFromAPIDefinition converts app.KindPermission to spec kind permissions, keeping a nil list nil.
func kindPermissionsFromAPIDefinition(in []app.KindPermission) []APIDefinitionKindPermission {
	if in == nil {
		return nil
	}
	out := make([]APIDefinitionKindPermission, len(in))
	for idx, access := range in {
		perm := APIDefinitionKindPermission{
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
