package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authlib "github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func get() spec3.PathProps { return spec3.PathProps{Get: &spec3.Operation{}} }

func testDefinitions(fixed ...string) map[string]sdkmanifest.KindDefinition {
	return map[string]sdkmanifest.KindDefinition{"Thing": {Plural: "Things", Resource: "things", Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}}, FixedNames: fixed}, "Node": {ClusterScoped: &sdkmanifest.ClusterScopedKind{}, Plural: "Nodes", Resource: "nodes", Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}}, FixedNames: fixed}}
}

func testVersion(paths map[string]spec3.PathProps) sdkmanifest.VersionDefinition {
	return sdkmanifest.VersionDefinition{
		Name:    "v1",
		OpenAPI: sdkmanifest.VersionOpenAPI{Paths: paths},
	}
}

func parseTestVersion(v sdkmanifest.VersionDefinition, kinds map[string]sdkmanifest.KindDefinition, opts Options) ([]Route, []Problem) {
	return Parse(sdkmanifest.GroupDefinition{Versions: []sdkmanifest.VersionDefinition{v}, Kinds: kinds}, v.Name, opts)
}

func TestParseGroupVersion(t *testing.T) {
	group := sdkmanifest.GroupDefinition{
		Group: "example.app", Kinds: testDefinitions(),
		Versions: []sdkmanifest.VersionDefinition{{Name: "v2"}, testVersion(map[string]spec3.PathProps{"search/{id}": get()})},
	}
	group.Kinds["Thing"].Versions["v1"] = sdkmanifest.VersionedKindDefinition{Routes: map[string]spec3.PathProps{"/logs/{path:*}": get()}}
	parsed, problems := Parse(group, "v1", Options{})
	require.Empty(t, problems)
	require.Len(t, parsed, 2)
	got := byDeclared(parsed)
	require.Equal(t, "logs/{path:*}", got["/namespaces/{namespace}/things/{name}/logs/{path:*}"].RequestPath())
	require.Equal(t, "search/{id}", got["/search/{id}"].RequestPath())
	parsed, problems = Parse(group, "v2", Options{})
	require.Empty(t, parsed)
	require.Empty(t, problems)
	_, problems = Parse(group, "v3", Options{})
	require.Len(t, problems, 1)
	require.Equal(t, "v3", problems[0].Version)
}

func byDeclared(routes []Route) map[string]Route {
	out := map[string]Route{}
	for _, r := range routes {
		out[r.Declared] = r
	}
	return out
}

func declaredPaths(routes []Route) []string {
	out := make([]string, 0, len(routes))
	for _, r := range routes {
		out = append(out, r.Declared)
	}
	return out
}

func reasons(problems []Problem) map[string]string {
	out := map[string]string{}
	for _, p := range problems {
		key := p.Path
		if p.Method != "" {
			key = p.Method + " " + key
		}
		out[key] = p.Reason
	}
	return out
}

func TestParseResolvesWhereRoutesMount(t *testing.T) {
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/foobar":                                 get(),
		"/namespaces/{namespace}/foobar":          get(),
		"/namespaces/{namespace}/things/{name}/a": get(),
		"/nodes/{name}/rebuild":                   get(),
	}), testDefinitions(), Options{})
	require.Empty(t, problems)

	got := byDeclared(routes)
	require.Equal(t, Route{
		Declared: "/foobar", Pattern: "foobar", SpecPath: "foobar", Operations: get(),
	}, got["/foobar"])

	namespaced := got["/namespaces/{namespace}/foobar"]
	require.True(t, namespaced.Namespaced)
	require.Equal(t, "foobar", namespaced.RequestPath())
	require.Equal(t, "/namespaces/{namespace}/foobar", namespaced.Declared)
	require.Nil(t, namespaced.Kind)

	sub := got["/namespaces/{namespace}/things/{name}/a"]
	require.Equal(t, "Thing", sub.KindName)
	require.Equal(t, "a", sub.Subresource)
	require.Equal(t, "namespaces/{namespace}/things/{name}/a", sub.Pattern)

	cluster := got["/nodes/{name}/rebuild"]
	require.False(t, cluster.Namespaced)
	require.Equal(t, "Node", cluster.KindName)
}

