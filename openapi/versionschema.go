package openapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/common"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// CRDMap returns the schema as a map[string]any where each key is a top-level resource (ex. 'spec', 'status')
// if the kindObjectName provided doesn't exist in the underlying raw openAPI schemas,
// or the schema's references cannot be resolved into a single object, an error will be returned.
func CRDMap(v *app.VersionSchema, kindObjectName string) (map[string]any, error) {
	sch, err := CRDSchema(v, kindObjectName)
	if err != nil {
		return nil, err
	}
	dest := make(map[string]any)
	b, err := json.Marshal(sch.Properties)
	if err != nil {
		return nil, fmt.Errorf("error marshaling CRD OpenAPI Schema: %w", err)
	}
	err = json.Unmarshal(b, &dest)
	if err != nil {
		return nil, fmt.Errorf("error unmarshaling CRD OpenAPI bytes to map[string]any: %w", err)
	}
	return dest, nil
}

// Components returns the schemas of v as kin-openapi components.
func Components(v *app.VersionSchema) (*openapi3.Components, error) {
	full := map[string]any{
		"openapi": "3.0.0",
		"components": map[string]any{
			"schemas": v.AsOpenAPI3SchemasMap(),
		},
	}
	yml, err := yaml.Marshal(full)
	if err != nil {
		return nil, err
	}
	loader := openapi3.NewLoader()
	oT, err := loader.LoadFromData(yml)
	if err != nil {
		return nil, err
	}
	return oT.Components, nil
}

