package openapi

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/common"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// Components returns the schemas of v as kin-openapi components.
func Components(v *sdkmanifest.RawSchema) (*openapi3.Components, error) {
	full := map[string]any{
		"openapi": "3.0.0",
		"components": map[string]any{
			"schemas": v.AsOpenAPI3SchemasMap(),
		},
	}
	raw, err := json.Marshal(full)
	if err != nil {
		return nil, err
	}
	loader := openapi3.NewLoader()
	oT, err := loader.LoadFromData(raw)
	if err != nil {
		return nil, err
	}
	return oT.Components, nil
}

// KubeDefinitions converts v into a map of reference string to common.OpenAPIDefinition objects, suitable for use with kubernetes API server code.
// It uses the provided schema.GroupVersionKind and pkgPrefix for naming of the kind and for reference naming. The map output will look something like:
//
//	"<pkgPrefix>.<kind>": {...},
//	"<pkgPrefix>.<kind>List": {...},
//	"<pkgPrefix>.<kind>Spec": {...}, // ...etc. for all other resources
//
// If you wish to exclude a field from your kind's object, ensure that the field name begins with a `#`, which will be treated as a definition.
// Definitions are included in the returned map as types, but are not included as fields (alongside "spec","status", etc.) in the kind object.
// When secureValues are provided, a secure object property is added with an optional InlineSecureValue property for each key.
//
// Open maps declared with additionalProperties: true, {}, or {"type":"object"}
// also get x-kubernetes-preserve-unknown-fields, and keep their additionalProperties.
// Constrained value schemas are retained.
// Vendor x- extensions are preserved as metadata. Kubernetes and Grafana
// extensions are handled individually because they can affect server behavior.
//
// It will error if the underlying schema cannot be parsed as valid openAPI.
//
//nolint:funlen
func KubeDefinitions(v *sdkmanifest.RawSchema, gvk schema.GroupVersionKind, ref common.ReferenceCallback, pkgPrefix string, secureValues ...sdkmanifest.ManifestVersionKindSecureValue) (map[string]common.OpenAPIDefinition, error) {
	// Convert the kin-openapi to kube-openapi
	oapi, err := Components(v)
	if err != nil {
		return nil, fmt.Errorf("error converting OpenAPI Schema: %w", err)
	}
	result := make(map[string]common.OpenAPIDefinition)

	// Get the kind object, strip out the metadata field if present, and format it correctly for k8s
	// The key for the kind could be the Kind or "<anystring>.<Kind>"
	var kindSchema *openapi3.SchemaRef
	kindSchemaKey := ""
	for k := range oapi.Schemas {
		if strings.EqualFold(k, gvk.Kind) {
			kindSchema = oapi.Schemas[k]
			kindSchemaKey = k
			break
		}
	}
	// Prefer the unqualified kind over shared definitions with the same suffix.
	if kindSchema == nil {
		for k := range oapi.Schemas {
			parts := strings.Split(k, ".")
			if len(parts) > 1 && strings.EqualFold(parts[len(parts)-1], gvk.Kind) {
				kindSchema = oapi.Schemas[k]
				kindSchemaKey = k
				break
			}
		}
	}
	if kindSchema == nil {
		return nil, fmt.Errorf("unable to locate openAPI definition for kind %s", gvk.Kind)
	}
	if len(kindSchema.Value.AllOf) > 0 || len(kindSchema.Value.AnyOf) > 0 || len(kindSchema.Value.OneOf) > 0 || kindSchema.Value.Not != nil {
		return nil, fmt.Errorf("anyOf, allOf, oneOf, and not are unsupported for the kind's root schema (kind %s)", gvk.Kind)
	}
	// Prefix all the refs the same way
	// Name the schema as <pkgPrefix>.<Kind><schema>
	// This ensures no conflicts when merging with other OpenAPI defs later
	refKey := sdkmanifest.KubeOpenAPIReferenceReplacerFunc(pkgPrefix, gvk)

	// Construct the new kind based on this entry
	kindProp := spec.Schema{
		Description: "Kind is a string value representing the REST resource this object represents. Servers may infer this from the endpoint the client submits requests to. Cannot be updated. In CamelCase. More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#types-kinds",
		Type:        []string{"string"},
		Format:      "",
	}
	apiVersionProp := spec.Schema{
		Description: "APIVersion defines the versioned schema of this representation of an object. Servers should convert recognized schemas to the latest internal value, and may reject unrecognized values. More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#resources",
		Type:        []string{"string"},
		Format:      "",
	}

	// kind must always be present, partially declare it here so we can add subresources and dependencies as we iterate through them
	kind := common.OpenAPIDefinition{
		Schema: spec.Schema{
			SchemaProps: spec.SchemaProps{
				Type: []string{"object"},
				Properties: map[string]spec.Schema{
					"kind":       kindProp,
					"apiVersion": apiVersionProp,
					"metadata": {
						SchemaProps: spec.SchemaProps{
							Default: map[string]any{},
							Ref:     ref(metav1.ObjectMeta{}.OpenAPIModelName()),
						},
					},
				},
				Required: []string{"kind", "apiVersion", "metadata"},
			},
		},
		Dependencies: make([]string, 0),
	}
	kind.Dependencies = append(kind.Dependencies, metav1.ObjectMeta{}.OpenAPIModelName())
	copySchemaVendorExtensions(&kind.Schema, kindSchema.Value.Extensions)
	// Add the non-metadata properties
	for k, v := range kindSchema.Value.Properties {
		if k == "metadata" || k == "apiVersion" || k == "kind" {
			continue
		}
		sch, deps := oapi3SchemaToKubeSchema(v, ref, gvk, refKey)
		kind.Schema.Properties[k] = sch
		kind.Dependencies = append(kind.Dependencies, deps...)
		if k == "spec" {
			kind.Schema.Required = append(kind.Schema.Required, k)
		}
	}

	if len(secureValues) > 0 {
		kind.Schema.Properties["secure"] = sdkmanifest.SecureValuesOpenAPISchema(secureValues)
	}

	// For each schema, create an entry in the result
	for k, s := range oapi.Schemas {
		if k == kindSchemaKey {
			continue
		}
		key := refKey(k)
		sch, deps := oapi3SchemaToKubeSchema(s, ref, gvk, refKey)
		// sort dependencies for consistent output
		slices.Sort(deps)
		result[key] = common.OpenAPIDefinition{
			Schema:       sch,
			Dependencies: deps,
		}
	}
	// sort dependencies for consistent output
	slices.Sort(kind.Dependencies)

	// add the kind object to our result map
	result[fmt.Sprintf("%s.%s", pkgPrefix, gvk.Kind)] = kind
	// add the kind list object to our result map (static object type based on the kind object)
	result[fmt.Sprintf("%s.%sList", pkgPrefix, gvk.Kind)] = common.OpenAPIDefinition{
		Schema: spec.Schema{
			SchemaProps: spec.SchemaProps{
				Type: []string{"object"},
				Properties: map[string]spec.Schema{
					"kind":       kindProp,
					"apiVersion": apiVersionProp,
					"metadata": {
						SchemaProps: spec.SchemaProps{
							Default: map[string]any{},
							Ref:     ref(metav1.ListMeta{}.OpenAPIModelName()),
						},
					},
					"items": {
						SchemaProps: spec.SchemaProps{
							Type: []string{"array"},
							Items: &spec.SchemaOrArray{
								Schema: &spec.Schema{
									Default: map[string]any{},
									Ref:     ref(fmt.Sprintf("%s.%s", pkgPrefix, gvk.Kind)),
								},
							},
						},
					},
				},
				Required: []string{"metadata", "items"},
			},
		},
		Dependencies: []string{
			metav1.ListMeta{}.OpenAPIModelName(), fmt.Sprintf("%s.%s", pkgPrefix, gvk.Kind)},
	}

	return result, nil
}

