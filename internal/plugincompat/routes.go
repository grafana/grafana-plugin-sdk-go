package plugincompat

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginjson"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

const legacySettingsRoot = "/namespaces/{namespace}/app/{name}"

// legacyObject is the object that plugin.json's routes become subresources of: an app's
// Settings or a data source's DataSource.
type legacyObject struct {
	kind        string
	resource    string
	groupSuffix string
	kinds       func() map[string]sdkmanifest.KindDefinition
}

var (
	appObject        = legacyObject{kind: "Settings", resource: "app", kinds: settingsDefinitions}
	dataSourceObject = legacyObject{kind: "DataSource", resource: "datasources", groupSuffix: ".datasource.grafana.app", kinds: dataSourceDefinitions}
)

func objectFor(pluginType string) (legacyObject, error) {
	switch pluginType {
	case "app":
		return appObject, nil
	case "datasource":
		return dataSourceObject, nil
	}
	return legacyObject{}, fmt.Errorf("plugin.json conversion supports app and datasource plugins, got %q", pluginType)
}

// root is the object's path, which its routes are below.
func (o legacyObject) root() string {
	return "/namespaces/{namespace}/" + o.resource + "/{name}"
}

// group is the API group of the plugin with this ID.
func (o legacyObject) group(id string) string {
	return id + o.groupSuffix
}

// relative returns the paths below the object's root as routes of its kind.
func (o legacyObject) relative(paths map[string]spec3.PathProps) map[string]spec3.PathProps {
	var relative map[string]spec3.PathProps
	for path, props := range paths {
		if rel, ok := strings.CutPrefix(path, o.root()); ok {
			if relative == nil {
				relative = make(map[string]spec3.PathProps)
			}
			relative[rel] = props
		}
	}
	return relative
}

func (o legacyObject) parse(v sdkmanifest.VersionDefinition) ([]routes.Route, []routes.Problem) {
	return routes.Parse(sdkmanifest.GroupDefinition{Versions: []sdkmanifest.VersionDefinition{v}, Kinds: o.kinds()}, v.Name, routes.Options{})
}

var legacyMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions}

// legacyRoutes converts the resource and proxy routes of plugin.json to paths below the
// object's root, and checks that they match requests as Grafana matches plugin.json routes.
// The declared paths replace them.
func legacyRoutes(legacy *pluginjson.Plugin, object legacyObject, declared map[string]spec3.PathProps) (map[string]spec3.PathProps, error) {
	root := object.root()
	paths := make(map[string]spec3.PathProps)
	declarations := make(map[*spec3.Operation]int)
	type proxyPath struct {
		path       string
		parameters []*spec3.Parameter
	}
	byShape := make(map[string]proxyPath)
	if legacy.Backend {
		// A backend serves its resources for every method: one GET operation answers them all.
		for _, suffix := range []string{"/resources", "/resources/{path:*}"} {
			operation := legacyOperation("The plugin's resource response")
			operation.AddExtension(routes.ExtensionAnyMethod, true)
			if strings.Contains(suffix, "{") {
				operation.Parameters = []*spec3.Parameter{legacyPathParameter("path")}
			}
			paths[root+suffix] = spec3.PathProps{Get: operation}
		}
	}
	for i, route := range legacy.Routes {
		if route == nil {
			return nil, fmt.Errorf("plugin.json routes[%d] must be an object", i)
		}
		path, parameters, err := legacyProxyPath(route.Path)
		if err != nil {
			return nil, fmt.Errorf("plugin.json routes[%d]: %w", i, err)
		}
		methods, err := legacyProxyMethods(route.Method)
		if err != nil {
			return nil, fmt.Errorf("plugin.json routes[%d]: %w", i, err)
		}
		// Routes with the same shape share the first declaration's names.
		shape := routeShape(path)
		if first, ok := byShape[shape]; ok {
			path, parameters = first.path, first.parameters
		} else {
			byShape[shape] = proxyPath{path, parameters}
		}
		key := root + "/proxy" + path
		props := paths[key]
		for _, method := range methods {
			slot := manifestutil.OperationSlots(&props)[method]
			if *slot != nil {
				continue // plugin.json uses the first declaration for this path and method.
			}
			operation := legacyOperation("The proxied response")
			operation.Description = "Forwarded by the plugin proxy"
			declarations[operation] = i
			operation.Parameters = parameters
			operation.AddExtension(routes.ExtensionProxy, route.ProxyTarget)
			target, _, err := routes.ProxyTargetFromOperation(operation)
			if err != nil {
				return nil, fmt.Errorf("plugin.json routes[%d]: %w", i, err)
			}
			operation.Extensions[routes.ExtensionProxy] = *target
			*slot = operation
		}
		paths[key] = props
		if !strings.HasSuffix(path, "{path:*}") {
			paths[key+"/"] = props
		}
	}
	version := sdkmanifest.VersionDefinition{
		Name:    "v0alpha1",
		OpenAPI: sdkmanifest.VersionOpenAPI{Paths: paths},
	}
	parsed, problems := object.parse(version)
	if len(problems) > 0 {
		return nil, fmt.Errorf("plugin.json routes: %w", problems[0])
	}
	if err := verifyLegacyProxyRoutes(legacy.Routes, root, parsed, declarations); err != nil {
		return nil, err
	}
	maps.Copy(paths, declared)
	manifestutil.NameSettingsOperations(paths, root)
	return paths, nil
}