// CRDSchema returns an openapi3.Schema instance for a CRD for the kind.
// References in the schema will be resolved and embedded, and recursive references
// will be converted into empty objects with `x-kubernetes-preserve-unknown-fields: true`.
// The root object for the CRD in the version components is specified by kindObjectName.
// If kindObjectName does not exist in the list of schemas, an error will be returned.
func CRDSchema(v *app.VersionSchema, kindObjectName string) (*openapi3.Schema, error) {
	components, err := Components(v)
	if err != nil {
		return nil, err
	}
	if _, ok := components.Schemas[kindObjectName]; !ok {
		// Unfixed CRD schema parsed, the only way to get here is from parsing CRD schema directly with UnmarshalJSON
		if _, ok := components.Schemas[app.ParsedCRDSchemaKindName]; !ok {
			return ResolveCRDSchema(components, app.ParsedCRDSchemaKindName)
		}
	}
	return ResolveCRDSchema(components, kindObjectName)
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
//
// It will error if the underlying schema cannot be parsed as valid openAPI.
//
//nolint:funlen
func KubeDefinitions(v *app.VersionSchema, gvk schema.GroupVersionKind, ref common.ReferenceCallback, pkgPrefix string, secureValues ...app.ManifestVersionKindSecureValue) (map[string]common.OpenAPIDefinition, error) {
	// Convert the kin-openapi to kube-openapi
	oapi, err := Components(v)
	if err != nil {
		return nil, fmt.Errorf("error converting OpenAPI Schema: %w", err)
	}
	// Check if we have underlying CRD data that hasn't been appropriately labeled
	if crd, ok := oapi.Schemas[app.ParsedCRDSchemaKindName]; ok {
		// If so, assume that the CRD data is the kind we're looking for
		oapi.Schemas[gvk.Kind] = crd
		delete(oapi.Schemas, app.ParsedCRDSchemaKindName)
	}
	result := make(map[string]common.OpenAPIDefinition)

	// Get the kind object, strip out the metadata field if present, and format it correctly for k8s
	// The key for the kind could be the Kind, "<anystring>.<Kind>", or `app.ParsedCRDSchemaKindName` ("__KIND__") (in edge cases)
	var kindSchema *openapi3.SchemaRef
	kindSchemaKey := ""
	for k := range oapi.Schemas {
		if strings.EqualFold(k, gvk.Kind) || k == app.ParsedCRDSchemaKindName {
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
	refKey := app.KubeOpenAPIReferenceReplacerFunc(pkgPrefix, gvk)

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
		kind.Schema.Properties["secure"] = app.SecureValuesOpenAPISchema(secureValues)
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
	// Publish open objects with the same extension as CRDMap, and keep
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

// isOpenAdditionalProperties recognizes true, {}, and {"type":"object"}.
// Schemas with constraints, defaults, or other metadata must be retained.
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
	// Only the optional object type may be set. Check a copy so the input
	// schema remains unchanged.
	remainder := *sub
	remainder.Type = nil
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

// ResolveCRDSchema takes a Components object and a schema name, resolves all $ref references
// and handles recursive references by converting them to objects with x-kubernetes-preserve-unknown-fields set to true.
// It returns the resolved schema and any error encountered.
func ResolveCRDSchema(components *openapi3.Components, schemaName string) (*openapi3.Schema, error) {
	if components == nil || components.Schemas == nil {
		return nil, errors.New("invalid components or schemas")
	}

	sch := components.Schemas[schemaName]
	if sch == nil {
		return nil, fmt.Errorf("schema %s not found", schemaName)
	}
	// remove the 'metadata','kind', and 'apiVersion' properties
	if sch.Value != nil {
		delete(sch.Value.Properties, "metadata")
		delete(sch.Value.Properties, "kind")
		delete(sch.Value.Properties, "apiVersion")
	}

	visited := make(map[string]bool)
	resolved, err := resolveSchema(sch, components, visited)
	if err != nil {
		return nil, err
	}
	// Kubernetes does not permit named properties alongside a typed map.
	// Wildcard secure maps retain their value schema; named-key documentation
	// remains in the manifest and served OpenAPI.
	if secure := resolved.Properties["secure"]; secure != nil && secure.Value != nil && secure.Value.AdditionalProperties.Schema != nil {
		secure.Value.Properties = nil
	}
	return resolved, nil
}

// resolveSchema does three things:
//  1. Resolves any references to be embedded in the schema itself
//  2. Any resolutions that lead to recursion, it replaces with an empty object with `x-kubernetes-preserve-additionl-properties: true`
//  3. Converts `allOf` and `anyOf` into CRD [structural schemas](https://kubernetes.io/blog/2019/06/20/crd-structural-schema/),
//     where the root schema contains all fields in `allOf` and `anyOf`, and `allOf` and `anyOf` are used in `required` discrimintation instead,
//     so as to pass CRD validation logic [seen here](https://github.com/kubernetes/apiextensions-apiserver/blob/master/pkg/apiserver/schema/validation.go#L309)
//
//nolint:gocognit,funlen,gocritic,gocyclo
func resolveSchema(sch *openapi3.SchemaRef, components *openapi3.Components, visitedBefore map[string]bool) (*openapi3.Schema, error) {
	if sch == nil {
		return nil, nil
	}
	// copy visisted so referencing something in multiple places doesn't look like a cycle,
	// it's only a cycle if we visit it multiple times while recursing down
	visited := make(map[string]bool)
	maps.Copy(visited, visitedBefore)

	// If this is a reference, resolve it
	if sch.Ref != "" {
		refName := getRefName(sch.Ref)

		// Check if we've seen this reference before
		if visited[refName] {
			// We've found a cycle, return object with x-kubernetes-preserve-unknown-fields
			return &openapi3.Schema{
				Type:       &openapi3.Types{openapi3.TypeObject},
				Extensions: map[string]any{extKubernetesPreserveUnknownFields: true},
			}, nil
		}

		// Mark this reference as visited
		visited[refName] = true

		// Get the referenced schema
		refSchema := components.Schemas[refName]
		if refSchema == nil {
			return nil, fmt.Errorf("referenced schema %s not found", refName)
		}

		// Create a new visited map for this branch to avoid false positives in parallel branches
		branchVisited := make(map[string]bool)
		maps.Copy(branchVisited, visited)

		// Resolve the referenced schema
		resolved, err := resolveSchema(refSchema, components, branchVisited)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve reference %s: %w", refName, err)
		}

		return resolved, nil
	}

	// Create a new schema to avoid modifying the original
	result := &openapi3.Schema{
		Type:                 sch.Value.Type,
		Format:               sch.Value.Format,
		Description:          sch.Value.Description,
		Default:              sch.Value.Default,
		Example:              sch.Value.Example,
		ExclusiveMin:         sch.Value.ExclusiveMin,
		ExclusiveMax:         sch.Value.ExclusiveMax,
		Min:                  sch.Value.Min,
		Max:                  sch.Value.Max,
		MultipleOf:           sch.Value.MultipleOf,
		MinLength:            sch.Value.MinLength,
		MaxLength:            sch.Value.MaxLength,
		Pattern:              sch.Value.Pattern,
		MinItems:             sch.Value.MinItems,
		MaxItems:             sch.Value.MaxItems,
		UniqueItems:          sch.Value.UniqueItems,
		MinProps:             sch.Value.MinProps,
		MaxProps:             sch.Value.MaxProps,
		Required:             sch.Value.Required,
		Enum:                 sch.Value.Enum,
		Title:                sch.Value.Title,
		AdditionalProperties: sch.Value.AdditionalProperties,
		Nullable:             sch.Value.Nullable,
		ReadOnly:             sch.Value.ReadOnly,
		WriteOnly:            sch.Value.WriteOnly,
		AllOf:                make([]*openapi3.SchemaRef, 0),
		OneOf:                make([]*openapi3.SchemaRef, 0),
		AnyOf:                make([]*openapi3.SchemaRef, 0),
	}

	// Fix additionalProperties being an empty object for what kubernetes CRD's expect (using the `x-kubernetes-preserve-unknown-fields` extension)
	if result.AdditionalProperties.Has != nil || result.AdditionalProperties.Schema != nil {
		if result.AdditionalProperties.Schema != nil {
			resolved, err := resolveSchema(result.AdditionalProperties.Schema, components, visited)
			if err != nil {
				return nil, err
			}
			result.AdditionalProperties.Schema = openapi3.NewSchemaRef("", resolved)

			// if the schema exists, there are no properties in it, and it's either an object or empty type ("additionalProperties":{"type":"object"} or "additionalProperties":{}),
			// set kubernetes' x-kubernetes-preserve-unknown-fields to true and remove the additionalProperties section
			if len(result.AdditionalProperties.Schema.Value.Properties) == 0 && (result.AdditionalProperties.Schema.Value.Type.Is(openapi3.TypeObject) || result.AdditionalProperties.Schema.Value.Type == nil) {
				result.AdditionalProperties.Has = nil
				result.AdditionalProperties.Schema = nil
				if result.Extensions == nil {
					result.Extensions = make(map[string]any)
				}
				result.Extensions[extKubernetesPreserveUnknownFields] = true
			}
		} else if *result.AdditionalProperties.Has {
			// If AdditionalProperties.Schema is nil, then remove AdditionalProperties and set x-kubernetes-preserve-unknown-fields to true
			result.AdditionalProperties.Has = nil
			result.AdditionalProperties.Schema = nil
			if result.Extensions == nil {
				result.Extensions = make(map[string]any)
			}
			result.Extensions[extKubernetesPreserveUnknownFields] = true
		} else {
			result.AdditionalProperties.Has = nil
		}
	}

	// additionalProperties: false alongside properties is not allowed in CRDs
	if result.AdditionalProperties.Has != nil && !*result.AdditionalProperties.Has && len(result.Properties) > 0 {
		result.AdditionalProperties.Has = nil
	}

	// Resolve properties for objects
	if sch.Value.Properties != nil {
		result.Properties = make(map[string]*openapi3.SchemaRef)
		for name, prop := range sch.Value.Properties {
			resolved, err := resolveSchema(prop, components, visited)
			if err != nil {
				return nil, fmt.Errorf("failed to resolve property %s: %w", name, err)
			}
			result.Properties[name] = openapi3.NewSchemaRef("", resolved)
		}
	}

	// Resolve items for arrays
	if sch.Value.Items != nil {
		resolved, err := resolveSchema(sch.Value.Items, components, visited)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve array items: %w", err)
		}
		result.Items = openapi3.NewSchemaRef("", resolved)
	}

	// AllOf, OneOf, and AnyOf need to resolve the schema into a structural one, based on requirements in
	// https://kubernetes.io/blog/2019/06/20/crd-structural-schema/, to pass apiextensions validations
	// https://github.com/kubernetes/apiextensions-apiserver/blob/master/pkg/apiserver/schema/validation.go#L309

	// Preserve negated validation rules, such as description requiring create
	// on an inline secure value.
	if sch.Value.Not != nil {
		resolved, err := resolveSchema(sch.Value.Not, components, visited)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve not schema: %w", err)
		}
		result.Not = openapi3.NewSchemaRef("", resolved)
	}

	// Resolve AllOf schemas
	for _, s := range sch.Value.AllOf {
		resolved, err := resolveSchema(s, components, visited)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve allOf schema: %w", err)
		}

		// Add the required fields to AllOf, rather than the whole schema.
		// An entry with no required fields would only add an empty object to the CRD, so skip it.
		if len(resolved.Required) > 0 {
			result.AllOf = append(result.AllOf, openapi3.NewSchemaRef("", &openapi3.Schema{
				Required: resolved.Required,
			}))
		}
		resolved.Required = nil

		// Keep nested validation rules when lifting the structural fields out
		// of an allOf member, including a referenced shared value schema.
		if len(resolved.AllOf) > 0 || len(resolved.OneOf) > 0 || len(resolved.AnyOf) > 0 || resolved.Not != nil {
			result.AllOf = append(result.AllOf, openapi3.NewSchemaRef("", &openapi3.Schema{
				AllOf: resolved.AllOf,
				OneOf: resolved.OneOf,
				AnyOf: resolved.AnyOf,
				Not:   resolved.Not,
			}))
		}

		// merge schema into existing schema, sans "required" section
		err = mergeSchemas(result, resolved)
		if err != nil {
			return nil, fmt.Errorf("failed to merge anyOf schemas: %w", err)
		}
	}

	// Resolve OneOf schemas
	if len(sch.Value.OneOf) > 0 {
		allRequired := make([]string, 0)
		for _, s := range sch.Value.OneOf {
			allRequired = append(allRequired, s.Value.Required...)
		}

		// CRD structural schemas do not allow per-branch type constraints in oneOf.
		// If there are no required fields to discriminate branches, we cannot rewrite oneOf
		// into structural required/not-required rules. Fall back to schemaless JSON for this field.
		if len(allRequired) == 0 {
			// Clear oneOf/type to avoid non-structural validation failures, preserving compatibility.
			result.OneOf = nil
			result.Type = nil
			if result.Extensions == nil {
				result.Extensions = make(map[string]any)
			}
			result.Extensions[extKubernetesPreserveUnknownFields] = true
			return result, nil
		}

		for _, s := range sch.Value.OneOf {
			resolved, err := resolveSchema(s, components, visited)
			if err != nil {
				return nil, fmt.Errorf("failed to resolve oneOf schema: %w", err)
			}

			// Add the required fields to OneOf, rather than the whole schema
			notReq := make([]*openapi3.SchemaRef, 0)
			for _, v := range allRequired {
				if _, has := resolved.Properties[v]; !has && !slices.Contains(resolved.Required, v) {
					notReq = append(notReq, openapi3.NewSchemaRef("", &openapi3.Schema{
						Required: []string{v},
					}))
				}
			}
			oneOf := openapi3.Schema{
				Required: resolved.Required,
			}
			if len(notReq) > 0 {
				oneOf.Not = openapi3.NewSchemaRef("", &openapi3.Schema{
					AnyOf: notReq,
				})
			}

			result.OneOf = append(result.OneOf, openapi3.NewSchemaRef("", &oneOf))
			resolved.Required = nil

			// merge schema into existing schema, sans "required" section
			err = mergeSchemas(result, resolved)
			if err != nil {
				return nil, fmt.Errorf("failed to merge anyOf schemas: %w", err)
			}
		}
	}

	// Resolve AnyOf schemas
	for _, s := range sch.Value.AnyOf {
		resolved, err := resolveSchema(s, components, visited)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve anyOf schema: %w", err)
		}

		// Add the required fields to AnyOf, rather than the whole schema.
		// An entry with no required fields would only add an empty object to the CRD, so skip it.
		if len(resolved.Required) > 0 {
			result.AnyOf = append(result.AnyOf, openapi3.NewSchemaRef("", &openapi3.Schema{
				Required: resolved.Required,
			}))
		}
		resolved.Required = nil

		// merge schema into existing schema, sans "required" section
		err = mergeSchemas(result, resolved)
		if err != nil {
			return nil, fmt.Errorf("failed to merge anyOf schemas: %w", err)
		}
	}

	return result, nil
}

