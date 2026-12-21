package openapi

import (
	"encoding/json/v2"
	"fmt"
	"net/http"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

// addKindHealth publishes the diagnostics response envelope with kind-specific
// details. The host invokes CheckHealth; this is not a custom RouteHandler route.
func addKindHealth(doc *spec3.OpenAPI, root string, gvk schema.GroupVersionKind, kind sdkmanifest.KindDefinition) error {
	group, version := gvk.Group, gvk.Version
	health := kind.Versions[version].Health

	item := resourcePath(kind) + "/{name}"
	if isAppSettings(gvk.Kind, kind) {
		item = resourcePath(kind) + "/instance"
	}
	if health != nil && health.Endpoint != nil && !*health.Endpoint {
		delete(doc.Paths.Paths, root+item+"/health")
		return nil
	}
	prefix := group + "." + version

	detailsName := sdkmanifest.KubeOpenAPIReferenceReplacerFunc(prefix, gvk)("HealthCheckDetails")
	declared := health != nil && health.Details != nil
	if !declared && isPluginSettings(gvk.Kind, kind) {
		// Keep Grafana's untyped health contract when no details schema is declared.
		return nil
	}
	if declared {
		components, err := Components(health.Details)
		if err != nil {
			return fmt.Errorf("health.details for %s: %w", gvk.Kind, err)
		}
		if _, ok := components.Schemas["HealthCheckDetails"]; !ok {
			return fmt.Errorf("health.details for %s must contain HealthCheckDetails", gvk.Kind)
		}
		refKey := sdkmanifest.KubeOpenAPIReferenceReplacerFunc(prefix, gvk)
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
	if !declared && health == nil {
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
	resultName := prefix + "." + gvk.Kind + "HealthCheckResult"
	doc.Components.Schemas[resultName] = result
	var params []*spec3.Parameter
	if kind.ClusterScoped == nil {
		params = append(params, &spec3.Parameter{Name: "namespace", In: "path", Required: true, Schema: spec.StringProperty()})
	}
	if !isAppSettings(gvk.Kind, kind) {
		params = append(params, &spec3.Parameter{Name: "name", In: "path", Required: true, Schema: spec.StringProperty()})
	}
	op := &spec3.Operation{
		OperationId: "get" + gvk.Kind + "Health", Tags: []string{gvk.Kind}, Description: fmt.Sprintf("Check health of %s", gvk.Kind),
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
