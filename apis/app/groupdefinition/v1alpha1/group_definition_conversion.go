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
			Kinds:  make([]sdkapp.ManifestVersionKind, len(version.Kinds)),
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

		for kidx, kind := range version.Kinds {
			k := sdkapp.ManifestVersionKind{
				Kind:             kind.Kind,
				Plural:           kind.Kind + "s",
				Resource:         strings.ToLower(kind.Kind) + "s",
				SelectableFields: kind.SelectableFields,
				Scope:            "Namespaced",
			}
			if !kind.Namespaced {
				k.Scope = "Cluster"
			}
			if kind.UserReadable != nil {
				k.UserReadable = *kind.UserReadable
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
						return sdkapp.GroupDefinition{}, fmt.Errorf("health.details for %s: %w", kind.Kind, err)
					}
				}
			}
			if kind.Storage != nil {
				k.Storage = &sdkapp.ManifestVersionKindStorage{ListKeys: kind.Storage.ListKeys}
			}
			k.FixedNames = slices.Clone(kind.FixedNames)
			k.NamingStrategy = namingStrategyToGroupDefinition(kind.NamingStrategy)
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
				adm := sdkapp.AdmissionCapabilities{}
				if kind.Admission.Validation != nil {
					adm.Validation = &sdkapp.ValidationCapability{
						Operations: make([]sdkapp.AdmissionOperation, len(kind.Admission.Validation.Operations)),
					}
					for oidx, op := range kind.Admission.Validation.Operations {
						adm.Validation.Operations[oidx] = sdkapp.AdmissionOperation(op) // TODO: make this case-insensitive?
					}
				}
				if kind.Admission.Mutation != nil {
					adm.Mutation = &sdkapp.MutationCapability{
						Operations: make([]sdkapp.AdmissionOperation, len(kind.Admission.Mutation.Operations)),
					}
					for oidx, op := range kind.Admission.Mutation.Operations {
						adm.Mutation.Operations[oidx] = sdkapp.AdmissionOperation(op) // TODO: make this case-insensitive?
					}
				}
				k.Admission = &adm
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
				if _, ok := toParse[kind.Kind]; !ok && len(toParse) > 0 {
					return sdkapp.GroupDefinition{}, fmt.Errorf("schemas for %v must contain an entry named '%v'", kind.Kind, kind.Kind)
				}

				var err error
				k.Schema, err = sdkapp.VersionSchemaFromMap(toParse, k.Kind)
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
			v.Kinds[kidx] = k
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
			Kinds:  make([]ManifestVersionKind, 0),
		}
		for _, kind := range version.Kinds {
			k := ManifestVersionKind{
				Kind:             kind.Kind,
				Namespaced:       kind.Scope != "Cluster",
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
			k.FixedNames = slices.Clone(kind.FixedNames)
			k.NamingStrategy = namingStrategyFromGroupDefinition(kind.NamingStrategy)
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
				k.Admission = &AdmissionCapabilities{}
				if kind.Admission.Mutation != nil {
					k.Admission.Mutation = &MutationCapability{
						Operations: make([]AdmissionOperation, len(kind.Admission.Mutation.Operations)),
					}
					for i := 0; i < len(kind.Admission.Mutation.Operations); i++ {
						k.Admission.Mutation.Operations[i] = AdmissionOperation(kind.Admission.Mutation.Operations[i])
					}
				}
				if kind.Admission.Validation != nil {
					k.Admission.Validation = &ValidationCapability{
						Operations: make([]AdmissionOperation, len(kind.Admission.Validation.Operations)),
					}
					for i := 0; i < len(kind.Admission.Validation.Operations); i++ {
						k.Admission.Validation.Operations[i] = AdmissionOperation(kind.Admission.Validation.Operations[i])
					}
				}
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
		manifestSpec.Versions = append(manifestSpec.Versions, ver)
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

// kindPermissionsToGroupDefinition converts spec kind permissions to sdkapp.KindPermission, keeping a nil list nil.