// mergeSchemas is a naive merge of two schemas, and does not ensure schema validity post-merge
func mergeSchemas(mergeInto, toMerge *openapi3.Schema) error {
	if mergeInto.Type == nil {
		mergeInto.Type = toMerge.Type
	} else {
		for _, typ := range toMerge.Type.Slice() {
			if len(*mergeInto.Type) == 0 || !mergeInto.Type.Permits(typ) {
				newTypes := append(*mergeInto.Type, typ)
				mergeInto.Type = &newTypes
			}
		}
	}

	if len(toMerge.Extensions) > 0 && mergeInto.Extensions == nil {
		mergeInto.Extensions = make(map[string]any)
	}
	for key, val := range toMerge.Extensions {
		if present, ok := mergeInto.Extensions[key]; ok && present != val {
			return fmt.Errorf("extension mismatch for key %s with value %s (existing value %s)", key, val, present)
		}
		mergeInto.Extensions[key] = val
	}

	if toMerge.AdditionalProperties.Has != nil || toMerge.AdditionalProperties.Schema != nil {
		if mergeInto.AdditionalProperties.Schema == nil {
			mergeInto.AdditionalProperties.Schema = toMerge.AdditionalProperties.Schema
		} else if toMerge.AdditionalProperties.Schema != nil {
			err := mergeSchemas(mergeInto.AdditionalProperties.Schema.Value, toMerge.AdditionalProperties.Schema.Value)
			if err != nil {
				return fmt.Errorf("failed to merge additionalProperties schema: %w", err)
			}
		}
		if mergeInto.AdditionalProperties.Has == nil {
			mergeInto.AdditionalProperties.Has = toMerge.AdditionalProperties.Has
		} else if toMerge.AdditionalProperties.Has != nil {
			if !*mergeInto.AdditionalProperties.Has && *toMerge.AdditionalProperties.Has {
				mergeInto.AdditionalProperties.Has = toMerge.AdditionalProperties.Has
			}
		}
	}

	if len(toMerge.Properties) > 0 && mergeInto.Properties == nil {
		mergeInto.Properties = make(map[string]*openapi3.SchemaRef)
	}
	for key := range toMerge.Properties {
		val := toMerge.Properties[key]
		present, exists := mergeInto.Properties[key]
		if !exists {
			mergeInto.Properties[key] = val
			continue
		}

		// If equal types, attempt a merge
		if slices.Equal(*present.Value.Type, *val.Value.Type) {
			err := mergeSchemas(present.Value, val.Value)
			if err != nil {
				return fmt.Errorf("failed to merge properties key %s: %w", key, err)
			}
			mergeInto.Properties[key] = present
			continue
		}

		// Otherwise, error (though this can probably be merged in some cases?)
		return fmt.Errorf("property %s already defined", key)
	}

	if toMerge.Items != nil {
		if mergeInto.Items != nil {
			err := mergeSchemas(mergeInto.Items.Value, toMerge.Items.Value)
			if err != nil {
				return fmt.Errorf("failed to merge items: %w", err)
			}
		} else {
			mergeInto.Items = toMerge.Items
		}
	}

	mergeValidationFields(mergeInto, toMerge)

	return nil
}