func TestParseReportsPathsThatCannotBeServed(t *testing.T) {
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/ok":                                   get(),
		"/things":                               get(),
		"/namespaces/{namespace}/things/search": get(),
		"/namespaces/{namespace}/things/{name}": get(),
		"/namespaces/{namespace}/things/{name}/status": get(),
		"/things/{name}/sub":                           get(),
		"/namespaces/{namespace}/nodes/{name}/sub":     get(),
		"/app/thing":            get(),
		"/namespaces/{other}/x": get(),
		"/":                     get(),
		"/v{version}":           get(),
		"/a//b":                 get(),
		"/a/../b":               get(),
		"/ids/{id:[0-9]+}":      get(),
		"/files/{path:*}/more":  get(),
		"/empty":                {},
	}), testDefinitions(), Options{ReservedResources: []string{"app"}})
	require.Equal(t, []string{"/ok"}, declaredPaths(routes))

	require.Equal(t, map[string]string{
		"/things":                                      "shadows the things resource; a kind route must be below things/{name}/",
		"/namespaces/{namespace}/things/search":        "shadows the things resource; a kind route must be below things/{name}/",
		"/namespaces/{namespace}/things/{name}":        "shadows the things resource; a kind route must be below things/{name}/",
		"/namespaces/{namespace}/things/{name}/status": "shadows the status subresource every kind has",
		"/things/{name}/sub":                           "Thing is namespaced, so its routes must be under namespaces/{namespace}",
		"/namespaces/{namespace}/nodes/{name}/sub":     "Node is cluster scoped, so its routes cannot be under namespaces/{namespace}",
		"/app/thing":                                   "shadows the app resource",
		"/namespaces/{other}/x":                        "only a route under namespaces/{namespace}/ may start with namespaces",
		"/":                                            "shadows the version root",
		"/v{version}":                                  "a parameter must be a whole path segment: v{version}",
		"/a//b":                                        "is not a clean path",
		"/a/../b":                                      "is not a clean path",
		"/ids/{id:[0-9]+}":                             "a parameter cannot constrain its value: {id:[0-9]+}",
		"/files/{path:*}/more":                         "only the last segment can match the rest of the path: {path:*}",
		"/empty":                                       "no operation is served",
	}, reasons(problems))
}

// OpenAPI allows parameter names ServeMux does not, so they are renamed for
// matching and published as declared.
func TestParseRenamesParameters(t *testing.T) {
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/flags/{flag-key}/eval":              get(),
		"/namespaces/{namespace}/a/{x}/b/{x}": get(),
		"/dir/":                               get(),
	}), testDefinitions(), Options{})
	require.Empty(t, problems)
	got := byDeclared(routes)
	require.Equal(t, "flags/{p1}/eval", got["/flags/{flag-key}/eval"].Pattern)
	require.Equal(t, "flags/{flag-key}/eval", got["/flags/{flag-key}/eval"].SpecPath)
	require.Equal(t, "namespaces/{namespace}/a/{p3}/b/{p5}", got["/namespaces/{namespace}/a/{x}/b/{x}"].Pattern)
	require.Equal(t, "dir/{$}", got["/dir/"].Pattern, "a trailing slash does not match the subtree")
}

func TestParseRejectsMalformedParameterNames(t *testing.T) {
	for _, segment := range []string{"{}", "{:*}", "{...}", "{{id}}", "{id}{other}", "{}/", "{:*}/", "{...}/", "{{id}}/", "{id}{other}/"} {
		t.Run(segment, func(t *testing.T) {
			accepted, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
				"/files/" + segment: get(),
			}), testDefinitions(), Options{})
			require.Empty(t, accepted)
			require.Len(t, problems, 1)
			require.Contains(t, problems[0].Reason, "a parameter must")
		})
	}
}

// A catch-all can be written in the go-restful form, the ServeMux form, or as
// a final parameter named path, with or without a trailing slash.
func TestParseCatchAll(t *testing.T) {
	for _, declared := range []string{"/files/{path}", "/files/{path:*}", "/files/{path...}", "/files/{path}/", "/files/{path:*}/", "/files/{path...}/", "/namespaces/{namespace}/things/{name}/files/{path}/"} {
		t.Run(declared, func(t *testing.T) {
			accepted, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{declared: get()}), testDefinitions(), Options{})
			require.Empty(t, problems)
			require.Len(t, accepted, 1)
			route := accepted[0]
			require.Regexp(t, `/\{p[0-9]+\.\.\.\}$`, route.Pattern)
			published := strings.ReplaceAll(strings.ReplaceAll(declared, ":*", ""), "...", "")
			require.Equal(t, strings.TrimPrefix(published, "/"), route.SpecPath)
			_, wildcard, _ := strings.Cut(route.Pattern[strings.LastIndex(route.Pattern, "/")+1:], "{")
			parameter := strings.TrimSuffix(wildcard, "...}")
			mux := http.NewServeMux()
			mux.HandleFunc("GET /"+route.Pattern, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Captured-Path", r.PathValue(parameter))
				w.WriteHeader(http.StatusNoContent)
			})
			prefix := strings.Split(declared, "/files/")[0] + "/files/"
			prefix = strings.ReplaceAll(strings.ReplaceAll(prefix, "{namespace}", "ns"), "{name}", "thing")
			for _, suffix := range []string{"", "a", "a/b", "a/b/"} {
				response := httptest.NewRecorder()
				mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, prefix+suffix, nil))
				require.Equal(t, http.StatusNoContent, response.Code, suffix)
				require.Equal(t, suffix, response.Header().Get("Captured-Path"))
			}
		})
	}
}

