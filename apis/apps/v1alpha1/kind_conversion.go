package v1alpha1

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

func kindToSDK(name string, kind PluginManifestKindDefinition) (sdkmanifest.KindDefinition, error) {
	d := sdkmanifest.KindDefinition{Resource: kind.Resource}
	if hooks := kind.Hooks; hooks != nil {
		if hooks.Mutation != nil {
			d.Hooks.Mutation = new(admissionToSDK(*hooks.Mutation))
		}
		for _, v := range hooks.Validation {
			d.Hooks.Validation = append(d.Hooks.Validation, admissionToSDK(v))
		}
		for _, rule := range hooks.Conversions {
			if (rule.Source == nil) != (rule.Target == nil) || (rule.Source != nil && (*rule.Source == "" || *rule.Target == "")) {
				return sdkmanifest.KindDefinition{}, fmt.Errorf("conversion %s requires both source and target or neither", name)
			}
			if (rule.Engine == "plugin" || rule.Engine == "noop") && rule.Script != nil {
				return sdkmanifest.KindDefinition{}, fmt.Errorf("%s conversion %s forbids script", rule.Engine, name)
			}
			d.Hooks.Conversions = append(d.Hooks.Conversions, sdkmanifest.ObjectConversion{Source: stringValue(rule.Source), Target: stringValue(rule.Target), Engine: rule.Engine, Description: stringValue(rule.Description), Script: stringValue(rule.Script)})
		}
	}
	if kind.ClusterScoped != nil {
		d.ClusterScoped = &sdkmanifest.ClusterScopedKind{UserReadable: kind.ClusterScoped.UserReadable}
	}
	d.FolderScoped = kind.FolderScoped
	d.FixedNames = slices.Clone(kind.FixedNames)
	d.NamingStrategy = namingStrategyToSDK(kind.NamingStrategy)
	d.Capabilities = capabilitiesToSDK(kind.Capabilities)
	d.Versions = make(map[string]sdkmanifest.VersionedKindDefinition, len(kind.Versions))

	for version, entry := range kind.Versions {
		v, err := versionedKindToSDK(name, entry)
		if err != nil {
			return d, fmt.Errorf("%s/%s: %w", name, version, err)
		}
		d.Versions[version] = v
	}
	return d, nil
}

func kindFromSDK(name string, kind sdkmanifest.KindDefinition) (PluginManifestKindDefinition, error) {
	d := PluginManifestKindDefinition{Resource: kind.Resource}
	// Older PluginManifest readers require plural. Resources are lowercase DNS labels.
	if r := kind.Resource; r != "" {
		d.Plural = new(strings.ToUpper(r[:1]) + r[1:])
	}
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
			d.Hooks.Conversions = append(d.Hooks.Conversions, PluginManifestObjectConversion{
				Source: optionalString(rule.Source), Target: optionalString(rule.Target), Engine: rule.Engine,
				Description: optionalString(rule.Description), Script: optionalString(rule.Script),
			})
		}
	}
	if kind.ClusterScoped != nil {
		d.ClusterScoped = &PluginManifestClusterScopedKind{UserReadable: kind.ClusterScoped.UserReadable}
	}
	d.FolderScoped = kind.FolderScoped
	d.FixedNames = slices.Clone(kind.FixedNames)
	d.NamingStrategy = namingStrategyFromSDK(kind.NamingStrategy)
	d.Capabilities = capabilitiesFromSDK(kind.Capabilities)
	d.Versions = make(map[string]PluginManifestVersionedKindDefinition, len(kind.Versions))

	for version, entry := range kind.Versions {
		v, err := versionedKindFromSDK(name, entry)
		if err != nil {
			return d, fmt.Errorf("%s/%s: %w", name, version, err)
		}
		d.Versions[version] = v
	}
	return d, nil
}

