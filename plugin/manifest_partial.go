package plugin

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	sdkapi "github.com/grafana/grafana-plugin-sdk-go/v3/api"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginjson"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"k8s.io/kube-openapi/pkg/spec3"
)

// ManifestRouteProblem identifies a route or operation omitted during partial setup.
// A nonempty Method means only that method was omitted. Path is version-relative;
// legacy decoding errors may instead identify a plugin.json routes[index] entry.
type ManifestRouteProblem struct {
	Group string
	routes.Problem
}

// Error formats a route diagnostic with its API group.
func (p ManifestRouteProblem) Error() string { return p.Group + "/" + p.Problem.Error() }

// ManifestLoadOption configures manifest loading and legacy derivation.
type ManifestLoadOption func(*manifestLoadOptions)

type manifestLoadOptions struct {
	report  func(ManifestRouteProblem)
	partial bool
}

// WithPartialRoutes allows valid routes to load when other routes are invalid.
// report is required and receives every omitted route or method. Structural errors
// still return an error and no manifest. Diagnostics may precede a fatal error.
// Use strict loading (no option) for builds and compatibility checks.
func WithPartialRoutes(report func(ManifestRouteProblem)) ManifestLoadOption {
	return func(options *manifestLoadOptions) { options.partial, options.report = true, report }
}

func manifestOptions(options []ManifestLoadOption) (manifestLoadOptions, error) {
	var result manifestLoadOptions
	for _, option := range options {
		if option == nil {
			return result, errors.New("manifest load option cannot be nil")
		}
		option(&result)
	}
	if result.partial && result.report == nil {
		return result, errors.New("partial routes require a diagnostic callback")
	}
	return result, nil
}

func (o manifestLoadOptions) filter(group string, version *sdkapi.ManifestVersion) error {
	accepted, problems := routes.Parse(*version, routes.Options{})
	if len(problems) == 0 {
		return nil
	}
	if !o.partial {
		errs := make([]error, 0, len(problems))
		for _, problem := range problems {
			errs = append(errs, problem)
		}
		return errors.Join(errs...)
	}
	for _, problem := range problems {
		o.report(ManifestRouteProblem{Group: group, Problem: problem})
	}
	version.OpenAPI.Paths = make(map[string]spec3.PathProps, len(accepted))
	for _, route := range accepted {
		version.OpenAPI.Paths[route.Declared] = route.Operations
	}
	return nil
}

// Check each raw path independently before the GroupDefinition decoder sees it. An
// undecodable path is removed as a unit, so a broken HEAD cannot fall through to GET.
func (o manifestLoadOptions) filterRawPaths(spec map[string]any) {
	group, _ := spec["group"].(string)
	versions, _ := spec["versions"].([]any)
	for _, raw := range versions {
		version, _ := raw.(map[string]any)
		name, _ := version["name"].(string)
		filter := func(paths map[string]any, prefix string) {
			for _, path := range slices.Sorted(maps.Keys(paths)) {
				data, err := json.Marshal(paths[path])
				if err == nil {
					var props *spec3.PathProps
					err = json.Unmarshal(data, &props)
					if err == nil && props == nil {
						err = errors.New("route must be an object")
					}
				}
				if err != nil {
					problem := routes.Problem{Version: name, Path: prefix + path, Reason: err.Error()}
					o.report(ManifestRouteProblem{Group: group, Problem: problem})
					delete(paths, path)
				}
			}
		}
		openapi, _ := version["openapi"].(map[string]any)
		paths, _ := openapi["paths"].(map[string]any)
		// Normalize authoritative modern routes before checking deprecated fields.
		modern := len(paths) > 0
		filter(paths, "")
		legacy, _ := version["routes"].(map[string]any)
		if modern {
			delete(version, "routes")
		} else {
			for _, scope := range []string{"cluster", "namespaced"} {
				old, _ := legacy[scope].(map[string]any)
				prefix := "/"
				if scope == "namespaced" {
					prefix = "/namespaces/{namespace}/"
				}
				filter(old, prefix)
			}
		}
		kinds, _ := version["kinds"].([]any)
		for _, rawKind := range kinds {
			kind, _ := rawKind.(map[string]any)
			if modern {
				delete(kind, "routes")
				continue
			}
			resource, _ := kind["resource"].(string)
			prefix := "/" + resource + "/{name}/"
			if kind["scope"] != "Cluster" {
				prefix = "/namespaces/{namespace}" + prefix
			}
			old, _ := kind["routes"].(map[string]any)
			filter(old, prefix)
		}
	}
}

func derivePartialPluginJSON(reader io.Reader, options manifestLoadOptions) (sdkapi.PluginManifest, error) {
	var document map[string]jsontext.Value
	if err := json.UnmarshalRead(reader, &document); err != nil {
		return sdkapi.PluginManifest{}, err
	}
	var declarations []jsontext.Value
	if raw, ok := document["routes"]; ok {
		if err := json.Unmarshal(raw, &declarations); err != nil {
			return sdkapi.PluginManifest{}, fmt.Errorf("plugin.json routes: %w", err)
		}
	}
	delete(document, "routes")
	raw, err := json.Marshal(document)
	if err != nil {
		return sdkapi.PluginManifest{}, err
	}
	legacy, err := pluginjson.Read(bytes.NewReader(raw))
	if err != nil {
		return sdkapi.PluginManifest{}, err
	}
	result, err := manifestFromPluginJSON(legacy)
	if err != nil {
		return sdkapi.PluginManifest{}, err
	}
	for i, raw := range declarations {
		var route *pluginjson.Route
		err := json.Unmarshal(raw, &route)
		if err == nil && route == nil {
			err = errors.New("route must be an object")
		}
		path := fmt.Sprintf("routes[%d]", i)
		if route != nil {
			path += " (" + strings.TrimSpace(route.Path) + ")"
		}
		if err == nil {
			candidate := *legacy
			candidate.Routes = append(slices.Clone(legacy.Routes), route)
			var next sdkapi.PluginManifest
			next, err = manifestFromPluginJSON(&candidate)
			if err == nil {
				legacy, result = &candidate, next
			}
		}
		if err != nil {
			problem := routes.Problem{Version: "v0alpha1", Path: path, Reason: err.Error()}
			options.report(ManifestRouteProblem{Group: legacy.ID, Problem: problem})
		}
	}
	return result, nil
}
