package openapi

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"k8s.io/kube-openapi/pkg/spec3"
)

func addCustomRoutesPartial(doc *spec3.OpenAPI, root string, version sdkmanifest.VersionDefinition, defs map[string]sdkmanifest.KindDefinition, report func(routes.Problem)) error {
	if report == nil {
		return addCustomRoutes(doc, root, version, defs)
	}
	// Errors in built-in kinds and shared schemas cannot be attributed to a route.
	if err := resolvePartialDocument(doc); err != nil {
		return err
	}
	accepted, problems := routes.Parse(version, routes.Options{Kinds: defs, ReservedResources: []string{"app"}, UnservedMethods: []string{http.MethodTrace}})
	for _, problem := range problems {
		report(problem)
	}

	// Try the accepted routes together first, preserving references between paths.
	filtered := version
	filtered.OpenAPI.Paths = make(map[string]spec3.PathProps, len(accepted))
	for _, route := range accepted {
		filtered.OpenAPI.Paths[route.Declared] = route.Operations
	}
	if paths, err := partialRouteCandidate(doc, root, filtered, defs); err == nil {
		doc.Paths = paths
		return nil
	}
	pending := accepted
	for len(pending) > 0 {
		var deferred []routes.Route
		var failures []routes.Problem
		for _, route := range pending {
			one := version
			one.OpenAPI.Paths = map[string]spec3.PathProps{route.Declared: route.Operations}
			paths, err := partialRouteCandidate(doc, root, one, defs)
			if err != nil {
				deferred = append(deferred, route)
				failures = append(failures, routes.Problem{Version: version.Name, Path: route.Declared, Reason: err.Error()})
				continue
			}
			doc.Paths = paths
		}
		if len(deferred) == len(pending) {
			for _, failure := range failures {
				report(failure)
			}
			break
		}
		// A forward reference may resolve after its target route was accepted.
		pending = deferred
	}
	return nil
}

func resolvePartialDocument(doc *spec3.OpenAPI) error {
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if _, err := openapi3.NewLoader().LoadFromData(raw); err != nil {
		return fmt.Errorf("resolve served OpenAPI references: %w", err)
	}
	return nil
}

// Candidate changes are isolated: rejecting a path must not remove a built-in
// resource route or alter proxy extensions used by a later attempt.
func partialRouteCandidate(doc *spec3.OpenAPI, root string, version sdkmanifest.VersionDefinition, defs map[string]sdkmanifest.KindDefinition) (*spec3.Paths, error) {
	raw, err := json.Marshal(version.OpenAPI.Paths)
	if err != nil {
		return nil, err
	}
	version.OpenAPI.Paths = nil
	if err := json.Unmarshal(raw, &version.OpenAPI.Paths); err != nil {
		return nil, err
	}
	candidate := *doc
	candidate.Paths = &spec3.Paths{Paths: maps.Clone(doc.Paths.Paths)}
	if err := addCustomRoutes(&candidate, root, version, defs); err != nil {
		return nil, err
	}
	if err := resolvePartialDocument(&candidate); err != nil {
		return nil, err
	}
	return candidate.Paths, nil
}
