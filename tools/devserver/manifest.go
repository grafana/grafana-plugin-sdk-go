package devserver

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/openapi"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

// WithManifestFile selects the plugin.api.json displayed by the dev UI.
// It is read on each refresh; a missing file does not prevent plugin debugging.
func WithManifestFile(filename string) Option {
	return func(s *Server) { s.manifestFile = filename }
}

type manifestRunnableView struct {
	Target      string `json:"target"`
	Description string `json:"description"`
}

type manifestProblemView struct {
	Group   string `json:"group"`
	Version string `json:"version"`
	Path    string `json:"path"`
	Method  string `json:"method,omitempty"`
	Reason  string `json:"reason"`
}

type manifestView struct {
	Problems  []manifestProblemView  `json:"problems"`
	Server    bool                   `json:"server"`
	Runnables []manifestRunnableView `json:"runnable"`
	File      string                 `json:"file"`
	Exists    bool                   `json:"exists"`
	ID        string                 `json:"id,omitempty"`
	Name      string                 `json:"name,omitempty"`
	Version   string                 `json:"version,omitempty"`
	Document  jsontext.Value         `json:"document,omitzero"`
	APIs      []manifestAPIView      `json:"apis"`
}
type manifestAPIView struct {
	Rewrite   string             `json:"rewrite,omitempty"`
	Group     string             `json:"group"`
	Version   string             `json:"version"`
	Served    bool               `json:"served"`
	Kinds     []string           `json:"kinds"`
	Endpoints []manifestEndpoint `json:"endpoints"`
}
type manifestEndpoint struct {
	Method   string `json:"method"`
	Path     string `json:"path"`
	Summary  string `json:"summary,omitempty"`
	Category string `json:"category"`
	Tester   string `json:"tester,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Request  any    `json:"request,omitempty"`
}

func (s *Server) handleManifest(w http.ResponseWriter, _ *http.Request) {
	view := manifestView{File: s.manifestFile, APIs: []manifestAPIView{}}
	if s.manifestFile == "" {
		writeJSON(w, http.StatusOK, view)
		return
	}
	raw, err := os.ReadFile(s.manifestFile) // #nosec G304 -- the CLI selects the local manifest.
	if errors.Is(err, os.ErrNotExist) {
		writeJSON(w, http.StatusOK, view)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	report := func(problem plugin.ManifestRouteProblem) {
		view.Problems = append(view.Problems, manifestProblemView{Group: problem.Group, Version: problem.Version, Path: problem.Path, Method: problem.Method, Reason: problem.Reason})
	}
	manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw), plugin.WithPartialRoutes(report))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	view.Exists = true
	view.Server = manifest.Server
	view.Runnables = []manifestRunnableView{}
	for _, task := range manifest.Runnables {
		view.Runnables = append(view.Runnables, manifestRunnableView{Target: task.Target, Description: task.Description})
	}
	view.Document = raw
	view.ID, view.Name, view.Version = manifest.ID, manifest.Title, manifest.Version
	for _, api := range manifest.APIs {
		for _, version := range api.Versions {
			entry, err := describeManifestVersion(api, version, func(problem routes.Problem) { report(plugin.ManifestRouteProblem{Group: api.Group, Problem: problem}) })
			if err != nil {
				writeError(w, http.StatusUnprocessableEntity, err)
				return
			}
			if !manifest.Server {
				for i := range entry.Endpoints {
					endpoint := &entry.Endpoints[i]
					if endpoint.Tester != "" {
						endpoint.Tester, endpoint.Request = "", nil
						endpoint.Reason = "This manifest does not declare a plugin server."
					}
				}
			}
			view.APIs = append(view.APIs, entry)
		}
	}
	writeJSON(w, http.StatusOK, view)
}

func describeManifestVersion(api sdkapp.GroupDefinition, version sdkapp.ManifestVersion, reports ...func(routes.Problem)) (manifestAPIView, error) {
	view := manifestAPIView{Group: api.Group, Version: version.Name, Rewrite: version.Rewrite, Served: version.Served, Kinds: []string{}, Endpoints: []manifestEndpoint{}}
	for _, kind := range version.Kinds {
		view.Kinds = append(view.Kinds, kind.Kind+" ("+kind.Resource+")")
	}
	if !version.Served {
		return view, nil
	}
	options := openapi.BuildOptions{}
	if len(reports) > 0 {
		options.ReportRouteProblem = reports[0]
	}
	doc, err := openapi.Build(&api, version.Name, options)
	if err != nil {
		return view, fmt.Errorf("%s/%s: %w", api.Group, version.Name, err)
	}
	parsed, problems := routes.Parse(version, routes.Options{})
	if len(problems) > 0 && options.ReportRouteProblem == nil {
		return view, problems[0]
	}
	root := "/apis/" + api.Group + "/" + version.Name
	custom := map[string]routes.Route{}
	for _, route := range parsed {
		path := root + "/" + route.SpecPath
		if route.Kind != nil && route.Kind.Resource == "app" && route.Kind.Kind == "Settings" {
			path = strings.Replace(path, "/app/{name}/", "/app/instance/", 1)
		}
		for method := range routes.Operations(&route.Operations) {
			custom[method+" "+path] = route
		}
	}
	for _, path := range slices.Sorted(maps.Keys(doc.Paths.Paths)) {
		props := doc.Paths.Paths[path]
		for _, method := range slices.Sorted(maps.Keys(routes.Operations(&props.PathProps))) {
			op := routes.Operations(&props.PathProps)[method]
			endpoint := manifestEndpoint{Method: method, Path: path, Summary: op.Summary, Category: "API server", Reason: "Requires the external API server."}
			kind := manifestPathKind(root, path, version.Kinds)
			if route, ok := custom[method+" "+path]; ok {
				source := routes.Operations(&route.Operations)[method]
				_, proxy, err := routes.ProxyTargetFromOperation(source)
				if err != nil {
					return view, err
				}
				if proxy {
					endpoint.Category = "Proxy"
					endpoint.Reason = "Executed by Grafana's proxy, not the plugin's gRPC server."
				} else {
					endpoint.Category, endpoint.Tester, endpoint.Reason = "Custom route", "route", ""
					endpoint.Request = routePreset(method, path, api.Group, version.Name, route.Kind)
				}
			} else if kind != nil {
				object := manifestObject(api.Group, version.Name, *kind)
				switch {
				case path == manifestItemPath(root, *kind)+"/health":
					endpoint.Category, endpoint.Tester, endpoint.Reason = "Health", "health", ""
					endpoint.Request = map[string]any{"resourceType": kind.Resource, "resource": object}
				case path == manifestItemPath(root, *kind)+"/query":
					endpoint.Category, endpoint.Tester, endpoint.Reason = "Query", "query", ""
					endpoint.Request = map[string]any{"resourceType": kind.Resource, "resource": object, "queries": []any{map[string]any{"refId": "A", "json": map[string]any{}, "timeRange": map[string]string{"from": "now-1h", "to": "now"}}}}
				case path == manifestItemPath(root, *kind)+"/resources":
					endpoint.Category, endpoint.Tester, endpoint.Reason = "Resource route", "route", ""
					endpoint.Request = routePreset(method, path, api.Group, version.Name, kind)
				default:
					endpoint.Category = "CRUD / API server"
				}
			}
			view.Endpoints = append(view.Endpoints, endpoint)
		}
	}
	view.Endpoints = append(view.Endpoints, manifestRPCEndpoints(api, version)...)
	return view, nil
}

func manifestObject(group, version string, kind sdkapp.ManifestVersionKind) map[string]any {
	name := "example"
	if kind.Resource == "app" && kind.Kind == "Settings" {
		name = "instance"
	} else if len(kind.FixedNames) > 0 {
		name = kind.FixedNames[0]
	}
	meta := map[string]string{"name": name}
	if kind.Scope != "Cluster" {
		meta["namespace"] = "default"
	}
	return map[string]any{"apiVersion": group + "/" + version, "kind": kind.Kind, "metadata": meta, "spec": map[string]any{}}
}
func manifestPathKind(root, path string, kinds []sdkapp.ManifestVersionKind) *sdkapp.ManifestVersionKind {
	for _, kind := range kinds {
		base := root
		if kind.Scope != "Cluster" {
			base += "/namespaces/{namespace}"
		}
		base += "/" + kind.Resource
		if path == base || strings.HasPrefix(path, base+"/") {
			copy := kind
			return &copy
		}
	}
	return nil
}
func routePreset(method, path, group, version string, kind *sdkapp.ManifestVersionKind) map[string]any {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if part == "{namespace}" {
			parts[i] = "default"
		} else if strings.HasPrefix(part, "{") {
			parts[i] = "example"
			if part == "{name}" && kind != nil && len(kind.FixedNames) > 0 {
				parts[i] = kind.FixedNames[0]
			}
		}
	}
	request := map[string]any{"method": method, "path": strings.Join(parts, "/"), "headers": map[string]any{}, "body": ""}
	if kind != nil {
		request["parent"] = manifestObject(group, version, *kind)
	}
	return request
}

func manifestItemPath(root string, kind sdkapp.ManifestVersionKind) string {
	if kind.Scope != "Cluster" {
		root += "/namespaces/{namespace}"
	}
	name := "{name}"
	if kind.Resource == "app" && kind.Kind == "Settings" {
		name = "instance"
	}
	return root + "/" + kind.Resource + "/" + name
}

func manifestRPCEndpoints(api sdkapp.GroupDefinition, version sdkapp.ManifestVersion) []manifestEndpoint {
	endpoints := []manifestEndpoint{}
	for _, kind := range version.Kinds {
		object := manifestObject(api.Group, version.Name, kind)
		if kind.Admission != nil {
			operations := []sdkapp.AdmissionOperation{}
			if kind.Admission.Validation != nil {
				operations = append(operations, kind.Admission.Validation.Operations...)
			}
			if kind.Admission.Mutation != nil {
				operations = append(operations, kind.Admission.Mutation.Operations...)
			}
			if slices.Contains(operations, sdkapp.AdmissionOperationAny) {
				operations = []sdkapp.AdmissionOperation{sdkapp.AdmissionOperationCreate, sdkapp.AdmissionOperationUpdate, sdkapp.AdmissionOperationDelete, sdkapp.AdmissionOperationConnect}
			}
			for _, operation := range slices.Compact(slices.Sorted(slices.Values(operations))) {
				endpoint := manifestEndpoint{Method: "RPC", Path: kind.Kind + " · " + string(operation), Category: "Admission"}
				if operation == sdkapp.AdmissionOperationConnect {
					endpoint.Reason = "CONNECT admission is not supported by the plugin protocol."
				} else {
					request := map[string]any{"operation": operation, "kind": gvk{Group: api.Group, Version: version.Name, Kind: kind.Kind}}
					if operation != sdkapp.AdmissionOperationDelete {
						request["object"] = object
					}
					if operation != sdkapp.AdmissionOperationCreate {
						request["oldObject"] = object
					}
					endpoint.Tester, endpoint.Request = "admission", request
				}
				endpoints = append(endpoints, endpoint)
			}
		}
		if kind.Conversion {
			sourceVersion := version.Name
			for _, other := range api.Versions {
				if other.Name != version.Name && slices.ContainsFunc(other.Kinds, func(k sdkapp.ManifestVersionKind) bool { return k.Kind == kind.Kind }) {
					sourceVersion = other.Name
					break
				}
			}
			object := manifestObject(api.Group, sourceVersion, kind)
			endpoints = append(endpoints, manifestEndpoint{Method: "RPC", Path: kind.Kind + " → " + version.Name, Category: "Conversion", Tester: "conversion", Request: map[string]any{"target": gvk{Group: api.Group, Version: version.Name, Kind: kind.Kind}, "objects": []any{object}}})
		}
	}
	return endpoints
}