// oapi3SchemaToKubeSchema converts a SchemaRef into a spec.Schema and its dependencies.
// It requires a ReferenceCallback for creating any references, and uses the gvk to rename references as "<group>/<version>.<reference>"
//
//nolint:funlen,unparam
func oapi3SchemaToKubeSchema(sch *openapi3.SchemaRef, ref common.ReferenceCallback, gvk schema.GroupVersionKind, refReplacer func(string) string) (resSchema spec.Schema, dependencies []string) {
	if sch.Ref != "" {
		// Reformat the ref to use the path derived from the GVK
		schRef := refReplacer(strings.TrimPrefix(sch.Ref, "#/components/schemas/"))
		return spec.Schema{
			Ref: ref(schRef),
		}, []string{schRef}
	}
	if sch.Value == nil {
		// Not valid
		return spec.Schema{}, []string{}
	}
	dependencies = make([]string, 0)
	resSchema = spec.Schema{
		Type:        sch.Value.Type.Slice(),
		Format:      sch.Value.Format,
		Description: sch.Value.Description,
		Default:     sch.Value.Default,
		Minimum:     sch.Value.Min,
		Maximum:     sch.Value.Max,
		MultipleOf:  sch.Value.MultipleOf,
		Pattern:     sch.Value.Pattern,
		UniqueItems: sch.Value.UniqueItems,
		Required:    sch.Value.Required,
		Enum:        sch.Value.Enum,
		Title:       sch.Value.Title,
		Nullable:    sch.Value.Nullable,
	}
	applySchemaLimits(&resSchema, sch.Value)
	copySchemaVendorExtensions(&resSchema, sch.Value.Extensions)
	// AdditionalProperties
	if sch.Value.AdditionalProperties.Has != nil {
		resSchema.AdditionalProperties = &spec.SchemaOrBool{
			Allows: *sch.Value.AdditionalProperties.Has,
		}
	}
	if sch.Value.AdditionalProperties.Schema != nil {
		s, deps := oapi3SchemaToKubeSchema(sch.Value.AdditionalProperties.Schema, ref, gvk, refReplacer)
		resSchema.AdditionalProperties = &spec.SchemaOrBool{
			Allows: true,
			Schema: &s,
		}
		dependencies = updateDependencies(dependencies, deps)
	}
	// Publish open objects with x-kubernetes-preserve-unknown-fields, and keep
	// additionalProperties alongside it: the extension is what keeps unknown
	// fields when pruning, while consumers that read the OpenAPI document, such as
	// client generators, only look at additionalProperties. Inspect the input so
	// that rewriting an inner map does not make its parent look empty.
	if isOpenAdditionalProperties(sch.Value.AdditionalProperties) {
		resSchema.AddExtension(extKubernetesPreserveUnknownFields, true)
	}
	// Explicit preservation does not replace a schema for known map values.
	if preserve, ok := sch.Value.Extensions[extKubernetesPreserveUnknownFields].(bool); ok && preserve {
		resSchema.AddExtension(extKubernetesPreserveUnknownFields, true)
	}

	// AllOf, AnyOf, OneOf, Not
	if sch.Value.AllOf != nil {
		resSchema.AllOf = make([]spec.Schema, 0)
		for _, v := range sch.Value.AllOf {
			s, deps := oapi3SchemaToKubeSchema(v, ref, gvk, refReplacer)
			resSchema.AllOf = append(resSchema.AllOf, s)
			dependencies = updateDependencies(dependencies, deps)
		}
	}
	if sch.Value.AnyOf != nil {
		resSchema.AnyOf = make([]spec.Schema, 0)
		for _, v := range sch.Value.AnyOf {
			s, deps := oapi3SchemaToKubeSchema(v, ref, gvk, refReplacer)
			resSchema.AnyOf = append(resSchema.AnyOf, s)
			dependencies = updateDependencies(dependencies, deps)
		}
	}
	if sch.Value.OneOf != nil {
		resSchema.OneOf = make([]spec.Schema, 0)
		for _, v := range sch.Value.OneOf {
			s, deps := oapi3SchemaToKubeSchema(v, ref, gvk, refReplacer)
			resSchema.OneOf = append(resSchema.OneOf, s)
			dependencies = updateDependencies(dependencies, deps)
		}
	}
	if sch.Value.Not != nil {
		s, deps := oapi3SchemaToKubeSchema(sch.Value.Not, ref, gvk, refReplacer)
		resSchema.Not = &s
		dependencies = updateDependencies(dependencies, deps)
	}

	// Items
	if sch.Value.Items != nil {
		s, deps := oapi3SchemaToKubeSchema(sch.Value.Items, ref, gvk, refReplacer)
		resSchema.Items = &spec.SchemaOrArray{
			Schema: &s,
		}
		dependencies = updateDependencies(dependencies, deps)
	}

	// Properties (recursive evaluation)
	if len(sch.Value.Properties) > 0 {
		resSchema.Properties = make(map[string]spec.Schema)
		for k, v := range sch.Value.Properties {
			s, deps := oapi3SchemaToKubeSchema(v, ref, gvk, refReplacer)
			resSchema.Properties[k] = s
			dependencies = updateDependencies(dependencies, deps)
		}
	}
	// Set to nil if empty
	if len(dependencies) == 0 {
		dependencies = nil
	}
	return resSchema, dependencies
}