func TestParseTrailingSlash(t *testing.T) {
	accepted, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/files/{id}":          get(),
		"/files/{id}/":         get(),
		"/literal/":            get(),
		"/middle/{path}/more/": get(),
	}), testDefinitions(), Options{})
	require.Empty(t, problems)
	got := byDeclared(accepted)
	require.Equal(t, "files/{p1}", got["/files/{id}"].Pattern)
	require.Equal(t, "files/{p1}/{$}", got["/files/{id}/"].Pattern)
	require.Equal(t, "literal/{$}", got["/literal/"].Pattern)
	require.Equal(t, "middle/{p1}/more/{$}", got["/middle/{path}/more/"].Pattern)
	for _, route := range accepted {
		require.NotContains(t, route.Pattern, "...")
	}
}

// Paths that match the same requests cannot both be served, so the later one
// is reported against the one it conflicts with. Overlapping paths are fine.
func TestParseConflicts(t *testing.T) {
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/flags/{flag-key}": get(),
		"/flags/{id}":       get(),
		"/items/{id}":       {Get: &spec3.Operation{}, Delete: &spec3.Operation{}},
		"/items/search":     {Post: &spec3.Operation{}},
		"/items/{id}/do":    {Put: &spec3.Operation{}},
	}), testDefinitions(), Options{})
	require.Len(t, routes, 4)
	require.Equal(t, map[string]string{
		"/flags/{id}": "differs from /flags/{flag-key} only in parameter names, which OpenAPI does not allow",
	}, reasons(problems))
}

// OpenAPI does not allow two templated paths that differ only in parameter
// names, even when ServeMux could tell their methods apart. A catch-all is
// published as an ordinary parameter, so it counts as the same shape too.
func TestParseRejectsEquivalentPaths(t *testing.T) {
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/items/{id}":         {Post: &spec3.Operation{}},
		"/items/{name}":       get(),
		"/files/{id}":         get(),
		"/files/{path:*}":     {Put: &spec3.Operation{}},
		"/items/{id}/history": get(),
	}), testDefinitions(), Options{})
	require.ElementsMatch(t, []string{"/files/{id}", "/items/{id}", "/items/{id}/history"}, declaredPaths(routes))
	require.Equal(t, map[string]string{
		"/files/{path:*}": "differs from /files/{id} only in parameter names, which OpenAPI does not allow",
		"/items/{name}":   "differs from /items/{id} only in parameter names, which OpenAPI does not allow",
	}, reasons(problems))
}

// A route rejected partway through registering its methods must not leave the
// ones it registered behind to reject a later, valid route.
func TestParseRollsBackRejectedRoutes(t *testing.T) {
	// In path order: /x/{q}/b registers its GET, then its POST conflicts with
	// /x/a/{p}. Its GET would in turn conflict with /x/~/{r}, which is valid
	// once /x/{q}/b is gone.
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/x/a/{p}": {Post: &spec3.Operation{}},
		"/x/{q}/b": {Get: &spec3.Operation{}, Post: &spec3.Operation{}},
		"/x/~/{r}": get(),
	}), testDefinitions(), Options{})
	require.Equal(t, map[string]string{
		"/x/{q}/b": "matches the same POST requests as /x/a/{p}",
	}, reasons(problems))
	require.Equal(t, []string{"/x/a/{p}", "/x/~/{r}"}, declaredPaths(routes))
}

func TestParseUnservedMethods(t *testing.T) {
	op := &spec3.Operation{}
	version := testVersion(map[string]spec3.PathProps{
		"/mixed":     {Get: op, Options: op, Trace: op},
		"/traceonly": {Trace: op},
	})
	routes, problems := parseTestVersion(version, testDefinitions(), Options{UnservedMethods: []string{http.MethodTrace, http.MethodOptions}})
	require.Len(t, routes, 1)
	require.Equal(t, spec3.PathProps{Get: op}, routes[0].Operations)
	require.Equal(t, map[string]string{
		"TRACE /mixed":     "the method is not served",
		"OPTIONS /mixed":   "the method is not served",
		"TRACE /traceonly": "the method is not served",
		"/traceonly":       "no operation is served",
	}, reasons(problems))
	require.NotNil(t, version.OpenAPI.Paths["/mixed"].Trace, "the manifest is not modified")

	routes, problems = parseTestVersion(version, testDefinitions(), Options{})
	require.Len(t, routes, 2, "without options every method is served")
	require.Empty(t, problems)
}

