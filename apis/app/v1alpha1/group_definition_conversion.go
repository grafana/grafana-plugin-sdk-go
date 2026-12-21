package v1alpha1

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"

	kversion "k8s.io/apimachinery/pkg/version"
	"k8s.io/kube-openapi/pkg/spec3"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// ToGroupDefinition converts one inline API to the runtime model.
//
//nolint:gocognit,funlen,gocyclo
func (s *PluginManifestGroupDefinition) ToGroupDefinition() (sdkmanifest.GroupDefinition, error) {
	data := sdkmanifest.GroupDefinition{
		Group:    s.Group,
		Versions: make([]sdkmanifest.VersionDefinition, len(s.Versions)),
	}
	if len(s.Kinds) > 0 {
		data.Kinds = make(map[string]sdkmanifest.KindDefinition, len(s.Kinds))
	}
	for name, kind := range s.Kinds {
		d := sdkmanifest.KindDefinition{Plural: kind.Plural, Resource: kind.Resource}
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
				k.Query = &sdkmanifest.Query{Endpoint: kind.Query.Endpoint}
			}
			if kind.Health != nil {
				k.Health = &sdkmanifest.Health{Endpoint: kind.Health.Endpoint}
				if kind.Health.Details != nil {
					var err error
					k.Health.Details, err = sdkmanifest.RawSchemaFromMap(maps.Clone(map[string]any(*kind.Health.Details)), "HealthCheckDetails")
					if err != nil {
						return sdkmanifest.GroupDefinition{}, fmt.Errorf("health.details for %s: %w", name, err)
					}
				}
			}
			for _, value := range kind.Secure {
				entry := sdkmanifest.SecureValue{Key: value.Key}
				if value.Description != nil {
					entry.Description = *value.Description
				}
				k.SecureValues = append(k.SecureValues, entry)
			}
			// SearchFields
			if len(kind.SearchFields) > 0 {
				k.SearchFields = make([]sdkmanifest.SearchField, len(kind.SearchFields))
				for i, sf := range kind.SearchFields {
					translated := sdkmanifest.SearchField{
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
				k.Embed = &sdkmanifest.Embed{}
				if kind.Embed.Fields != nil {
					k.Embed.Fields = make([]sdkmanifest.EmbedField, len(kind.Embed.Fields))
					for i, field := range kind.Embed.Fields {
						k.Embed.Fields[i].Name = field.Name
						k.Embed.Fields[i].Path = field.Path
					}
				}
			}
			if len(kind.Schemas) > 0 {
				schema, err := sdkmanifest.RawSchemaFromMap(maps.Clone(map[string]any(kind.Schemas)), name)
				if err != nil {
					return sdkmanifest.GroupDefinition{}, fmt.Errorf("%s/%s: %w", name, version, err)
				}
				k.Schema = schema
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
	} else {
		for _, v := range data.Versions {
			if v.Served && (data.PreferredVersion == "" || kversion.CompareKubeAwareVersionStrings(v.Name, data.PreferredVersion) > 0) {
				data.PreferredVersion = v.Name
			}
		}
	}
	return data, data.Validate()
}

// GroupDefinitionFromManifest converts a runtime group to an inline v1alpha1 API.
//
//nolint:gocognit,funlen,gocyclo
func GroupDefinitionFromManifest(data sdkmanifest.GroupDefinition) (*PluginManifestGroupDefinition, error) {
	group := PluginManifestGroupDefinition{
		Group:    data.Group,
		Versions: make([]PluginManifestVersionDefinition, 0),
	}
	if len(data.Kinds) > 0 {
		group.Kinds = make(map[string]PluginManifestKindDefinition, len(data.Kinds))
	}
	for name, kind := range data.Kinds {
		d := PluginManifestKindDefinition{Plural: kind.Plural, Resource: kind.Resource}
		hooks := kind.Hooks
		if !hooks.IsZero() {
			d.Hooks = &PluginManifestKindHooks{}
			if hooks.Mutation != nil {
				d.Hooks.Mutation = new(admissionFromSDK(*hooks.Mutation))
			}
			for _, v := range hooks.Validation {
				d.Hooks.Validation = append(d.Hooks.Validation, admissionFromSDK(v))
			}
			for _, rule := range hooks.Conversions {
				d.Hooks.Conversions = append(d.Hooks.Conversions, PluginManifestObjectConversion{Source: optionalString(rule.Source), Target: optionalString(rule.Target), Engine: rule.Engine, Description: optionalString(rule.Description), Script: optionalString(rule.Script)})
			}
		}
		if kind.ClusterScoped != nil {
			d.ClusterScoped = &PluginManifestClusterScopedKind{UserReadable: kind.ClusterScoped.UserReadable}
		}
		d.FolderScoped = kind.FolderScoped
		d.FixedNames = slices.Clone(kind.FixedNames)
		d.NamingStrategy = namingStrategyFromGroupDefinition(kind.NamingStrategy)
		d.Capabilities = capabilitiesFromSDK(kind.Capabilities)
		d.Versions = make(map[string]PluginManifestVersionedKindDefinition, len(kind.Versions))
		for version, kind := range kind.Versions {
			k := PluginManifestVersionedKindDefinition{SelectableFields: kind.SelectableFields}
			if kind.Query != nil {
				endpoint := kind.Query.Endpoint
				if endpoint == nil {
					endpoint = new(true)
				}
				k.Query = &PluginManifestQuery{Endpoint: endpoint}
			}
			if kind.Health != nil {
				endpoint := kind.Health.Endpoint
				if endpoint == nil {
					endpoint = new(true)
				}
				k.Health = &PluginManifestHealth{Endpoint: endpoint}
				if kind.Health.Details != nil {
					details := PluginManifestRawSchema(kind.Health.Details.AsOpenAPI3SchemasMap())
					k.Health.Details = &details
				}
			}
			k.Schemas = PluginManifestRawSchema{}
			if kind.Schema != nil && *kind.Schema != nil {
				k.Schemas = kind.Schema.AsOpenAPI3SchemasMap()
			}
			for _, value := range kind.SecureValues {
				entry := PluginManifestSecureValue{Key: value.Key}
				if value.Description != "" {
					description := value.Description
					entry.Description = &description
				}
				k.Secure = append(k.Secure, entry)
			}
			if len(kind.SearchFields) > 0 {
				k.SearchFields = make([]PluginManifestSearchField, len(kind.SearchFields))
				for i, sf := range kind.SearchFields {
					translated := PluginManifestSearchField{
						Name:         sf.Name,
						Type:         PluginManifestSearchFieldType(sf.Type),
						Capabilities: make([]PluginManifestSearchFieldCapabilities, len(sf.Capabilities)),
					}
					for ci, c := range sf.Capabilities {
						translated.Capabilities[ci] = PluginManifestSearchFieldCapabilities(c)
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
				k.Embed = NewPluginManifestEmbed()
				if kind.Embed.Fields != nil {
					k.Embed.Fields = make([]PluginManifestEmbedField, len(kind.Embed.Fields))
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
		group.Kinds[name] = d
	}
	if data.PreferredVersion != "" {
		group.PreferredVersion = &data.PreferredVersion
	}
	// Versions
	for _, version := range data.Versions {
		if version.Rewrite != "" {
			group.Versions = append(group.Versions, PluginManifestVersionDefinition{Name: version.Name, Rewrite: &version.Rewrite})
			continue
		}
		ver := PluginManifestVersionDefinition{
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
		group.Versions = append(group.Versions, ver)
	}
	return &group, nil
}

func namingStrategyToGroupDefinition(in *PluginManifestNamingStrategy) *sdkmanifest.NamingStrategy {
	if in == nil {
		return nil
	}
	out := &sdkmanifest.NamingStrategy{Mode: in.Mode}
	out.Owner = &sdkmanifest.OwnerNamingStrategy{
		Owners:        make([]resource.Owner, 0, len(in.Owner.Owners)),
		AllowOrgAdmin: in.Owner.AllowOrgAdmin != nil && *in.Owner.AllowOrgAdmin,
	}
	for _, owner := range in.Owner.Owners {
		out.Owner.Owners = append(out.Owner.Owners, resource.Owner(owner))
	}
	return out
}

func namingStrategyFromGroupDefinition(in *sdkmanifest.NamingStrategy) *PluginManifestNamingStrategy {
	if in == nil {
		return nil
	}
	out := &PluginManifestNamingStrategy{Mode: in.Mode}
	if in.Owner != nil {
		out.Owner = PluginManifestOwnerNamingStrategy{
			Owners: make([]PluginManifestOwnerNamingStrategyOwners, 0, len(in.Owner.Owners)),
		}
		for _, owner := range in.Owner.Owners {
			out.Owner.Owners = append(out.Owner.Owners, PluginManifestOwnerNamingStrategyOwners(owner))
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

func admissionToSDK(in PluginManifestAdmissionHook) sdkmanifest.AdmissionHook {
	handler := func(h PluginManifestHookHandler) sdkmanifest.HookHandler {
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

func admissionFromSDK(in sdkmanifest.AdmissionHook) PluginManifestAdmissionHook {
	handler := func(h sdkmanifest.HookHandler) PluginManifestHookHandler {
		return PluginManifestHookHandler{Engine: h.Engine, Description: optionalString(h.Description), Script: optionalString(h.Script), Field: optionalString(h.Field), Message: optionalString(h.Message)}
	}
	var out PluginManifestAdmissionHook
	for _, op := range in.Operations {
		out.Operations = append(out.Operations, PluginManifestAdmissionOperation(op))
	}
	if in.Default != nil {
		out.Default = new(handler(*in.Default))
	}
	if in.Versions != nil {
		out.Versions = make(map[string]PluginManifestHookHandler, len(in.Versions))
		for v, h := range in.Versions {
			out.Versions[v] = handler(h)
		}
	}
	return out
}

func capabilitiesToSDK(c *PluginManifestKindCapabilities) sdkmanifest.KindCapabilities {
	var out sdkmanifest.KindCapabilities
	if c == nil {
		return out
	}
	if c.Embed != nil {
		out.Embed = &sdkmanifest.ResourceEmbed{ReembedVersion: int(c.Embed.ReembedVersion)}
	}
	if c.Storage != nil {
		out.Storage = &sdkmanifest.Storage{ListKeys: c.Storage.ListKeys}
	}
	if search := c.Search; search != nil {
		out.Search = &sdkmanifest.Search{Endpoint: search.Endpoint, Trash: search.Trash, Global: search.Global, Hybrid: search.Hybrid}
	}
	if c.Provisioning != nil {
		out.Provisioning = &sdkmanifest.Provisioning{Enabled: c.Provisioning.Enabled}
	}
	if ui := c.Ui; ui != nil {
		out.UI = &sdkmanifest.UI{Icon: stringValue(ui.Icon), Route: stringValue(ui.Route), CreateRoute: stringValue(ui.CreateRoute), Label: stringValue(ui.Label), LabelPlural: stringValue(ui.LabelPlural)}
	}
	return out
}

func capabilitiesFromSDK(c sdkmanifest.KindCapabilities) *PluginManifestKindCapabilities {
	if c == (sdkmanifest.KindCapabilities{}) {
		return nil
	}
	out := &PluginManifestKindCapabilities{}
	if c.Embed != nil {
		out.Embed = &PluginManifestResourceEmbed{ReembedVersion: int64(c.Embed.ReembedVersion)}
	}
	if c.Storage != nil {
		out.Storage = &PluginManifestStorage{ListKeys: c.Storage.ListKeys}
	}
	if search := c.Search; search != nil {
		out.Search = &PluginManifestSearch{Endpoint: search.Endpoint, Trash: search.Trash, Global: search.Global, Hybrid: search.Hybrid}
	}
	if c.Provisioning != nil {
		out.Provisioning = &PluginManifestProvisioning{Enabled: c.Provisioning.Enabled}
	}
	if ui := c.UI; ui != nil {
		out.Ui = &PluginManifestUI{Icon: optionalString(ui.Icon), Route: optionalString(ui.Route), CreateRoute: optionalString(ui.CreateRoute), Label: optionalString(ui.Label), LabelPlural: optionalString(ui.LabelPlural)}
	}
	return out
}