func legacyOperation(description string) *spec3.Operation {
	return &spec3.Operation{
		Responses: &spec3.Responses{
			Default: &spec3.Response{Description: description},
		},
	}
}

func legacyPathParameter(name string) *spec3.Parameter {
	return &spec3.Parameter{
		Name: name, In: "path", Required: true, Schema: spec.StringProperty(),
	}
}

// legacyProxyPath accepts literal segments, :parameters and wildcards. Names
// follow the declaration unless reserved by the settings path or already used.
func legacyProxyPath(path string) (string, []*spec3.Parameter, error) {
	path = strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/")
	if path == "" {
		return "", nil, errors.New("proxy path must not be empty")
	}
	segments := strings.Split(path, "/")
	var parameters []*spec3.Parameter
	for i, segment := range segments {
		switch {
		case segment == "*" || strings.HasPrefix(segment, ":"):
			if segment != "*" && !legacyParameterName(segment[1:]) {
				return "", nil, fmt.Errorf("unsupported proxy parameter %q", segment)
			}
			name := segment[1:]
			switch {
			case segment == "*":
				name = "segment_" + strconv.Itoa(i)
			case name[0] >= '0' && name[0] <= '9':
				name = "_" + name // ServeMux wildcard names must be Go identifiers.
			case name == "name" || name == "namespace" || name == "path":
				name += "_"
			}
			for _, p := range parameters {
				if p.Name == name {
					name += "_" + strconv.Itoa(i)
					break
				}
			}
			segments[i] = "{" + name + "}"
			if segment == "*" && i == len(segments)-1 {
				name, segments[i] = "path", "{path:*}"
			}
			parameters = append(parameters, legacyPathParameter(name))
		case segment == "" || segment == "." || segment == ".." || strings.ContainsAny(segment, ":*?(){}\\#% \t\r\n"):
			return "", nil, fmt.Errorf("unsupported proxy path segment %q", segment)
		}
	}
	return "/" + strings.Join(segments, "/"), parameters, nil
}

func legacyParameterName(name string) bool {
	if name == "" || name == "int" || name == "string" {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

func legacyProxyMethods(method string) ([]string, error) {
	if method == "" || method == "*" {
		return slices.DeleteFunc(slices.Clone(legacyMethods), func(m string) bool { return m == http.MethodHead }), nil
	}

	if slices.Contains(legacyMethods, method) {
		return []string{method}, nil
	}
	return nil, fmt.Errorf("unsupported proxy method %q", method)
}