// mergeValidationFields copies validation and documentation fields from toMerge into mergeInto,
// but only those which mergeInto doesn't already set itself.
// Without this, constraints such as `enum` are lost when one schema is merged into another,
// for example when a field is expressed as an allOf with a single $ref, which is a common way
// of attaching a default value to a referenced type.
func mergeValidationFields(mergeInto, toMerge *openapi3.Schema) {
	if len(mergeInto.Enum) == 0 {
		mergeInto.Enum = toMerge.Enum
	}
	if mergeInto.Default == nil {
		mergeInto.Default = toMerge.Default
	}
	if mergeInto.Description == "" {
		mergeInto.Description = toMerge.Description
	}
	if mergeInto.Title == "" {
		mergeInto.Title = toMerge.Title
	}
	if mergeInto.Format == "" {
		mergeInto.Format = toMerge.Format
	}
	if mergeInto.Pattern == "" {
		mergeInto.Pattern = toMerge.Pattern
	}
	if mergeInto.Example == nil {
		mergeInto.Example = toMerge.Example
	}
	if mergeInto.Min == nil {
		mergeInto.Min = toMerge.Min
		mergeInto.ExclusiveMin = toMerge.ExclusiveMin
	}
	if mergeInto.Max == nil {
		mergeInto.Max = toMerge.Max
		mergeInto.ExclusiveMax = toMerge.ExclusiveMax
	}
	if mergeInto.MultipleOf == nil {
		mergeInto.MultipleOf = toMerge.MultipleOf
	}
	if mergeInto.MinLength == 0 {
		mergeInto.MinLength = toMerge.MinLength
	}
	if mergeInto.MaxLength == nil {
		mergeInto.MaxLength = toMerge.MaxLength
	}
	if mergeInto.MinItems == 0 {
		mergeInto.MinItems = toMerge.MinItems
	}
	if mergeInto.MaxItems == nil {
		mergeInto.MaxItems = toMerge.MaxItems
	}
	if !mergeInto.UniqueItems {
		mergeInto.UniqueItems = toMerge.UniqueItems
	}
	if mergeInto.MinProps == 0 {
		mergeInto.MinProps = toMerge.MinProps
	}
	if mergeInto.MaxProps == nil {
		mergeInto.MaxProps = toMerge.MaxProps
	}
	if !mergeInto.Nullable {
		mergeInto.Nullable = toMerge.Nullable
	}
}

// getRefName extracts the schema name from a $ref string
func getRefName(ref string) string {
	parts := strings.Split(ref, "/")
	return parts[len(parts)-1]
}
