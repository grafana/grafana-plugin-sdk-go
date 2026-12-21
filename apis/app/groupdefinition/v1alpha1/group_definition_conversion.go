package v1alpha1

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// ToGroupDefinition is a function which converts this specific version of the Spec (v1alpha1)
// to the generic sdkapp.GroupDefinition type for use inside a sdkapp.PluginManifest.
// nolint:gocognit,funlen,gocyclo
func (s *Spec) ToGroupDefinition() (sdkapp.GroupDefinition, error) {
	data := sdkapp.GroupDefinition{
		Group:    s.Group,
		Versions: make([]sdkapp.ManifestVersion, len(s.Versions)),
	}
	if len(s.Kinds) > 0 {
		data.Kinds = make(map[string]sdkapp.KindDefinition, len(s.Kinds))
	}
	for name, kind := range s.Kinds {
		d := sdkapp.KindDefinition{Plural: kind.Plural, Resource: kind.Resource, Namespaced: kind.Namespaced}
		if d.Resource == "" {
			d.Resource = strings.ToLower(d.Plural)
		}
		if hooks := kind.Hooks; hooks != nil {
			if hooks.Mutation != nil {
				d.Hooks.Mutation = new(admissionToSDK(*hooks.Mutation))
			}
			for _, v := range hooks.Validation {
				d.Hooks.Validation = append(d.Hooks.Validation, admissionToSDK(v))
			}
			for _, rule := range hooks.Conversions {
				if (rule.Source == nil) != (rule.Target == nil) || (rule.Source != nil && (*rule.Source == "" || *rule.Target == "")) {
					return sdkapp.GroupDefinition{}, fmt.Errorf("conversion %s requires both source and target or neither", name)
				}
				if (rule.Engine == "plugin" || rule.Engine == "noop") && rule.Script != nil {
					return sdkapp.GroupDefinition{}, fmt.Errorf("%s conversion %s forbids script", rule.Engine, name)
				}
				d.Hooks.Conversions = append(d.Hooks.Conversions, sdkapp.ObjectConversion{Source: stringValue(rule.Source), Target: stringValue(rule.Target), Engine: rule.Engine, Description: stringValue(rule.Description), Script: stringValue(rule.Script)})
			}
		}
		if kind.UserReadable != nil {
			d.UserReadable = *kind.UserReadable
		}
		d.FolderScoped = kind.FolderScoped
		d.FixedNames = slices.Clone(kind.FixedNames)
		d.NamingStrategy = namingStrategyToGroupDefinition(kind.NamingStrategy)
		data.Kinds[name] = d
	}
	if s.Embed != nil {
		data.Embed = make(map[string]sdkapp.ManifestResourceEmbed, len(s.Embed))
		for r, embed := range s.Embed {
			data.Embed[r] = sdkapp.ManifestResourceEmbed{ReembedVersion: int(embed.ReembedVersion)}
		}
	}
	// Versions
	for idx, version := range s.Versions {
		v := sdkapp.ManifestVersion{
			Name:   version.Name,
			Served: true,
			Kinds:  make(map[string]sdkapp.ManifestVersionKind, len(version.Kinds)),
		}
		if version.Rewrite != nil {
			if version.Served != nil || len(version.Kinds) > 0 || version.Openapi != nil {
				return sdkapp.GroupDefinition{}, fmt.Errorf("rewrite version %q must only declare name and rewrite", version.Name)
			}
			if *version.Rewrite == "" {
				return sdkapp.GroupDefinition{}, fmt.Errorf("rewrite version %q has an empty target", version.Name)
			}
			data.Versions[idx] = sdkapp.ManifestVersion{Name: version.Name, Rewrite: *version.Rewrite}
			continue
		}
		if version.Served != nil {
			v.Served = *version.Served
		}

		for name, kind := range version.Kinds {
			k := sdkapp.ManifestVersionKind{SelectableFields: kind.SelectableFields}
			if kind.Query != nil {
				k.Query = &sdkapp.ManifestVersionKindQuery{Endpoint: kind.Query.Endpoint}
			}
			if kind.Health != nil {
				k.Health = &sdkapp.ManifestVersionKindHealth{Endpoint: kind.Health.Endpoint}
				if kind.Health.Details != nil {
					var err error
					k.Health.Details, err = sdkapp.VersionSchemaFromMap(maps.Clone(map[string]any(*kind.Health.Details)), "HealthCheckDetails")
					if err != nil {
						return sdkapp.GroupDefinition{}, fmt.Errorf("health.details for %s: %w", name, err)
					}
				}
			}
			if kind.Storage != nil {
				k.Storage = &sdkapp.ManifestVersionKindStorage{ListKeys: kind.Storage.ListKeys}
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
				k.Search = &sdkapp.ManifestVersionKindSearch{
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
				k.Extensions = &sdkapp.ManifestVersionKindExtensions{}
				if kind.Extensions.Provisioning != nil {
					k.Extensions.Provisioning = &sdkapp.ManifestVersionKindProvisioning{Enabled: kind.Extensions.Provisioning.Enabled}
				}
				if ui := kind.Extensions.Ui; ui != nil {
					k.Extensions.UI = &sdkapp.ManifestVersionKindUI{}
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
				if _, ok := toParse[name]; !ok && len(toParse) > 0 {
					return sdkapp.GroupDefinition{}, fmt.Errorf("schemas for %v must contain an entry named '%v'", name, name)
				}

				var err error
				k.Schema, err = sdkapp.VersionSchemaFromMap(toParse, name)
				if err != nil {
					return sdkapp.GroupDefinition{}, err
				}
			}
			// Routes
			if len(kind.Routes) > 0 {
				k.Routes = make(map[string]spec3.PathProps)
				marshaled, err := json.Marshal(kind.Routes, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkapp.GroupDefinition{}, err
				}
				err = json.Unmarshal(marshaled, &k.Routes, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkapp.GroupDefinition{}, err
				}
			}
			v.Kinds[name] = k
		}

		if version.Openapi != nil {
			raw, err := json.Marshal(version.Openapi, jsonv1.DefaultOptionsV1())
			if err != nil {
				return sdkapp.GroupDefinition{}, err
			}
			if err := json.Unmarshal(raw, &v.OpenAPI, jsonv1.DefaultOptionsV1()); err != nil {
				return sdkapp.GroupDefinition{}, err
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
	return data, data.Validate()
}

// SpecFromGroupDefinition is a function which converts an instance of sdkapp.GroupDefinition
// to this specific version of the Spec (v1alpha1).
// nolint:gocognit,funlen,gocyclo
func SpecFromGroupDefinition(data sdkapp.GroupDefinition) (*Spec, error) {
	manifestSpec := Spec{
		Group:    data.Group,
		Versions: make([]ManifestVersion, 0),
	}
	if len(data.Kinds) > 0 {
		manifestSpec.Kinds = make(map[string]KindDefinition, len(data.Kinds))
	}
	for name, kind := range data.Kinds {
		d := KindDefinition{Plural: kind.Plural, Resource: kind.Resource, Namespaced: kind.Namespaced}
		hooks := kind.Hooks
		if !hooks.IsZero() {
			d.Hooks = &KindHooks{}
			if hooks.Mutation != nil {
				d.Hooks.Mutation = new(admissionFromSDK(*hooks.Mutation))
			}
			for _, v := range hooks.Validation {
				d.Hooks.Validation = append(d.Hooks.Validation, admissionFromSDK(v))
			}
			for _, rule := range hooks.Conversions {
				d.Hooks.Conversions = append(d.Hooks.Conversions, ObjectConversion{Source: optionalString(rule.Source), Target: optionalString(rule.Target), Engine: rule.Engine, Description: optionalString(rule.Description), Script: optionalString(rule.Script)})
			}
		}
		if kind.UserReadable {
			d.UserReadable = new(true)
		}
		d.FolderScoped = kind.FolderScoped
		d.FixedNames = slices.Clone(kind.FixedNames)
		d.NamingStrategy = namingStrategyFromGroupDefinition(kind.NamingStrategy)
		manifestSpec.Kinds[name] = d
	}
	if data.Embed != nil {
		manifestSpec.Embed = make(map[string]ResourceEmbed, len(data.Embed))
		for r, embed := range data.Embed {
			manifestSpec.Embed[r] = ResourceEmbed{ReembedVersion: int64(embed.ReembedVersion)}
		}
	}
	if data.PreferredVersion != "" {
		manifestSpec.PreferredVersion = &data.PreferredVersion
	}
	// Versions
	for _, version := range data.Versions {
		if version.Rewrite != "" {
			manifestSpec.Versions = append(manifestSpec.Versions, ManifestVersion{Name: version.Name, Rewrite: &version.Rewrite})
			continue
		}
		ver := ManifestVersion{
			Name:   version.Name,
			Served: &version.Served,
			Kinds:  make(map[string]ManifestVersionKind, len(version.Kinds)),
		}
		for name, kind := range version.Kinds {
			k := ManifestVersionKind{SelectableFields: kind.SelectableFields}
			if kind.Query != nil {
				endpoint := kind.Query.Endpoint
				if endpoint == nil {
					endpoint = new(true)
				}
				k.Query = &ManifestVersionKindQuery{Endpoint: endpoint}
			}
			if kind.Health != nil {
				endpoint := kind.Health.Endpoint
				if endpoint == nil {
					endpoint = new(true)
				}
				k.Health = &ManifestVersionKindHealth{Endpoint: endpoint}
				if kind.Health.Details != nil {
					details := ManifestVersionKindSchema(kind.Health.Details.AsOpenAPI3SchemasMap())
					k.Health.Details = &details
				}
			}
			if kind.Storage != nil {
				k.Storage = &ManifestVersionKindStorage{ListKeys: kind.Storage.ListKeys}
			}
			if kind.Schema != nil {
				k.Schemas = kind.Schema.AsOpenAPI3SchemasMap()
			}
			if len(kind.AdditionalPrinterColumns) > 0 {
				k.AdditionalPrinterColumns = make([]AdditionalPrinterColumns, len(kind.AdditionalPrinterColumns))
				for i := 0; i < len(kind.AdditionalPrinterColumns); i++ {
					k.AdditionalPrinterColumns[i] = AdditionalPrinterColumns{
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
				entry := SecureValue{Key: value.Key}
				if value.Description != "" {
					description := value.Description
					entry.Description = &description
				}
				k.Secure = append(k.Secure, entry)
			}
			if len(kind.SearchFields) > 0 {
				k.SearchFields = make([]SearchField, len(kind.SearchFields))
				for i, sf := range kind.SearchFields {
					translated := SearchField{
						Name:         sf.Name,
						Type:         SearchFieldType(sf.Type),
						Capabilities: make([]SearchFieldCapabilities, len(sf.Capabilities)),
					}
					for ci, c := range sf.Capabilities {
						translated.Capabilities[ci] = SearchFieldCapabilities(c)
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
				k.Search = &ManifestVersionKindSearch{
					Endpoint: kind.Search.Endpoint,
					Trash:    kind.Search.Trash,
					Hybrid:   kind.Search.Hybrid,
					Global:   kind.Search.Global,
				}
			}
			if kind.Embed != nil {
				k.Embed = NewManifestVersionKindEmbed()
				if kind.Embed.Fields != nil {
					k.Embed.Fields = make([]ManifestVersionKindEmbedField, len(kind.Embed.Fields))
					for i, field := range kind.Embed.Fields {
						k.Embed.Fields[i].Name = field.Name
						k.Embed.Fields[i].Path = field.Path
					}
				}
			}
			if kind.Extensions != nil {
				k.Extensions = &ManifestVersionKindExtensions{}
				if kind.Extensions.Provisioning != nil {
					k.Extensions.Provisioning = &ManifestVersionKindProvisioning{Enabled: kind.Extensions.Provisioning.Enabled}
				}
				if ui := kind.Extensions.UI; ui != nil {
					k.Extensions.Ui = &ManifestVersionKindUI{}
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
			ver.Kinds[name] = k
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
		manifestSpec.Versions = append(manifestSpec.Versions, ver)
	}
	return &manifestSpec, nil
}

func namingStrategyToGroupDefinition(in *ManifestVersionKindNamingStrategy) *sdkapp.ManifestKindNamingStrategy {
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

func namingStrategyFromGroupDefinition(in *sdkapp.ManifestKindNamingStrategy) *ManifestVersionKindNamingStrategy {
	if in == nil {
		return nil
	}
	out := &ManifestVersionKindNamingStrategy{Mode: in.Mode}
	if in.Owner != nil {
		out.Owner = &ManifestVersionKindNamingStrategyOwner{
			Owners: make([]ManifestVersionKindNamingStrategyOwnerOwners, 0, len(in.Owner.Owners)),
		}
		for _, owner := range in.Owner.Owners {
			out.Owner.Owners = append(out.Owner.Owners, ManifestVersionKindNamingStrategyOwnerOwners(owner))
		}
		if in.Owner.AllowOrgAdmin {
			out.Owner.AllowOrgAdmin = new(true)
		}
	}
	return out
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func stringValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func admissionToSDK(in AdmissionHook) sdkapp.AdmissionHook {
	handler := func(h HookHandler) sdkapp.HookHandler {
		return sdkapp.HookHandler{Engine: h.Engine, Description: stringValue(h.Description), Script: stringValue(h.Script), Field: stringValue(h.Field), Message: stringValue(h.Message)}
	}
	var out sdkapp.AdmissionHook
	for _, op := range in.Operations {
		out.Operations = append(out.Operations, sdkapp.AdmissionOperation(op))
	}
	if in.Default != nil {
		out.Default = new(handler(*in.Default))
	}
	if in.Versions != nil {
		out.Versions = make(map[string]sdkapp.HookHandler, len(in.Versions))
		for v, h := range in.Versions {
			out.Versions[v] = handler(h)
		}
	}
	return out
}

func admissionFromSDK(in sdkapp.AdmissionHook) AdmissionHook {
	handler := func(h sdkapp.HookHandler) HookHandler {
		return HookHandler{Engine: h.Engine, Description: optionalString(h.Description), Script: optionalString(h.Script), Field: optionalString(h.Field), Message: optionalString(h.Message)}
	}
	var out AdmissionHook
	for _, op := range in.Operations {
		out.Operations = append(out.Operations, AdmissionOperation(op))
	}
	if in.Default != nil {
		out.Default = new(handler(*in.Default))
	}
	if in.Versions != nil {
		out.Versions = make(map[string]HookHandler, len(in.Versions))
		for v, h := range in.Versions {
			out.Versions[v] = handler(h)
		}
	}
	return out
}
