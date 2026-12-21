package manifest

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkresource "github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

const (
	OpenAPIExtensionPrefix                   = "x-grafana-app"
	OpenAPIExtensionUsesKubernetesObjectMeta = OpenAPIExtensionPrefix + "-uses-kubernetes-object-metadata"
	OpenAPIExtensionUsesKubernetesListMeta   = OpenAPIExtensionPrefix + "-uses-kubernetes-list-metadata"

	// OpenAPIExtensionAuthzResource and OpenAPIExtensionAuthzSubresource declare, on a route operation,
	// the resource and subresource its access check is made against.
	OpenAPIExtensionAuthzResource    = "x-grafana-declared-authz-resource"
	OpenAPIExtensionAuthzSubresource = "x-grafana-declared-authz-subresource"

	// OpenAPIExtensionAllowMissingParent declares, on a kind subresource route operation, that the
	// route is served even when no object is stored under the name in its path.
	OpenAPIExtensionAllowMissingParent = "x-grafana-allow-missing-parent"

	// OpenAPIExtensionLongRunning declares, on a route operation, that its requests may last as
	// long as a watch, so the host's request timeout does not end them. Its value is a boolean.
	OpenAPIExtensionLongRunning = "x-grafana-long-running"

	// OpenAPIExtensionProxy declares the plugin proxy target of an operation.
	OpenAPIExtensionProxy = "x-grafana-proxy"

	// OpenAPIExtensionAnyMethod declares, on a GET operation, that the route answers every
	// method its path declares no operation for, as an app's open-ended resources routes do.
	// Only the GET operation is published. Its value is a boolean.
	OpenAPIExtensionAnyMethod = "x-grafana-any-method"
)

// VersionOpenAPI holds the routes and reusable components for one API version.
type VersionOpenAPI struct {
	// Paths are relative to the version
	// They do NOT include /apis/{group}/{version}
	Paths map[string]spec3.PathProps `json:"paths,omitempty,omitzero"`
	// Additional schemas and responses referenced by the above paths
	Components ManifestVersionOpenAPIComponents `json:"components,omitzero"`
}

type ManifestVersionOpenAPIComponents struct {
	// Schemas holds reusable Schema Objects
	Schemas map[string]spec.Schema `json:"schemas,omitempty"`

	// Responses holds reusable Responses Objects
	Responses map[string]*spec3.Response `json:"responses,omitempty"`

	// Examples holds reusable Example objects
	Examples map[string]*spec3.Example `json:"examples,omitempty"`
}

// IsZero reports whether there are no paths or reusable components.
func (o VersionOpenAPI) IsZero() bool {
	return len(o.Paths) == 0 && o.Components.IsZero()
}

// IsZero reports whether there are no reusable schemas, responses, or examples.
func (c ManifestVersionOpenAPIComponents) IsZero() bool {
	return len(c.Schemas) == 0 && len(c.Responses) == 0 && len(c.Examples) == 0
}

// KubeOpenAPIReferenceReplacerFunc is used to prefix references in a schema, so that they won't conflict
// with other references in the set of all schemas for a version. It will update a reference key to be
// <pkgPrefix>.<kind><ref>
func KubeOpenAPIReferenceReplacerFunc(pkgPrefix string, gvk schema.GroupVersionKind) func(string) string {
	return func(k string) string {
		ucK := strings.ToUpper(k)
		if len(k) > 1 {
			ucK = strings.ToUpper(k[:1]) + k[1:]
		}
		return fmt.Sprintf("%s.%s%s", pkgPrefix, gvk.Kind, ucK)
	}
}

// SecureValuesOpenAPISchema describes an optional map of inline secure values.
// Only manifest-declared keys are allowed unless a "*" entry enables arbitrary keys.
func SecureValuesOpenAPISchema(values []ManifestVersionKindSecureValue) spec.Schema {
	return secureValuesOpenAPISchema(values, func() spec.Schema {
		return sdkresource.InlineSecureValue{}.OpenAPIDefinition().Schema
	})
}

// SecureValuesOpenAPISchemaWithReference describes secure values using a shared value schema.
// The caller must include the referenced definition in the OpenAPI document.
func SecureValuesOpenAPISchemaWithReference(values []ManifestVersionKindSecureValue, ref spec.Ref) spec.Schema {
	return secureValuesOpenAPISchema(values, func() spec.Schema {
		return spec.Schema{Ref: ref}
	})
}

func secureValuesOpenAPISchema(values []ManifestVersionKindSecureValue, newValueSchema func() spec.Schema) spec.Schema {
	additional := &spec.SchemaOrBool{Allows: false}
	properties := make(map[string]spec.Schema, len(values))
	for _, value := range values {
		valueSchema := newValueSchema()
		if value.Description != "" && valueSchema.Ref.String() != "" {
			valueSchema = spec.Schema{AllOf: []spec.Schema{valueSchema}}
		}
		valueSchema.Description = value.Description
		if value.Key == "*" {
			additional = &spec.SchemaOrBool{Allows: true, Schema: &valueSchema}
			continue
		}
		properties[value.Key] = valueSchema
	}
	return spec.Schema{
		Type: []string{"object"}, Properties: properties,
		AdditionalProperties: additional}
}
