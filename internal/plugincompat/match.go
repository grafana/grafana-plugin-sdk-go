package plugincompat

import (
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginjson"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

// legacyProxyMatch implements the supported subset of Grafana's MatchRoute and
// web.Tree matching: declaration order, one optional outer slash, segment
// parameters, and a final wildcard whose remaining path is URL-unescaped.
// Reference: grafana/grafana, pkg/api/pluginproxy/pluginproxy.go and pkg/web/tree.go.
func legacyProxyMatch(declarations []*pluginjson.Route, method, path string) (int, string, bool) {
	path = strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/")
	parts := strings.Split(path, "/")
	for index, route := range declarations {
		if route.Method != "" && route.Method != "*" && route.Method != method {
			continue
		}
		pattern := strings.Split(strings.TrimSuffix(strings.TrimPrefix(route.Path, "/"), "/"), "/")
		matched := true
		for i, segment := range pattern {
			if i >= len(parts) {
				matched = false
				break
			}
			if segment == "*" && i == len(pattern)-1 {
				rest, err := url.PathUnescape(strings.Join(parts[i:], "/"))
				if err == nil {
					return index, rest, true
				}
				matched = false
				break
			}
			value, err := url.PathUnescape(parts[i])
			if err != nil || (segment != "*" && !strings.HasPrefix(segment, ":") && segment != value) {
				matched = false
				break
			}
		}
		if matched && len(parts) == len(pattern) {
			return index, "", false
		}
	}
	return -1, "", false
}

type legacyProxyProbeHandler struct {
	index int
	route routes.Route
}

func (legacyProxyProbeHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

// verifyLegacyProxyRoutes checks representative requests through the actual
// ServeMux patterns and the proxy forwarding adapter. Probes cover route
// precedence, empty wildcard tails, redirects and trailing slash behavior.
func verifyLegacyProxyRoutes(declarations []*pluginjson.Route, object string, parsed []routes.Route, indices map[*spec3.Operation]int) error {
	if len(declarations) == 0 {
		return nil
	}
	mux := http.NewServeMux()
	root := object + "/proxy/"
	for _, route := range parsed {
		if !strings.HasPrefix(route.Declared, root) {
			continue
		}
		for method, op := range routes.Operations(&route.Operations) {
			index, ok := indices[op]
			if !ok {
				return fmt.Errorf("no plugin.json declaration for %s %s", method, route.Declared)
			}
			mux.Handle(method+" /"+route.Pattern, legacyProxyProbeHandler{index, route})
		}
	}
	probes := []string{""}
	for _, route := range declarations {
		path := strings.TrimSuffix(strings.TrimPrefix(route.Path, "/"), "/")
		segments := strings.Split(path, "/")
		for i, segment := range segments {
			if segment == "*" || strings.HasPrefix(segment, ":") {
				segments[i] = "value"
			}
		}
		filled := strings.Join(segments, "/")
		probes = append(probes, filled, filled+"/", filled+"/child", filled+"/child/", filled+"/child/grandchild")
		if parent, _, ok := strings.Cut(filled, "/"); ok {
			probes = append(probes, parent, parent+"/")
		}
		if parent, _, ok := strings.CutLast(filled, "/"); ok {
			probes = append(probes, parent, parent+"/")
		}
	}
	prefix := strings.NewReplacer("{namespace}", "default", "{name}", "instance").Replace(root)
	for _, probe := range probes {
		for _, method := range legacyMethods {
			// GET answering HEAD is the intentional manifest routing convention.
			if method == http.MethodHead {
				continue
			}
			want, rest, hasRest := legacyProxyMatch(declarations, method, probe)
			request := &http.Request{Method: method, URL: &url.URL{Path: prefix + probe}}
			handler, _ := mux.Handler(request)
			got := -1
			gotRest, gotHasRest := "", false
			if selected, ok := handler.(legacyProxyProbeHandler); ok {
				forwarded, matched := routes.MatchProxyPath(selected.route, request.URL.EscapedPath())
				if matched {
					got = selected.index
					gotRest = forwarded
					gotHasRest = strings.HasSuffix(selected.route.Pattern, "...}")
				}
			}
			if !sameLegacyProxyTarget(declarations, want, got) || rest != gotRest || hasRest != gotHasRest {
				return fmt.Errorf("plugin.json proxy routes: %s %q changes legacy matching or the forwarded wildcard path", method, probe)
			}
		}
	}
	return nil
}

// sameLegacyProxyTarget compares forwarding configuration, not declaration
// identity: equivalent overlapping routes may safely select different entries.
func sameLegacyProxyTarget(declarations []*pluginjson.Route, a, b int) bool {
	if a == b {
		return true
	}
	if a < 0 || b < 0 {
		return false
	}
	return reflect.DeepEqual(declarations[a].ProxyTarget, declarations[b].ProxyTarget)
}