// applySchemaLimits copies the min/max length, item, and property limits from an openapi3 schema to a kube schema,
// converting between the differing integer types.
func applySchemaLimits(dst *spec.Schema, src *openapi3.Schema) {
	if src.MinLength != 0 {
		ml := convertUint64(src.MinLength)
		dst.MinLength = &ml
	}
	if src.MaxLength != nil {
		ml := convertUint64(*src.MaxLength)
		dst.MaxLength = &ml
	}
	if src.MinItems != 0 {
		mi := convertUint64(src.MinItems)
		dst.MinItems = &mi
	}
	if src.MaxItems != nil {
		mi := convertUint64(*src.MaxItems)
		dst.MaxItems = &mi
	}
	if src.MinProps != 0 {
		mp := convertUint64(src.MinProps)
		dst.MinProperties = &mp
	}
	if src.MaxProps != nil {
		mp := convertUint64(*src.MaxProps)
		dst.MaxProperties = &mp
	}
}

func copySchemaVendorExtensions(dst *spec.Schema, extensions map[string]any) {
	for name, value := range extensions {
		if isSchemaVendorExtension(name) {
			if dst.Extensions == nil {
				dst.Extensions = make(spec.Extensions)
			}
			// AddExtension drops nil, but null is a valid metadata value.
			dst.Extensions[name] = value
		}
	}
}

