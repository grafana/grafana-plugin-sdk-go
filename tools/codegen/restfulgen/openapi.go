package restfulgen

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"strings"

	restfulspec "github.com/emicklei/go-restful-openapi/v2"
	"github.com/emicklei/go-restful/v3"
	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"

	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

// OpenAPI describes the same services that the plugin registers with its container.
func OpenAPI(group, version string, services ...*restful.WebService) ([]byte, error) {
	prefix := "/apis/" + group + "/" + version + "/"
	seen := make(map[string]bool)
	byID := make(map[string]restful.Route)
	for _, service := range services {
		if service == nil {
			return nil, fmt.Errorf("nil WebService for %s/%s", group, version)
		}
		for _, route := range service.Routes() {
			if !strings.HasPrefix(route.Path, prefix) {
				return nil, fmt.Errorf("route %q must start with %q", route.Path, prefix)
			}
			key := route.Method + " " + route.Path
			if seen[key] {
				return nil, fmt.Errorf("duplicate route %s", key)
			}
			seen[key] = true
			if _, exists := byID[route.Operation]; exists {
				return nil, fmt.Errorf("duplicate operationId %q on %s", route.Operation, key)
			}
			byID[route.Operation] = route
		}
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("no routes for %s/%s", group, version)
	}

	// Convert Swagger through kin-openapi so body and form parameters are
	// expressed as OpenAPI 3 request bodies.
	swagger := restfulspec.BuildSwagger(restfulspec.Config{WebServices: services})
	data, err := json.Marshal(swagger, jsonv1.DefaultOptionsV1())
	if err != nil {
		return nil, err
	}
	var doc openapi2.T
	if err := json.Unmarshal(data, &doc, jsonv1.DefaultOptionsV1()); err != nil {
		return nil, err
	}
	doc.Info.Title = group
	doc.Info.Version = version
	result, err := openapi2conv.ToV3(&doc)
	if err != nil {
		return nil, err
	}
	// go-restful-openapi exports AddExtension values but only reads tags from
	// Metadata. Copy the SDK's operation metadata without modifying live services.
	for _, path := range result.Paths.Map() {
		for method, op := range path.Operations() {
			route, ok := byID[op.OperationID]
			if !ok || route.Method != method {
				return nil, fmt.Errorf("unexpected exported operation %q", op.OperationID)
			}
			delete(byID, op.OperationID)
			for _, key := range []string{
				routes.ExtensionAuthzResource, routes.ExtensionAuthzSubresource, routes.ExtensionAuthzVerb,
				routes.ExtensionLongRunning, routes.ExtensionAllowMissingParent,
			} {
				if value, ok := route.Metadata[key]; ok {
					if _, exists := op.Extensions[key]; exists {
						return nil, fmt.Errorf("%s declares %s through both Metadata and AddExtension", op.OperationID, key)
					}
					if op.Extensions == nil {
						op.Extensions = make(map[string]any)
					}
					op.Extensions[key] = value
				}
			}
		}
	}
	for id := range byID {
		return nil, fmt.Errorf("go-restful did not export operation %q", id)
	}
	return json.Marshal(result, jsonv1.DefaultOptionsV1())
}
