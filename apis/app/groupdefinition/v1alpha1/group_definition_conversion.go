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

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// ToGroupDefinition is a function which converts this specific version of the Spec (v1alpha1)
// to the generic sdkmanifest.GroupDefinition type for use inside a sdkmanifest.PluginManifest.
// nolint:gocognit,funlen,gocyclo
func (s *Spec) ToGroupDefinition() (sdkmanifest.GroupDefinition, error) {
	data := sdkmanifest.GroupDefinition{
		Group:    s.Group,
		Versions: make([]sdkmanifest.VersionDefinition, len(s.Versions)),
	}
	if len(s.Kinds) > 0 {
		data.Kinds = make(map[string]sdkmanifest.KindDefinition, len(s.Kinds))
	}
	for name, kind := range s.Kinds {
		d := sdkmanifest.KindDefinition{Plural: kind.Plural, Resource: kind.Resource}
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
					return sdkmanifest.GroupDefinition{}, fmt.Errorf("conversion %s requires both source and target or neither", name)
				}
				if (rule.Engine == "plugin" || rule.Engine == "noop") && rule.Script != nil {
					return sdkmanifest.GroupDefinition{}, fmt.Errorf("%s conversion %s forbids script", rule.Engine, name)
				}
				d.Hooks.Conversions = append(d.Hooks.Conversions, sdkmanifest.ObjectConversion{Source: stringValue(rule.Source), Target: stringValue(rule.Target), Engine: rule.Engine, Description: stringValue(rule.Description), Script: stringValue(rule.Script)})
			}
		}
		if kind.ClusterScoped != nil {
			d.ClusterScoped = &sdkmanifest.ClusterScopedKind{UserReadable: kind.ClusterScoped.UserReadable}
		}
		d.FolderScoped = kind.FolderScoped
		d.FixedNames = slices.Clone(kind.FixedNames)
		d.NamingStrategy = namingStrategyToGroupDefinition(kind.NamingStrategy)
		d.Capabilities = capabilitiesToSDK(kind.Capabilities)
		d.Versions = make(map[string]sdkmanifest.VersionedKindDefinition, len(kind.Versions))
		for version, kind := range kind.Versions {
			k := sdkmanifest.VersionedKindDefinition{SelectableFields: kind.SelectableFields}
			if kind.Query != nil {
				k.Query = &sdkmanifest.ManifestVersionKindQuery{Endpoint: kind.Query.Endpoint}
			}
			if kind.Health != nil {
				k.Health = &sdkmanifest.ManifestVersionKindHealth{Endpoint: kind.Health.Endpoint}
				if kind.Health.Details != nil {
					var err error
					k.Health.Details, err = sdkmanifest.RawSchemaFromMap(maps.Clone(map[string]any(*kind.Health.Details)), "HealthCheckDetails")
					if err != nil {
						return sdkmanifest.GroupDefinition{}, fmt.Errorf("health.details for %s: %w", name, err)
					}
				}
			}
			// PrinterColumns
			if kind.AdditionalPrinterColumns != nil {
				k.AdditionalPrinterColumns = make([]sdkmanifest.ManifestVersionKindAdditionalPrinterColumn, len(kind.AdditionalPrinterColumns))
				for i, col := range kind.AdditionalPrinterColumns {
					translated := sdkmanifest.ManifestVersionKindAdditionalPrinterColumn{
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
				entry := sdkmanifest.ManifestVersionKindSecureValue{Key: value.Key}
				if value.Description != nil {
					entry.Description = *value.Description
				}
				k.SecureValues = append(k.SecureValues, entry)
			}
			// SearchFields
			if len(kind.SearchFields) > 0 {
				k.SearchFields = make([]sdkmanifest.ManifestVersionKindSearchField, len(kind.SearchFields))
				for i, sf := range kind.SearchFields {
					translated := sdkmanifest.ManifestVersionKindSearchField{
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
			if kind.Embed != nil {
				k.Embed = &sdkmanifest.ManifestVersionKindEmbed{}
				if kind.Embed.Fields != nil {
					k.Embed.Fields = make([]sdkmanifest.ManifestVersionKindEmbedField, len(kind.Embed.Fields))
					for i, field := range kind.Embed.Fields {
						k.Embed.Fields[i].Name = field.Name
						k.Embed.Fields[i].Path = field.Path
					}
				}
			}
			// Schema
			if kind.Schemas != nil {
				toParse := make(map[string]any)
				maps.Copy(toParse, kind.Schemas)
				if _, ok := toParse[name]; !ok && len(toParse) > 0 {
					return sdkmanifest.GroupDefinition{}, fmt.Errorf("schemas for %v must contain an entry named '%v'", name, name)
				}

				var err error
				k.Schema, err = sdkmanifest.RawSchemaFromMap(toParse, name)
				if err != nil {
					return sdkmanifest.GroupDefinition{}, err
				}
			}
			// Routes
			if len(kind.Routes) > 0 {
				k.Routes = make(map[string]spec3.PathProps)
				marshaled, err := json.Marshal(kind.Routes, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkmanifest.GroupDefinition{}, err
				}
				err = json.Unmarshal(marshaled, &k.Routes, jsonv1.DefaultOptionsV1())
				if err != nil {
					return sdkmanifest.GroupDefinition{}, err
				}
			}
			d.Versions[version] = k
		}
		data.Kinds[name] = d
	}
	// Versions
	for idx, version := range s.Versions {
		v := sdkmanifest.VersionDefinition{
			Name:   version.Name,
			Served: true,
		}
		if version.Rewrite != nil {
			if version.Served != nil || version.Openapi != nil {
				return sdkmanifest.GroupDefinition{}, fmt.Errorf("rewrite version %q must only declare name and rewrite", version.Name)
			}
			if *version.Rewrite == "" {
				return sdkmanifest.GroupDefinition{}, fmt.Errorf("rewrite version %q has an empty target", version.Name)
			}
			data.Versions[idx] = sdkmanifest.VersionDefinition{Name: version.Name, Rewrite: *version.Rewrite}
			continue
		}
		if version.Served != nil {
			v.Served = *version.Served
		}

		if version.Openapi != nil {
			raw, err := json.Marshal(version.Openapi, jsonv1.DefaultOptionsV1())
			if err != nil {
				return sdkmanifest.GroupDefinition{}, err
			}
			if err := json.Unmarshal(raw, &v.OpenAPI, jsonv1.DefaultOptionsV1()); err != nil {
				return sdkmanifest.GroupDefinition{}, err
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

// SpecFromGroupDefinition is a function which converts an instance of sdkmanifest.GroupDefinition
// to this specific version of the Spec (v1alpha1).
// nolint:gocognit,funlen,gocyclo
func SpecFromGroupDefinition(data sdkmanifest.GroupDefinition) (*Spec, error) {
	manifestSpec := Spec{
		Group:    data.Group,
		Versions: make([]VersionDefinition, 0),
	}
	if len(data.Kinds) > 0 {
		manifestSpec.Kinds = make(map[string]KindDefinition, len(data.Kinds))
	}
	for name, kind := range data.Kinds {
		d := KindDefinition{Plural: kind.Plural, Resource: kind.Resource}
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
		if kind.ClusterScoped != nil {
			d.ClusterScoped = &ClusterScopedKind{UserReadable: kind.ClusterScoped.UserReadable}
		}
		d.FolderScoped = kind.FolderScoped
		d.FixedNames = slices.Clone(kind.FixedNames)
		d.NamingStrategy = namingStrategyFromGroupDefinition(kind.NamingStrategy)
		d.Capabilities = capabilitiesFromSDK(kind.Capabilities)
		d.Versions = make(map[string]VersionedKindDefinition, len(kind.Versions))
		for version, kind := range kind.Versions {
			k := VersionedKindDefinition{SelectableFields: kind.SelectableFields}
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
			// Routes
			if kind.Routes != nil {
				k.Routes = make(map[string]any)
				for path := range kind.Routes {
					k.Routes[path] = kind.Routes[path]
				}
			}
			d.Versions[version] = k
		}
		manifestSpec.Kinds[name] = d
	}
	if data.PreferredVersion != "" {
		manifestSpec.PreferredVersion = &data.PreferredVersion
	}
	// Versions
	for _, version := range data.Versions {
		if version.Rewrite != "" {
			manifestSpec.Versions = append(manifestSpec.Versions, VersionDefinition{Name: version.Name, Rewrite: &version.Rewrite})
			continue
		}
		ver := VersionDefinition{
			Name:   version.Name,
			Served: &version.Served,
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

func namingStrategyToGroupDefinition(in *ManifestVersionKindNamingStrategy) *sdkmanifest.ManifestKindNamingStrategy {
	if in == nil {
		return nil
	}
	out := &sdkmanifest.ManifestKindNamingStrategy{Mode: in.Mode}
	if in.Owner != nil {
		out.Owner = &sdkmanifest.ManifestKindNamingStrategyOwner{
			Owners:        make([]resource.Owner, 0, len(in.Owner.Owners)),
			AllowOrgAdmin: in.Owner.AllowOrgAdmin != nil && *in.Owner.AllowOrgAdmin,
		}
		for _, owner := range in.Owner.Owners {
			out.Owner.Owners = append(out.Owner.Owners, resource.Owner(owner))
		}
	}
	return out
}

func namingStrategyFromGroupDefinition(in *sdkmanifest.ManifestKindNamingStrategy) *ManifestVersionKindNamingStrategy {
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

func admissionToSDK(in AdmissionHook) sdkmanifest.AdmissionHook {
	handler := func(h HookHandler) sdkmanifest.HookHandler {
		return sdkmanifest.HookHandler{Engine: h.Engine, Description: stringValue(h.Description), Script: stringValue(h.Script), Field: stringValue(h.Field), Message: stringValue(h.Message)}
	}
	var out sdkmanifest.AdmissionHook
	for _, op := range in.Operations {
		out.Operations = append(out.Operations, sdkmanifest.AdmissionOperation(op))
	}
	if in.Default != nil {
		out.Default = new(handler(*in.Default))
	}
	if in.Versions != nil {
		out.Versions = make(map[string]sdkmanifest.HookHandler, len(in.Versions))
		for v, h := range in.Versions {
			out.Versions[v] = handler(h)
		}
	}
	return out
}

func admissionFromSDK(in sdkmanifest.AdmissionHook) AdmissionHook {
	handler := func(h sdkmanifest.HookHandler) HookHandler {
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

func capabilitiesToSDK(c *KindCapabilities) sdkmanifest.KindCapabilities {
	var out sdkmanifest.KindCapabilities
	if c == nil {
		return out
	}
	if c.Embed != nil {
		out.Embed = &sdkmanifest.ManifestResourceEmbed{ReembedVersion: int(c.Embed.ReembedVersion)}
	}
	if c.Storage != nil {
		out.Storage = &sdkmanifest.ManifestVersionKindStorage{ListKeys: c.Storage.ListKeys}
	}
	if search := c.Search; search != nil {
		out.Search = &sdkmanifest.ManifestVersionKindSearch{Endpoint: search.Endpoint, Trash: search.Trash, Global: search.Global, Hybrid: search.Hybrid}
	}
	if c.Provisioning != nil {
		out.Provisioning = &sdkmanifest.ManifestVersionKindProvisioning{Enabled: c.Provisioning.Enabled}
	}
	if ui := c.Ui; ui != nil {
		out.UI = &sdkmanifest.ManifestVersionKindUI{Icon: stringValue(ui.Icon), Route: stringValue(ui.Route), CreateRoute: stringValue(ui.CreateRoute), Label: stringValue(ui.Label), LabelPlural: stringValue(ui.LabelPlural)}
	}
	return out
}

func capabilitiesFromSDK(c sdkmanifest.KindCapabilities) *KindCapabilities {
	if c == (sdkmanifest.KindCapabilities{}) {
		return nil
	}
	out := &KindCapabilities{}
	if c.Embed != nil {
		out.Embed = &ResourceEmbed{ReembedVersion: int64(c.Embed.ReembedVersion)}
	}
	if c.Storage != nil {
		out.Storage = &ManifestVersionKindStorage{ListKeys: c.Storage.ListKeys}
	}
	if search := c.Search; search != nil {
		out.Search = &ManifestVersionKindSearch{Endpoint: search.Endpoint, Trash: search.Trash, Global: search.Global, Hybrid: search.Hybrid}
	}
	if c.Provisioning != nil {
		out.Provisioning = &ManifestVersionKindProvisioning{Enabled: c.Provisioning.Enabled}
	}
	if ui := c.UI; ui != nil {
		out.Ui = &ManifestVersionKindUI{Icon: optionalString(ui.Icon), Route: optionalString(ui.Route), CreateRoute: optionalString(ui.CreateRoute), Label: optionalString(ui.Label), LabelPlural: optionalString(ui.LabelPlural)}
	}
	return out
}