func TestValidate(t *testing.T) {
	require.NoError(t, Validate(nil, Options{}))
	require.NoError(t, Validate(&sdkmanifest.GroupDefinition{Kinds: testDefinitions(), Versions: []sdkmanifest.VersionDefinition{testVersion(map[string]spec3.PathProps{
		"/ok": get(),
	})}}, Options{}))

	manifest := &sdkmanifest.GroupDefinition{Kinds: testDefinitions(), Versions: []sdkmanifest.VersionDefinition{
		testVersion(map[string]spec3.PathProps{"/things": get()}),
		{Name: "v2", OpenAPI: sdkmanifest.VersionOpenAPI{Paths: map[string]spec3.PathProps{
			"/a/{x}": get(), "/a/{y}": get(),
		}}},
	}}
	err := Validate(manifest, Options{})
	require.EqualError(t, err, "v1 /things: shadows the things resource; a kind route must be below things/{name}/\n"+
		"v2 /a/{y}: differs from /a/{x} only in parameter names, which OpenAPI does not allow")
}

// A path parameter declared on the operation is left alone; only the path is
// rewritten for matching.
func TestParseKeepsDeclaredOperations(t *testing.T) {
	op := &spec3.Operation{
		Parameters: []*spec3.Parameter{{
			Name: "flag-key", In: "path", Required: true, Schema: spec.StringProperty()}}}
	routes, _ := parseTestVersion(testVersion(map[string]spec3.PathProps{"/flags/{flag-key}": {Get: op}}), testDefinitions(), Options{})
	require.Same(t, op, routes[0].Operations.Get)
}

// An operation can declare the access check a request must pass. Without a
// declared verb, the check uses the one the method implies.
func TestParseAuthz(t *testing.T) {
	op := func(ext map[string]any) *spec3.Operation {
		o := &spec3.Operation{}
		for k, v := range ext {
			o.AddExtension(k, v)
		}
		return o
	}
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/namespaces/{namespace}/things/{name}/reconcile": {
			Post: op(map[string]any{ExtensionAuthzResource: "things", ExtensionAuthzSubresource: "reconcile"}),
			Get:  op(map[string]any{ExtensionAuthzResource: "things", ExtensionAuthzVerb: "list"}),
			Put:  op(nil),
		},
		"/report": {
			Get:    op(map[string]any{ExtensionAuthzResource: "reports"}),
			Delete: op(map[string]any{ExtensionAuthzVerb: "delete"}),
			Patch:  op(map[string]any{ExtensionAuthzResource: "reports", ExtensionAuthzVerb: "approve"}),
			Post:   op(map[string]any{ExtensionAuthzResource: 42}),
		},
		"/trace": {Options: op(map[string]any{ExtensionAuthzResource: "reports"})}, // OPTIONS implies no verb
	}), testDefinitions(), Options{})
	got := byDeclared(routes)

	require.Equal(t, map[string]authlib.CheckRequest{
		http.MethodPost: {Verb: "create", Resource: "things", Subresource: "reconcile"},
		http.MethodGet:  {Verb: "list", Resource: "things"},
	}, got["/namespaces/{namespace}/things/{name}/reconcile"].Authz, "an operation without a declaration needs no check")
	require.NotNil(t, got["/namespaces/{namespace}/things/{name}/reconcile"].Operations.Put)

	report := got["/report"]
	require.Equal(t, map[string]authlib.CheckRequest{
		http.MethodGet: {Verb: "get", Resource: "reports"},
	}, report.Authz, "without a declared verb, the one the method implies")
	require.NotContains(t, got, "/trace")
	require.Equal(t, spec3.PathProps{Get: report.Operations.Get}, report.Operations,
		"an operation whose check cannot be read is not served without it")

	require.Equal(t, map[string]string{
		"DELETE /report": "an authz subresource or verb needs x-grafana-declared-authz-resource",
		"PATCH /report":  `x-grafana-declared-authz-verb must be one of get, list, watch, create, update, patch, delete, deletecollection, get_permissions, set_permissions, not "approve"`,
		"POST /report":   "x-grafana-declared-authz-resource must be a non-empty string",
		"OPTIONS /trace": "OPTIONS implies no verb, so x-grafana-declared-authz-verb must be set",
		"/trace":         "no operation is served",
	}, reasons(problems))
}

// Each declared authz extension must be a non-empty string; the subresource
// and verb are checked as the resource is.
func TestParseAuthzExtensionTypes(t *testing.T) {
	op := func(ext map[string]any) spec3.PathProps {
		o := &spec3.Operation{}
		for k, v := range ext {
			o.AddExtension(k, v)
		}
		return spec3.PathProps{Get: o}
	}
	_, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/a": op(map[string]any{ExtensionAuthzResource: "reports", ExtensionAuthzSubresource: 7}),
		"/b": op(map[string]any{ExtensionAuthzResource: "reports", ExtensionAuthzVerb: ""}),
	}), testDefinitions(), Options{})
	require.Equal(t, map[string]string{
		"GET /a": "x-grafana-declared-authz-subresource must be a non-empty string",
		"/a":     "no operation is served",
		"GET /b": "x-grafana-declared-authz-verb must be a non-empty string",
		"/b":     "no operation is served",
	}, reasons(problems))
}

