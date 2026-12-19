package openapi

import (
	"encoding/json/v2"
	"fmt"
	"net/http"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

// addKindHealth publishes the diagnostics response envelope with kind-specific
// details. The host invokes CheckHealth; this is not a custom RouteHandler route.
func addKindHealth(doc *spec3.OpenAPI, root, group, version string, kind sdkapp.ManifestVersionKind) error {
	item := resourcePath(kind) + "/{name}"
	if isAppSettings(kind) {
		item = resourcePath(kind) + "/instance"
	}
	if kind.Health != nil && kind.Health.Endpoint != nil && !*kind.Health.Endpoint {
		delete(doc.Paths.Paths, root+item+"/health")
		return nil
	}
	prefix := group + "." + version
	gvk := schema.GroupVersionKind{Group: group, Version: version, Kind: kind.Kind}
	detailsName := sdkapp.KubeOpenAPIReferenceReplacerFunc(prefix, gvk)("HealthCheckDetails")
	declared := kind.Health != nil && kind.Health.Details != nil
	if !declared && isPluginSettings(kind) {
		// Keep Grafana's untyped health contract when no details schema is declared.
		return nil
	}
	if declared {
		components, err := Components(kind.Health.Details)
		if err != nil {
			return fmt.Errorf("health.details for %s: %w", kind.Kind, err)
		}
		if _, ok := components.Schemas["HealthCheckDetails"]; !ok {
			return fmt.Errorf("health.details for %s must contain HealthCheckDetails", kind.Kind)
		}
		refKey := sdkapp.KubeOpenAPIReferenceReplacerFunc(prefix, gvk)
		healthRefKey := func(name string) string {
			if name == "HealthCheckDetails" {
				return detailsName
			}
			return refKey("Health" + name)
		}
		source := map[string]*spec.Schema{}
		for name, definition := range components.Schemas {
			s, _ := oapi3SchemaToKubeSchema(definition, func(name string) spec.Ref { return spec.MustCreateRef("#/components/schemas/" + name) }, gvk, healthRefKey)
			source[healthRefKey(name)] = &s
		}
		details := source[detailsName]
		doc.Components.Schemas[detailsName] = details
		if err := addReferencedSchemas(*details, source, doc.Components.Schemas); err != nil {
			return err
		}
	}
	if !declared && kind.Health == nil {
		return nil
	}
	// Reuse Grafana's existing health envelope, keeping status, code and message.
	raw, err := servedContracts.ReadFile("contracts/app-settings.json")
	if err != nil {
		return err
	}
	var contract routeContract
	if err := json.Unmarshal(raw, &contract); err != nil {
		return err
	}
	result := contract.Schemas["com.github.grafana.grafana.pkg.apis.appplugin.v0alpha1.HealthCheckResult"]
	result.Properties["kind"] = *spec.StringProperty().WithEnum("HealthCheckResult")
	result.Properties["apiVersion"] = *spec.StringProperty().WithEnum(group + "/" + version)
	if declared {
		result.Properties["details"] = *spec.RefSchema("#/components/schemas/" + detailsName)
	} else {
		result.Properties["details"] = spec.Schema{Type: []string{"object"}, AdditionalProperties: &spec.SchemaOrBool{Allows: true}}
	}
	result.AddExtension("x-kubernetes-group-version-kind", []any{map[string]any{"group": group, "version": version, "kind": "HealthCheckResult"}})
	resultName := prefix + "." + kind.Kind + "HealthCheckResult"
	doc.Components.Schemas[resultName] = result
	var params []*spec3.Parameter
	if kind.Scope != "Cluster" {
		params = append(params, &spec3.Parameter{Name: "namespace", In: "path", Required: true, Schema: spec.StringProperty()})
	}
	if !isAppSettings(kind) {
		params = append(params, &spec3.Parameter{Name: "name", In: "path", Required: true, Schema: spec.StringProperty()})
	}
	op := &spec3.Operation{
		OperationId: "get" + kind.Kind + "Health", Tags: []string{kind.Kind}, Description: fmt.Sprintf("Check health of %s", kind.Kind),
		Responses: &spec3.Responses{StatusCodeResponses: map[int]*spec3.Response{
			http.StatusOK: {ResponseProps: spec3.ResponseProps{Description: "OK", Content: map[string]*spec3.MediaType{
				"application/json": {MediaTypeProps: spec3.MediaTypeProps{Schema: spec.RefSchema("#/components/schemas/" + resultName)}},
			}}},
		}},
	}
	op.AddExtension("x-kubernetes-action", "connect")
	op.AddExtension("x-kubernetes-group-version-kind", map[string]any{"group": group, "version": version, "kind": "HealthCheckResult"})
	doc.Paths.Paths[root+item+"/health"] = &spec3.Path{Get: op, Parameters: params}
	return nil
}
