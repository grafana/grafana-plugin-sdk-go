package devserver

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/openapi"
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
	ScriptWarnings []string               `json:"scriptWarnings,omitempty"`
	Problems       []manifestProblemView  `json:"problems"`
	Server         bool                   `json:"server"`
	Runnables      []manifestRunnableView `json:"runnable"`
	File           string                 `json:"file"`
	Exists         bool                   `json:"exists"`
	ID             string                 `json:"id,omitempty"`
	Name           string                 `json:"name,omitempty"`
	Version        string                 `json:"version,omitempty"`
	Document       jsontext.Value         `json:"document,omitzero"`
	APIs           []manifestAPIView      `json:"apis"`
}
type manifestAPIView struct {
	Rewrite   string             `json:"rewrite,omitempty"`
	Group     string             `json:"group"`
	Version   string             `json:"version"`
	Served    bool               `json:"served"`
	Kinds     []manifestKindView `json:"kinds"`
	Endpoints []manifestEndpoint `json:"endpoints"`
}

// manifestKindView is a kind of a version, for the page to pick a saved object of.
type manifestKindView struct {
	Kind       string `json:"kind"`
	Resource   string `json:"resource"`
	Namespaced bool   `json:"namespaced"`
	// FixedNames are the only names the kind's objects can have, such as an app's settings
	// instance. Saved objects with other names are left out of its list.
	FixedNames []string `json:"fixedNames,omitempty"`
}
type manifestEndpoint struct {
	Method   string `json:"method"`
	Path     string `json:"path"`
	Summary  string `json:"summary,omitempty"`
	Category string `json:"category"`
	Tester   string `json:"tester,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Request  any    `json:"request,omitempty"`
	// Resource is the resource of the kind whose objects the endpoint is on, and Template the
	// path with {namespace} and, for one object, {name}, for the page to fill in.
	Resource string `json:"resource,omitempty"`
	Template string `json:"template,omitempty"`
}

func (s *Server) loadManifestForRequest(w http.ResponseWriter) (*loadedManifest, bool) {
	manifest, err := s.readManifest()
	if err != nil {
		code := http.StatusUnprocessableEntity
		if _, ok := errors.AsType[*os.PathError](err); ok {
			code = http.StatusInternalServerError
		}
		writeError(w, code, err)
		return nil, false
	}
	return manifest, true
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	manifest, ok := s.loadManifestForRequest(w)
	if !ok {
		return
	}
	if manifest == nil {
		writeError(w, http.StatusNotFound, errors.New("no plugin manifest"))
		return
	}
	api, version, err := manifest.findVersion(r.PathValue("group"), r.PathValue("version"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if !version.Served {
		writeError(w, http.StatusNotFound, fmt.Errorf("version %s is not served", version.Name))
		return
	}
	doc, err := openapi.Build(&api.GroupDefinition, version.Name, openapi.BuildOptions{
		PluginID: manifest.ID, PluginVersion: manifest.Version,
		// Skip the same invalid routes listed in Plugin capabilities.
		ReportRouteProblem: func(routes.Problem) {},
	})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleManifest(w http.ResponseWriter, _ *http.Request) {
	view := manifestView{File: s.manifestFile, APIs: []manifestAPIView{}}
	manifest, ok := s.loadManifestForRequest(w)
	if !ok {
		return
	}
	if manifest == nil {
		writeJSON(w, http.StatusOK, view)
		return
	}
	view.Problems = slices.Clone(manifest.problems)
	view.ScriptWarnings = manifest.warnings
	view.Exists = true
	view.Server = manifest.Server
	view.Runnables = []manifestRunnableView{}
	for _, task := range manifest.Runnables {
		view.Runnables = append(view.Runnables, manifestRunnableView{Target: task.Target, Description: task.Description})
	}
	view.Document = manifest.raw
	view.ID, view.Name, view.Version = manifest.ID, manifest.Title, manifest.Version
	names := savedNames(s.resourcesDir)
	for _, api := range manifest.APIs {
		for _, version := range api.Versions {
			entry, err := describeManifestVersion(api, version, names, func(p routes.Problem) {
				view.Problems = append(view.Problems, manifestProblemView{Group: api.Group, Version: p.Version, Path: p.Path, Method: p.Method, Reason: p.Reason})
			})
			if err != nil {
				writeError(w, http.StatusUnprocessableEntity, err)
				return
			}
			if !manifest.Server {
				for i := range entry.Endpoints {
					endpoint := &entry.Endpoints[i]
					if endpoint.Tester != "" && endpoint.Tester != "admission" && endpoint.Tester != "conversion" {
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

// savedNames returns the name of the first saved object of each group and resource in the default
// namespace, or with none there, in any namespace, for the Test buttons' paths.
func savedNames(dir string) map[[2]string]string {
	names := map[[2]string]string{}
	saved, err := readSavedResources(dir)
	if err != nil {
		return names
	}
	inDefault := map[[2]string]bool{}
	for _, o := range saved.Resources {
		key := [2]string{o.Group, o.Resource}
		if o.Error != "" || o.Variant != "" || inDefault[key] {
			continue
		}
		if _, ok := names[key]; !ok || o.Namespace == "default" {
			names[key], inDefault[key] = o.Name, o.Namespace == "default"
		}
	}
	return names
}

func describeManifestVersion(api sdkmanifest.GroupDefinition, version sdkmanifest.VersionDefinition, names map[[2]string]string, reports ...func(routes.Problem)) (manifestAPIView, error) {
	view := manifestAPIView{Group: api.Group, Version: version.Name, Rewrite: version.Rewrite, Served: version.Served, Kinds: []manifestKindView{}, Endpoints: []manifestEndpoint{}}
	for _, kindName := range api.KindNamesForVersion(version.Name) {
		kind := api.Kinds[kindName]
		fixed := kind.FixedNames
		if isPluginSettings(kindName, kind) && kindName == "Settings" {
			fixed = []string{"instance"}
		}
		view.Kinds = append(view.Kinds, manifestKindView{Kind: kindName, Resource: kind.Resource, Namespaced: kind.ClusterScoped == nil, FixedNames: fixed})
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
	parsed, problems := routes.Parse(api, version.Name, routes.Options{})
	if len(problems) > 0 && options.ReportRouteProblem == nil {
		return view, problems[0]
	}
	root := "/apis/" + api.Group + "/" + version.Name
	custom := map[string]routes.Route{}
	for _, route := range parsed {
		path := root + "/" + route.SpecPath
		if route.Kind != nil && route.Kind.Resource == "app" && route.KindName == "Settings" {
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
			kind := manifestPathKind(root, path, view.Kinds)
			endpoint.Resource, endpoint.Template = endpointTemplate(root, path, kind)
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
					endpoint.Category, endpoint.Tester, endpoint.Reason = "Custom route", "http", ""
					endpoint.Request = httpPreset(method, path, kind, names[[2]string{api.Group, endpoint.Resource}], nil)
				}
			} else if kind != nil {
				name := names[[2]string{api.Group, kind.Resource}]
				item := manifestItemPath(root, *kind)
				switch path {
				case item + "/health":
					endpoint.Category, endpoint.Tester, endpoint.Reason = "Health", "http", ""
					endpoint.Request = httpPreset(method, path, kind, name, nil)
				case item + "/query":
					endpoint.Category, endpoint.Tester, endpoint.Reason = "Query", "http", ""
					endpoint.Request = httpPreset(method, path, kind, name, sampleQueryBody())
				case item + "/resources":
					endpoint.Category, endpoint.Tester, endpoint.Reason = "Resource route", "http", ""
					endpoint.Request = httpPreset(method, path, kind, name, nil)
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

func manifestObject(group, version, kindName string, kind sdkmanifest.KindDefinition) map[string]any {
	name := "example"
	if kind.Resource == "app" && kindName == "Settings" {
		name = "instance"
	} else if len(kind.FixedNames) > 0 {
		name = kind.FixedNames[0]
	}
	meta := map[string]string{"name": name}
	if kind.ClusterScoped == nil {
		meta["namespace"] = "default"
	}
	return map[string]any{"apiVersion": group + "/" + version, "kind": kindName, "metadata": meta, "spec": map[string]any{}}
}
func manifestPathKind(root, path string, kinds []manifestKindView) *manifestKindView {
	for _, kind := range kinds {
		base := root
		if kind.Namespaced {
			base += "/namespaces/{namespace}"
		}
		base += "/" + kind.Resource
		if path == base || strings.HasPrefix(path, base+"/") {
			return &kind
		}
	}
	return nil
}

// endpointTemplate returns the resource of the kind an endpoint is on, and the endpoint's path
// with {namespace} and the object's {name} left for the page to fill in, and sample values for
// other parameters.
func endpointTemplate(root, path string, kind *manifestKindView) (string, string) {
	parts := strings.Split(path, "/")
	name := -1
	resource := ""
	if kind != nil {
		resource = kind.Resource
		base := root
		if kind.Namespaced {
			base += "/namespaces/{namespace}"
		}
		base += "/" + kind.Resource
		if strings.HasPrefix(path, base+"/") {
			name = len(strings.Split(base, "/"))
		}
	}
	for i, part := range parts {
		switch {
		case i == name:
			parts[i] = "{name}"
		case part == "{namespace}":
		case strings.HasPrefix(part, "{"):
			parts[i] = "example"
		}
	}
	return resource, strings.Join(parts, "/")
}

// httpPreset is the request a Test button opens: the endpoint's path, with the default namespace,
// a saved object's name or the kind's fixed name, and sample values for other parameters.
func httpPreset(method, path string, kind *manifestKindView, saved string, body any) map[string]any {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		switch {
		case part == "{namespace}":
			parts[i] = "default"
		case part == "{name}":
			parts[i] = "example"
			if kind != nil && itemName(*kind) != "{name}" {
				parts[i] = itemName(*kind)
			} else if saved != "" {
				parts[i] = saved
			}
		case strings.HasPrefix(part, "{"):
			parts[i] = "example"
		}
	}
	request := map[string]any{"method": method, "path": strings.Join(parts, "/")}
	if body != nil {
		request["body"] = body
	}
	return request
}

// itemName is the name in a kind's item path: the app settings' instance, the kind's first fixed
// name, or {name}.
func itemName(kind manifestKindView) string {
	switch {
	case kind.Resource == "app" && kind.Kind == "Settings":
		return "instance"
	case len(kind.FixedNames) > 0:
		return kind.FixedNames[0]
	}
	return "{name}"
}

func manifestItemPath(root string, kind manifestKindView) string {
	if kind.Namespaced {
		root += "/namespaces/{namespace}"
	}
	return root + "/" + kind.Resource + "/" + itemName(kind)
}

func manifestRPCEndpoints(api sdkmanifest.GroupDefinition, version sdkmanifest.VersionDefinition) []manifestEndpoint {
	endpoints := []manifestEndpoint{}
	for _, kindName := range api.KindNamesForVersion(version.Name) {
		kind := api.Kinds[kindName]
		object := manifestObject(api.Group, version.Name, kindName, kind)
		var operations []sdkmanifest.AdmissionOperation
		add := func(h sdkmanifest.AdmissionHook) {
			if _, ok := h.Handler(version.Name); ok {
				operations = append(operations, h.Operations...)
			}
		}
		if kind.Hooks.Mutation != nil {
			add(*kind.Hooks.Mutation)
		}
		for _, h := range kind.Hooks.Validation {
			add(h)
		}
		if len(operations) > 0 {
			if slices.Contains(operations, sdkmanifest.AdmissionOperationAny) {
				operations = []sdkmanifest.AdmissionOperation{sdkmanifest.AdmissionOperationCreate, sdkmanifest.AdmissionOperationUpdate, sdkmanifest.AdmissionOperationDelete, sdkmanifest.AdmissionOperationConnect}
			}
			for _, operation := range slices.Compact(slices.Sorted(slices.Values(operations))) {
				endpoint := manifestEndpoint{Method: "RPC", Path: kindName + " · " + string(operation), Category: "Admission", Resource: kind.Resource}
				if operation == sdkmanifest.AdmissionOperationConnect {
					endpoint.Reason = "CONNECT admission is not supported by the plugin protocol."
				} else {
					request := map[string]any{"operation": operation, "kind": gvk{Group: api.Group, Version: version.Name, Kind: kindName}}
					if operation != sdkmanifest.AdmissionOperationDelete {
						request["object"] = object
					}
					if operation != sdkmanifest.AdmissionOperationCreate {
						request["oldObject"] = object
					}
					endpoint.Tester, endpoint.Request = "admission", request
				}
				endpoints = append(endpoints, endpoint)
			}
		}
		if len(kind.Hooks.Conversions) == 0 {
			continue
		}
		// Include indirect pairs and defaults once each. The converter selects the path.
		for _, source := range api.Versions {
			if _, ok := kind.Versions[source.Name]; !ok || source.Name == version.Name {
				continue
			}
			object := manifestObject(api.Group, source.Name, kindName, kind)
			endpoints = append(endpoints, manifestEndpoint{
				Method: "RPC", Path: kindName + " " + source.Name + " → " + version.Name,
				Category: "Conversion", Resource: kind.Resource, Tester: "conversion",
				Request: map[string]any{"target": gvk{Group: api.Group, Version: version.Name, Kind: kindName}, "objects": []any{object}},
			})
		}
	}
	return endpoints
}