func versionedKindToSDK(name string, kind PluginManifestVersionedKindDefinition) (sdkmanifest.VersionedKindDefinition, error) {
	k := sdkmanifest.VersionedKindDefinition{SelectableFields: kind.SelectableFields, AdditionalPrinterColumns: printerColumnsToSDK(kind.AdditionalPrinterColumns)}

	// Without schemas, or with ones that match the default, the kind has the default schema.
	if kind.Schemas != nil && len(*kind.Schemas) > 0 {
		schema, err := sdkmanifest.RawSchemaFromMap(maps.Clone(map[string]any(*kind.Schemas)), name)
		if err != nil {
			return k, err
		}
		if !schema.IsDefault(name) {
			k.Schema = schema
		}
	}
	if kind.Query != nil {
		k.Query = &sdkmanifest.Query{
			QueryTypes: convertSlice(kind.Query.QueryTypes, func(q PluginManifestQueryType) sdkmanifest.QueryType {
				return sdkmanifest.QueryType{Name: q.Name, Description: stringValue(q.Description), Schema: q.Schema,
					Discriminators: convertSlice(q.Discriminators, func(d PluginManifestQueryDiscriminator) sdkmanifest.QueryDiscriminator {
						return sdkmanifest.QueryDiscriminator(d)
					})}
			}),
			Examples: convertSlice(kind.Query.Examples, func(e PluginManifestQueryExample) sdkmanifest.QueryExample {
				return sdkmanifest.QueryExample{Name: e.Name, Description: stringValue(e.Description), QueryType: stringValue(e.QueryType), SaveModel: e.SaveModel}
			}),
		}
	}
	if kind.Health != nil {
		k.Health = &sdkmanifest.Health{}
		if kind.Health.Details != nil && len(*kind.Health.Details) > 0 {
			k.Health.Details = sdkmanifest.RawSchema(maps.Clone(*kind.Health.Details))
		}
	}

	k.SecureValues = convertSlice(kind.Secure, func(v PluginManifestSecureValue) sdkmanifest.SecureValue {
		return sdkmanifest.SecureValue{Key: v.Key, Description: stringValue(v.Description)}
	})
	k.SearchFields = convertSlice(kind.SearchFields, func(f PluginManifestSearchField) sdkmanifest.SearchField {
		return sdkmanifest.SearchField{
			Name: f.Name, Type: string(f.Type), Path: stringValue(f.Path), Description: stringValue(f.Description),
			Array: f.Array != nil && *f.Array, EmitZeroIfAbsent: f.EmitZeroIfAbsent != nil && *f.EmitZeroIfAbsent,
			Capabilities: convertSlice(f.Capabilities, func(c PluginManifestSearchFieldCapabilities) string { return string(c) }),
		}
	})
	if kind.Embed != nil {
		k.Embed = &sdkmanifest.Embed{Fields: convertSlice(kind.Embed.Fields, func(f PluginManifestEmbedField) sdkmanifest.EmbedField { return sdkmanifest.EmbedField(f) })}
	}
	if len(kind.Routes) > 0 {
		raw, err := json.Marshal(kind.Routes, jsonv1.DefaultOptionsV1())
		if err != nil {
			return k, err
		}
		if err := json.Unmarshal(raw, &k.Routes, jsonv1.DefaultOptionsV1()); err != nil {
			return k, fmt.Errorf("routes: %w", err)
		}
		manifestutil.PreserveOperationExtensions(k.Routes, kind.Routes)
	}
	return k, nil
}

// UnmarshalJSONFrom preserves query numbers when decoding a group directly,
// without going through the plugin manifest reader.
func (q *PluginManifestQuery) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain PluginManifestQuery
	return json.UnmarshalDecode(dec, (*plain)(q), manifestutil.JSONNumbers)
}

// MarshalJSONTo keeps empty query and health objects, which enable their routes.
func (k PluginManifestVersionedKindDefinition) MarshalJSONTo(enc *jsontext.Encoder) error {
	type plain PluginManifestVersionedKindDefinition
	return json.MarshalEncode(enc, plain(k), jsonv1.OmitEmptyWithLegacySemantics(true))
}