// A declared resource or subresource containing a slash names no real check,
// so the operation is not served.
func TestParseAuthzRejectsSlashes(t *testing.T) {
	op := func(ext map[string]any) spec3.PathProps {
		o := &spec3.Operation{}
		for k, v := range ext {
			o.AddExtension(k, v)
		}
		return spec3.PathProps{Get: o}
	}
	_, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/namespaces/{namespace}/things/{name}/a": op(map[string]any{ExtensionAuthzResource: "things/a"}),
		"/namespaces/{namespace}/things/{name}/b": op(map[string]any{ExtensionAuthzResource: "things", ExtensionAuthzSubresource: "b/c"}),
	}), testDefinitions(), Options{})
	require.Equal(t, map[string]string{
		"GET /namespaces/{namespace}/things/{name}/a": `x-grafana-declared-authz-resource must be a resource name, not "things/a"; declare the subresource in x-grafana-declared-authz-subresource`,
		"/namespaces/{namespace}/things/{name}/a":     "no operation is served",
		"GET /namespaces/{namespace}/things/{name}/b": `x-grafana-declared-authz-subresource must be a single path segment, not "b/c"`,
		"/namespaces/{namespace}/things/{name}/b":     "no operation is served",
	}, reasons(problems))
}

func TestParseKindRouteNeedsASubresource(t *testing.T) {
	_, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/namespaces/{namespace}/things/{name}/": get(),
	}), testDefinitions(), Options{})
	require.Equal(t, map[string]string{
		"/namespaces/{namespace}/things/{name}/": "a kind route needs a subresource below things/{name}/",
	}, reasons(problems))
}

func TestProblemError(t *testing.T) {
	require.Equal(t, "/a: why", Problem{Path: "/a", Reason: "why"}.Error())
	require.Equal(t, "GET /a: why", Problem{Path: "/a", Method: "GET", Reason: "why"}.Error())
	require.Equal(t, "v1 GET /a: why", Problem{Version: "v1", Path: "/a", Method: "GET", Reason: "why"}.Error())
}

// Any method can be one the server does not serve, and the declared name is
// matched without regard to case.
func TestParseUnservedMethodsAnyMethod(t *testing.T) {
	op := &spec3.Operation{}
	all := spec3.PathProps{Get: op, Head: op, Post: op, Put: op, Patch: op, Delete: op, Options: op, Trace: op}
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{"/all": all}), testDefinitions(), Options{
		UnservedMethods: []string{"get", "HEAD", "Post", "put", "patch", "delete", "options", "trace", "CONNECT"},
	})
	require.Empty(t, routes)
	require.Len(t, problems, 9, "each removed method, and the path left with none")
}

// A route that starts with a parameter can match a path the server serves
// itself, whatever the route's other segments: the kinds' list and object
// paths at the version root, and status below an object. So the first segment
// of every route must be a literal.
func TestParseRequiresALiteralFirstSegment(t *testing.T) {
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/{x}":                            get(), // would match the things list
		"/namespaces/{namespace}/{a}/{b}": get(), // would match a thing
		"/{path:*}":                       get(),
		"/namespaces/{namespace}/things/{name}/{action}":  get(), // would match status
		"/namespaces/{namespace}/things/{name}/{path:*}":  get(),
		"/nodes/{name}/{path...}":                         get(),
		"/namespaces/{namespace}/things/{name}/files/{p}": get(),
		"/namespaces/{namespace}/reports/{id}":            get(),
	}), testDefinitions(), Options{})
	require.ElementsMatch(t, []string{
		"/namespaces/{namespace}/things/{name}/files/{p}",
		"/namespaces/{namespace}/reports/{id}",
	}, declaredPaths(routes))
	require.Equal(t, map[string]string{
		"/{x}":                            "a route must start with a literal segment, not {x}",
		"/namespaces/{namespace}/{a}/{b}": "a route must start with a literal segment, not {a}",
		"/{path:*}":                       "a route must start with a literal segment, not {path:*}",
		"/namespaces/{namespace}/things/{name}/{action}": "a kind route's subresource must start with a literal segment, not {action}",
		"/namespaces/{namespace}/things/{name}/{path:*}": "a kind route's subresource must start with a literal segment, not {path:*}",
		"/nodes/{name}/{path...}":                        "a kind route's subresource must start with a literal segment, not {path...}",
	}, reasons(problems))
}

