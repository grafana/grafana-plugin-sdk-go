package plugin

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginjson"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

const legacySettingsRoot = "/namespaces/{namespace}/app/{name}"

var legacyMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions}

func legacyAppRoutes(legacy *pluginjson.Plugin) (map[string]spec3.PathProps, error) {
	paths := make(map[string]spec3.PathProps)
	declarations := make(map[*spec3.Operation]int)
	proxyNames := make(map[string]string)
	if legacy.Backend {
		for _, suffix := range []string{"/resources", "/resources/{path:*}"} {
			props := spec3.PathProps{}
			for _, method := range legacyMethods {
				operation := legacyOperation("The plugin's resource response")
				if strings.Contains(suffix, "{") {
					operation.Parameters = []*spec3.Parameter{legacyPathParameter("path")}
				}
				*manifestutil.OperationSlots(&props)[method] = operation
			}
			paths[legacySettingsRoot+suffix] = props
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
		key := legacySettingsRoot + "/proxy" + path
		// Routes of the same shape share the first declaration's parameter
		// names in Grafana, even when later declarations add other methods.
		if _, exists := proxyNames[key]; !exists {
			segments := strings.Split(strings.Trim(route.Path, "/"), "/")
			for n, segment := range segments {
				if segment == "*" {
					segments[n] = "segment_" + strconv.Itoa(n)
					if n == len(segments)-1 {
						segments[n] = "path"
					}
				}
			}
			proxyNames[key] = strings.Join(segments, "/")
		}
		props := paths[key]
		for _, method := range methods {
			slot := manifestutil.OperationSlots(&props)[method]
			if *slot != nil {
				continue // plugin.json uses the first declaration for this path and method.
			}
			operation := legacyOperation("The proxied response")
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
			proxyNames[key+"/"] = proxyNames[key] + "/"
		}
	}
	version := sdkapp.ManifestVersion{
		Name: "v0alpha1", Kinds: []sdkapp.ManifestVersionKind{{Kind: "Settings", Resource: "app", Scope: "Namespaced"}},
		OpenAPI: sdkapp.ManifestVersionOpenAPI{Paths: paths},
	}
	parsed, problems := routes.Parse(version, routes.Options{})
	if len(problems) > 0 {
		return nil, fmt.Errorf("plugin.json routes: %w", problems[0])
	}
	if err := verifyLegacyProxyRoutes(legacy.Routes, parsed, declarations); err != nil {
		return nil, err
	}
	manifestutil.NameSettingsOperations(paths, proxyNames)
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
// are positional so equivalent patterns merge and cannot shadow namespace/name.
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
			name := "param" + strconv.Itoa(i)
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