func versionedKindFromSDK(name string, kind sdkmanifest.VersionedKindDefinition) (PluginManifestVersionedKindDefinition, error) {
	k := PluginManifestVersionedKindDefinition{SelectableFields: kind.SelectableFields, AdditionalPrinterColumns: printerColumnsFromSDK(kind.AdditionalPrinterColumns)}
	if kind.Query != nil {
		k.Query = &PluginManifestQuery{
			QueryTypes: convertSlice(kind.Query.QueryTypes, func(q sdkmanifest.QueryType) PluginManifestQueryType {
				return PluginManifestQueryType{Name: q.Name, Description: optionalString(q.Description), Schema: q.Schema,
					Discriminators: convertSlice(q.Discriminators, func(d sdkmanifest.QueryDiscriminator) PluginManifestQueryDiscriminator {
						return PluginManifestQueryDiscriminator(d)
					})}
			}),
			Examples: convertSlice(kind.Query.Examples, func(e sdkmanifest.QueryExample) PluginManifestQueryExample {
				return PluginManifestQueryExample{Name: e.Name, Description: optionalString(e.Description), QueryType: optionalString(e.QueryType), SaveModel: e.SaveModel}
			}),
		}
	}
	if kind.Health != nil {
		k.Health = &PluginManifestHealth{}
		if len(kind.Health.Details) > 0 {
			details := PluginManifestRawSchema(kind.Health.Details.AsOpenAPI3SchemasMap())
			k.Health.Details = &details
		}
	}
	// A schema that matches the default is left out.
	if !kind.Schema.IsDefault(name) {
		k.Schemas = new(PluginManifestRawSchema(kind.Schema.AsOpenAPI3SchemasMap()))
	}

	k.Secure = convertSlice(kind.SecureValues, func(v sdkmanifest.SecureValue) PluginManifestSecureValue {
		return PluginManifestSecureValue{Key: v.Key, Description: optionalString(v.Description)}
	})
	k.SearchFields = convertSlice(kind.SearchFields, func(f sdkmanifest.SearchField) PluginManifestSearchField {
		out := PluginManifestSearchField{
			Name: f.Name, Type: PluginManifestSearchFieldType(f.Type), Path: optionalString(f.Path), Description: optionalString(f.Description),
			Capabilities: convertSlice(f.Capabilities, func(c string) PluginManifestSearchFieldCapabilities { return PluginManifestSearchFieldCapabilities(c) }),
		}
		if f.Array {
			out.Array = new(true)
		}
		if f.EmitZeroIfAbsent {
			out.EmitZeroIfAbsent = new(true)
		}
		return out
	})
	if kind.Embed != nil {
		k.Embed = &PluginManifestEmbed{Fields: convertSlice(kind.Embed.Fields, func(f sdkmanifest.EmbedField) PluginManifestEmbedField { return PluginManifestEmbedField(f) })}
	}
	if kind.Routes != nil {
		paths, err := manifestutil.PathsToMap(kind.Routes)
		if err != nil {
			return k, fmt.Errorf("routes: %w", err)
		}
		k.Routes = paths
	}
	return k, nil
}

func namingStrategyToSDK(in *PluginManifestNamingStrategy) *sdkmanifest.NamingStrategy {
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

func namingStrategyFromSDK(in *sdkmanifest.NamingStrategy) *PluginManifestNamingStrategy {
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

func printerColumnsToSDK(columns []PluginManifestAdditionalPrinterColumn) []sdkmanifest.AdditionalPrinterColumn {
	if len(columns) == 0 {
		return nil
	}
	result := make([]sdkmanifest.AdditionalPrinterColumn, len(columns))
	for i, column := range columns {
		result[i] = sdkmanifest.AdditionalPrinterColumn{Name: column.Name, Type: column.Type, JSONPath: column.JsonPath}
		if column.Format != nil {
			result[i].Format = *column.Format
		}
		if column.Description != nil {
			result[i].Description = *column.Description
		}
		if column.Priority != nil {
			result[i].Priority = new(*column.Priority)
		}
	}
	return result
}

func printerColumnsFromSDK(columns []sdkmanifest.AdditionalPrinterColumn) []PluginManifestAdditionalPrinterColumn {
	if len(columns) == 0 {
		return nil
	}
	result := make([]PluginManifestAdditionalPrinterColumn, len(columns))
	for i, column := range columns {
		result[i] = PluginManifestAdditionalPrinterColumn{Name: column.Name, Type: column.Type, JsonPath: column.JSONPath}
		if column.Format != "" {
			result[i].Format = new(column.Format)
		}
		if column.Description != "" {
			result[i].Description = new(column.Description)
		}
		if column.Priority != nil {
			result[i].Priority = new(*column.Priority)
		}
	}
	return result
}