// A GET operation also answers HEAD, so when a path's HEAD operation is
// dropped for an access declaration that cannot be read, its GET goes too:
// otherwise HEAD would be served with GET's check, or with none.
func TestParseMalformedHeadCheckDropsGet(t *testing.T) {
	head := &spec3.Operation{}
	head.AddExtension(ExtensionAuthzVerb, "watch") // a verb without a resource
	post := &spec3.Operation{}
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/report": {Get: &spec3.Operation{}, Head: head, Post: post},
	}), testDefinitions(), Options{})
	require.Len(t, routes, 1)
	require.Equal(t, spec3.PathProps{Post: post}, routes[0].Operations)
	require.Equal(t, map[string]string{
		"HEAD /report": "an authz subresource or verb needs x-grafana-declared-authz-resource",
		"GET /report":  "it would also answer HEAD, whose extensions are invalid",
	}, reasons(problems))
}

func TestParseRejectsEscapedReservedPaths(t *testing.T) {
	for _, path := range []string{
		"/%61pp/config",
		"/%74hings",
		"/%6eodes/{name}",
		"/%6eamespaces/{namespace}/reports",
		"/namespaces/{namespace}/things/{name}/%73tatus",
		"/namespaces/{namespace}/%74hings/{name}/status",
	} {
		t.Run(path, func(t *testing.T) {
			accepted, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{path: get()}), testDefinitions(), Options{
				ReservedResources: []string{"app"},
			})
			require.Empty(t, accepted)
			require.Len(t, problems, 1)
		})
	}
}

func TestParseEscapedKindRoute(t *testing.T) {
	accepted, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/namespaces/{namespace}/%74hings/{name}/%72ebuild": get(),
	}), testDefinitions(), Options{})
	require.Empty(t, problems)
	require.Len(t, accepted, 1)
	route := accepted[0]
	require.True(t, route.Namespaced)
	require.Equal(t, "Thing", route.KindName)
	require.Equal(t, "%72ebuild", route.Subresource)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /"+route.Pattern, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "default", r.PathValue(NamespaceParameter))
		require.Equal(t, "example", r.PathValue(NameParameter))
		w.WriteHeader(http.StatusNoContent)
	})
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/namespaces/default/things/example/rebuild", nil))
	require.Equal(t, http.StatusNoContent, response.Code)
}

func TestParseUnservedHeadDoesNotFallBackToGet(t *testing.T) {
	for _, head := range []*spec3.Operation{nil, {}} {
		version := testVersion(map[string]spec3.PathProps{
			"/report": {Get: &spec3.Operation{}, Head: head, Post: &spec3.Operation{}},
		})
		accepted, problems := parseTestVersion(version, testDefinitions(), Options{UnservedMethods: []string{"head"}})
		require.Len(t, accepted, 1)
		require.Nil(t, accepted[0].Operations.Get)
		require.Nil(t, accepted[0].Operations.Head)
		require.Contains(t, reasons(problems), "GET /report")
		require.NotNil(t, version.OpenAPI.Paths["/report"].Get, "the manifest is not modified")
		mux := probeFor(accepted)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodHead, "/report", nil))
		require.Equal(t, http.StatusMethodNotAllowed, response.Code)
	}
}

// A kind's fixed names are answered by the app, so a route at exactly one is
// allowed where it would otherwise shadow the kind's resource.
func TestParseFixedNames(t *testing.T) {
	t.Run("a route at a fixed name is a route of the version", func(t *testing.T) {
		routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
			"/namespaces/{namespace}/things/current": get(),
		}), testDefinitions("current"), Options{})
		require.Empty(t, problems)
		require.Len(t, routes, 1)
		require.True(t, routes[0].Namespaced)
		require.Equal(t, "things/current", routes[0].RequestPath())
		require.Nil(t, routes[0].Kind, "it is not a route of an object of the kind")
		require.Contains(t, routes[0].Pattern, "namespaces/{namespace}/things/current")
	})

	t.Run("only the kind's own fixed names are allowed", func(t *testing.T) {
		_, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
			"/namespaces/{namespace}/things/other":         get(),
			"/namespaces/{namespace}/things/current/extra": get(),
			"/namespaces/{namespace}/things/{name}":        get(),
		}), testDefinitions("current"), Options{})
		require.Equal(t, map[string]string{
			"/namespaces/{namespace}/things/other":         "shadows the things resource; a kind route must be below things/{name}/",
			"/namespaces/{namespace}/things/current/extra": "shadows the things resource; a kind route must be below things/{name}/",
			"/namespaces/{namespace}/things/{name}":        "shadows the things resource; a kind route must be below things/{name}/",
		}, reasons(problems))
	})

	t.Run("a fixed name does not make another kind's path available", func(t *testing.T) {
		v := testVersion(map[string]spec3.PathProps{"/namespaces/{namespace}/nodes/current": get()})
		defs := testDefinitions()
		d := defs["Thing"]
		d.FixedNames = []string{"current"}
		defs["Thing"] = d
		_, problems := parseTestVersion(v, defs, Options{})
		require.Equal(t, map[string]string{
			"/namespaces/{namespace}/nodes/current": "shadows the nodes resource; a kind route must be below nodes/{name}/",
		}, reasons(problems))
	})

	t.Run("the route is in the scope of the kind", func(t *testing.T) {
		_, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
			"/things/current":                       get(),
			"/namespaces/{namespace}/nodes/current": get(),
		}), testDefinitions("current"), Options{})
		require.Equal(t, map[string]string{
			"/things/current":                       "Thing is namespaced, so its routes must be under namespaces/{namespace}",
			"/namespaces/{namespace}/nodes/current": "Node is cluster scoped, so its routes cannot be under namespaces/{namespace}",
		}, reasons(problems))
	})

	t.Run("an escaped fixed name is the same name", func(t *testing.T) {
		routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
			"/namespaces/{namespace}/things/%63urrent": get(),
		}), testDefinitions("current"), Options{})
		require.Empty(t, problems)
		require.Len(t, routes, 1)
	})

	t.Run("a fixed name does not take away the kind's subresource routes", func(t *testing.T) {
		routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
			"/namespaces/{namespace}/things/{name}/sub": get(),
			"/namespaces/{namespace}/things/current":    get(),
		}), testDefinitions("current"), Options{})
		require.Empty(t, problems)
		require.Len(t, routes, 2)
	})
}