func isSchemaVendorExtension(name string) bool {
	return len(name) > len("x-") && strings.HasPrefix(name, "x-") &&
		!strings.HasPrefix(name, "x-kubernetes-") && !strings.HasPrefix(name, "x-grafana-")
}

// isOpenAdditionalProperties recognizes true, {}, and {"type":"object"}.
// Schemas with constraints, defaults, or non-vendor metadata must be retained.
func isOpenAdditionalProperties(ap openapi3.AdditionalProperties) bool {
	if ap.Schema == nil {
		return ap.Has != nil && *ap.Has
	}
	if ap.Schema.Ref != "" || ap.Schema.Value == nil {
		return false
	}
	sub := ap.Schema.Value
	if len(sub.Type.Slice()) > 0 && !sub.Type.Is(openapi3.TypeObject) {
		return false
	}
	// Only the optional object type and opaque vendor metadata may be set.
	// Check a copy so the input schema remains unchanged.
	remainder := *sub
	remainder.Type = nil
	// Opaque metadata must not change whether unknown map values are preserved.
	remainder.Extensions = maps.Clone(remainder.Extensions)
	for name := range remainder.Extensions {
		if isSchemaVendorExtension(name) {
			delete(remainder.Extensions, name)
		}
	}
	if len(remainder.Extensions) == 0 {
		remainder.Extensions = nil
	}
	return reflect.ValueOf(remainder).IsZero()
}

// updateDependencies adds each entry in toAdd to the dependencies slice if absent, and returns the updated slice
func updateDependencies(dependencies []string, toAdd []string) []string {
	for _, dep := range toAdd {
		if !slices.Contains(dependencies, dep) {
			dependencies = append(dependencies, dep)
		}
	}
	return dependencies
}

func convertUint64(i uint64) int64 {
	if i > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(i)
}

const extKubernetesPreserveUnknownFields = "x-kubernetes-preserve-unknown-fields"
