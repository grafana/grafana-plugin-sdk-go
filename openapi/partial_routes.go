package openapi

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"github.com/getkin/kin-openapi/openapi3"
	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"k8s.io/kube-openapi/pkg/spec3"
)

func addCustomRoutesPartial(doc *spec3.OpenAPI, root string, version sdkapp.ManifestVersion, report func(routes.Problem)) error {
	if report == nil {
		return addCustomRoutes(doc, root, version)
	}
	// Errors in built-in kinds and shared schemas cannot be attributed to a route.
	if err := resolvePartialDocument(doc); err != nil {
		return err
	}
	accepted, problems := routes.Parse(version, routes.Options{ReservedResources: []string{"app"}, UnservedMethods: []string{http.MethodTrace}})
	for _, problem := range problems {
		report(problem)
	}

	// Try the accepted routes together first, preserving references between paths.
	filtered := version
	filtered.OpenAPI.Paths = make(map[string]spec3.PathProps, len(accepted))
	for _, route := range accepted {
		filtered.OpenAPI.Paths[route.Declared] = route.Operations
	}
	if paths, err := partialRouteCandidate(doc, root, filtered); err == nil {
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
			paths, err := partialRouteCandidate(doc, root, one)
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
func partialRouteCandidate(doc *spec3.OpenAPI, root string, version sdkapp.ManifestVersion) (*spec3.Paths, error) {
	raw, err := json.Marshal(version.OpenAPI.Paths, jsonv1.OmitEmptyWithLegacySemantics(true))
	if err != nil {
		return nil, err
	}
	version.OpenAPI.Paths = nil
	if err := json.Unmarshal(raw, &version.OpenAPI.Paths); err != nil {
		return nil, err
	}
	candidate := *doc
	candidate.Paths = &spec3.Paths{Paths: maps.Clone(doc.Paths.Paths)}
	if err := addCustomRoutes(&candidate, root, version); err != nil {
		return nil, err
	}
	if err := resolvePartialDocument(&candidate); err != nil {
		return nil, err
	}
	return candidate.Paths, nil
}

func normalizePartialManifest(manifest *sdkapp.GroupDefinition) *sdkapp.GroupDefinition {
	if manifest == nil {
		return nil
	}
	copy := *manifest
	copy.Versions = slices.Clone(manifest.Versions)
	for i := range copy.Versions {
		copy.Versions[i].Kinds = slices.Clone(copy.Versions[i].Kinds)
		manifestutil.NormalizeRoutes(&copy.Versions[i])
	}
	return &copy
}