func TestParseUsesKindResourceNotPlural(t *testing.T) {
	version := sdkmanifest.VersionDefinition{
		Name: "v1",
		OpenAPI: sdkmanifest.VersionOpenAPI{Paths: map[string]spec3.PathProps{
			"/namespaces/{namespace}/widgets-v2/{name}/reload": get(),
			"/namespaces/{namespace}/widgets/{name}/reload":    get(),
		}},
	}
	routes, _ := parseTestVersion(version, map[string]sdkmanifest.KindDefinition{"Widget": {Plural: "Widgets", Resource: "widgets-v2", Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}}}}, Options{})
	got := byDeclared(routes)
	kindRoute := got["/namespaces/{namespace}/widgets-v2/{name}/reload"]
	require.NotNil(t, kindRoute.Kind)
	require.Equal(t, "Widget", kindRoute.KindName)
	require.Equal(t, "reload", kindRoute.Subresource)
	other, ok := got["/namespaces/{namespace}/widgets/{name}/reload"]
	if ok {
		require.Nil(t, other.Kind, "the lowercased Plural is not the served resource")
	}
}

// A host reads any value but a boolean as false, so an operation declaring
// another one would be served without what it asked for, and is not served.
func TestInvalidAllowMissingParent(t *testing.T) {
	op := &spec3.Operation{}
	op.AddExtension(ExtensionAllowMissingParent, "true")
	parsed, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/namespaces/{namespace}/things/{name}/preview": {Get: op},
	}), testDefinitions(), Options{})
	require.Empty(t, parsed)
	require.Contains(t, reasons(problems), "GET /namespaces/{namespace}/things/{name}/preview")
	require.ErrorContains(t, problems[0], "x-grafana-allow-missing-parent must be a boolean")
}

func TestParseLongRunning(t *testing.T) {
	op := func(value any) *spec3.Operation {
		o := &spec3.Operation{}
		o.AddExtension(ExtensionLongRunning, value)
		return o
	}
	long, short := op(true), op(false)
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/stream": {Get: long, Post: short},
		"/text":   {Get: op("true")},
		"/number": {Get: op(1), Post: &spec3.Operation{}},
		"/tail":   {Get: &spec3.Operation{}, Head: op("yes")},
	}), testDefinitions(), Options{})

	byPath := byDeclared(routes)
	require.Equal(t, spec3.PathProps{Get: long, Post: short}, byPath["/stream"].Operations)
	require.Contains(t, byPath, "/number")
	require.Nil(t, byPath["/number"].Operations.Get)
	require.NotContains(t, byPath, "/text")
	require.NotContains(t, byPath, "/tail")
	require.Equal(t, map[string]string{
		"GET /text":   `x-grafana-long-running must be a boolean, not "true"`,
		"/text":       "no operation is served",
		"GET /number": "x-grafana-long-running must be a boolean, not 1",
		"HEAD /tail":  `x-grafana-long-running must be a boolean, not "yes"`,
		"GET /tail":   "it would also answer HEAD, whose extensions are invalid",
		"/tail":       "no operation is served",
	}, reasons(problems))
}

func TestIsLongRunning(t *testing.T) {
	for value, want := range map[any]bool{true: true, false: false, "true": false} {
		op := &spec3.Operation{}
		op.AddExtension(ExtensionLongRunning, value)
		require.Equal(t, want, IsLongRunning(op), "%#v", value)
	}
	require.False(t, IsLongRunning(&spec3.Operation{}))
	require.False(t, IsLongRunning(nil))
}

func TestBuiltinReservationsMatchManifest(t *testing.T) {
	for _, subresource := range []string{"status", "scale", "status/details", "scale/details", "STATUS", "SCALE", "describe"} {
		t.Run(subresource, func(t *testing.T) {
			version := testVersion(map[string]spec3.PathProps{"namespaces/{namespace}/things/{name}/" + subresource: get()})
			defs := testDefinitions()
			defs["Thing"].Versions["v1"] = sdkmanifest.VersionedKindDefinition{Routes: map[string]spec3.PathProps{subresource: get()}}
			manifest := sdkmanifest.GroupDefinition{Kinds: defs, Group: "example.grafana.app", Versions: []sdkmanifest.VersionDefinition{{Name: "v1", Served: true}}}
			manifestErr := manifest.Validate()
			_, problems := parseTestVersion(version, testDefinitions(), Options{})
			if subresource == "describe" {
				require.NoError(t, manifestErr)
				require.Empty(t, problems)
			} else {
				require.Error(t, manifestErr)
				require.NotEmpty(t, problems)
			}
		})
	}
}

func TestParseAnyMethod(t *testing.T) {
	anyGet := func(ext map[string]any) *spec3.Operation {
		op := &spec3.Operation{}
		op.AddExtension(ExtensionAnyMethod, true)
		for k, v := range ext {
			op.AddExtension(k, v)
		}
		return op
	}
	post := &spec3.Operation{}
	open, checked, verb := anyGet(nil), anyGet(map[string]any{ExtensionAuthzResource: "reports"}), anyGet(map[string]any{ExtensionAuthzResource: "reports", ExtensionAuthzVerb: "get"})
	version := testVersion(map[string]spec3.PathProps{
		"/open/{path...}": {Get: open, Post: post},
		"/checked":        {Get: checked},
		"/verb":           {Get: verb},
	})
	routes, problems := parseTestVersion(version, testDefinitions(), Options{UnservedMethods: []string{http.MethodTrace}})
	require.Empty(t, problems)
	got := byDeclared(routes)

	require.Equal(t, spec3.PathProps{Get: open, Head: open, Post: post, Put: open, Patch: open, Delete: open, Options: open},
		got["/open/{path...}"].Operations, "a declared operation is kept, and GET answers the rest")
	require.Equal(t, spec3.PathProps{Get: checked, Head: checked, Post: checked, Put: checked, Patch: checked, Delete: checked},
		got["/checked"].Operations, "OPTIONS implies no verb for the declared check")
	require.Equal(t, "create", got["/checked"].Authz[http.MethodPost].Verb, "the check follows the request's method")
	require.NotNil(t, got["/verb"].Operations.Options, "a declared verb serves OPTIONS too")
	require.Nil(t, version.OpenAPI.Paths["/checked"].Post, "the manifest is not modified")

	// Parsing the routes Parse returned gives the same routes.
	again := map[string]spec3.PathProps{}
	for _, r := range routes {
		again[r.Declared] = r.Operations
	}
	reparsed, problems := parseTestVersion(testVersion(again), testDefinitions(), Options{UnservedMethods: []string{http.MethodTrace}})
	require.Empty(t, problems)
	require.Equal(t, routes, reparsed)

	// Unserved methods are not added.
	routes, problems = parseTestVersion(testVersion(map[string]spec3.PathProps{"/checked": {Get: verb}}), testDefinitions(), Options{UnservedMethods: []string{http.MethodOptions, http.MethodDelete}})
	require.Empty(t, problems)
	require.Nil(t, routes[0].Operations.Options)
	require.Nil(t, routes[0].Operations.Delete)
	require.NotNil(t, routes[0].Operations.Put)
}

func TestParseAnyMethodOnlyOnGET(t *testing.T) {
	post := &spec3.Operation{}
	post.AddExtension(ExtensionAnyMethod, true)
	notBool := &spec3.Operation{}
	notBool.AddExtension(ExtensionAnyMethod, "yes")
	routes, problems := parseTestVersion(testVersion(map[string]spec3.PathProps{
		"/post": {Get: &spec3.Operation{}, Post: post},
		"/text": {Get: notBool},
	}), testDefinitions(), Options{})
	require.Equal(t, map[string]string{
		"POST /post": ExtensionAnyMethod + " is only declared on a GET operation",
		"GET /text":  ExtensionAnyMethod + " must be a boolean",
		"/text":      "no operation is served",
	}, reasons(problems))
	require.Len(t, routes, 1)
	require.Nil(t, routes[0].Operations.Post)
}

func TestParseRequiresUnambiguousKinds(t *testing.T) {
	v := testVersion(map[string]spec3.PathProps{"/namespaces/{namespace}/things/{name}/preview": get()})
	defs := testDefinitions()
	defs["Node"] = defs["Thing"]
	parsed, problems := parseTestVersion(v, defs, Options{})
	require.Empty(t, parsed)
	require.NotEmpty(t, problems)
	require.Contains(t, problems[0].Reason, "duplicate resource")
}
