// Package routes adapts HTTP handlers to the v3 route service with NewHandler.
// It validates manifest routes and resolves their mounting metadata,
// ServeMux patterns, and declared authorization checks. A final parameter named
// path matches the remaining path, with or without a trailing slash. Other
// ordinary parameters match a single segment.
package routes

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	authlib "github.com/grafana/authlib/types"
	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/routepolicy"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

const (
	// NamespaceParameter is the path parameter carrying the namespace on routes
	// mounted under namespaces/{namespace}.
	NamespaceParameter = "namespace"

	// NameParameter is the path parameter carrying the parent object's name on
	// a kind subresource route.
	NameParameter = "name"

	// ExtensionAuthzResource, ExtensionAuthzSubresource and ExtensionAuthzVerb
	// declare, on an operation, the access check a request must pass. They are
	// written by app-sdk codegen from a route's authz section.
	ExtensionAuthzResource    = sdkmanifest.OpenAPIExtensionAuthzResource
	ExtensionAuthzSubresource = sdkmanifest.OpenAPIExtensionAuthzSubresource
	ExtensionAuthzVerb        = "x-grafana-declared-authz-verb"

	// ExtensionAllowMissingParent declares, on an operation of a route of an object, that the route
	// is served even when no object is stored under the name in its path.
	ExtensionAllowMissingParent = sdkmanifest.OpenAPIExtensionAllowMissingParent

	// ExtensionLongRunning declares, on an operation, that its requests may last as long as a
	// watch, so the host's request timeout does not end them. Use [IsLongRunning] to read it.
	ExtensionLongRunning = sdkmanifest.OpenAPIExtensionLongRunning

	// ExtensionProxy declares a ProxyTarget on an operation. It contains settings
	// templates and must be removed from the publicly served OpenAPI document.
	ExtensionProxy = sdkmanifest.OpenAPIExtensionProxy

	// ExtensionAnyMethod declares, on a GET operation, that the route answers every method
	// its path declares no operation for. [Parse] serves the GET operation for each of them;
	// a published OpenAPI document keeps only GET. Use [IsAnyMethod] to read it.
	ExtensionAnyMethod = sdkmanifest.OpenAPIExtensionAnyMethod

	// NamespacedPrefix is the version-relative path namespaced routes mount
	// under.
	NamespacedPrefix = "namespaces/{" + NamespaceParameter + "}"
)

// Options adapt the rules to the server hosting the routes.
type Options struct {
	// ReservedResources are path roots the server serves itself in every
	// version, in addition to the version's own kinds.
	ReservedResources []string

	// UnservedMethods are methods the server does not serve. An operation for
	// one is reported and left out of the route. Excluding HEAD also excludes
	// GET, whose ServeMux pattern would otherwise answer HEAD requests.
	UnservedMethods []string
}

// Route is one declared path, resolved to where it mounts.
type Route struct {
	// Declared is the version-relative path with a leading slash.
	Declared string

	// Namespaced reports whether the path begins with /namespaces/{namespace}/.
	Namespaced bool

	// Kind is set for a subresource route of a single object of that kind, and
	// Subresource is the part of the path below {name}.
	Kind *sdkmanifest.KindDefinition
	// KindName is the key of Kind in the group, or empty for a version route.
	KindName string

	// Subresource is the object-relative pattern without a leading slash.
	Subresource string

	// Pattern is the net/http ServeMux pattern matching the route, relative to
	// the version, without a method.
	Pattern string

	// SpecPath is the path to publish in an OpenAPI document, relative to the
	// version. A catch-all is published as an ordinary parameter.
	SpecPath string

	// Operations are the declared operations, without unserved methods. When the GET
	// operation declares ExtensionAnyMethod, it is also the operation of each method the
	// path declares no operation for.
	Operations spec3.PathProps

	// Authz holds the access check each operation declares, by method. Group,
	// Namespace and Name are left for the server to fill in for each request.
	// Verb is always set: the declared one, or the one the method implies.
	Authz map[string]authlib.CheckRequest
}

// RequestPath is the declared pattern relative to the namespace or object,
// as sent in CallRouteRequest.Path.
func (r Route) RequestPath() string {
	if r.Kind != nil {
		return r.Subresource
	}
	return r.scopePath()
}

func (r Route) scopePath() string {
	path := strings.TrimPrefix(r.Declared, "/")
	return strings.TrimPrefix(path, NamespacedPrefix+"/")
}

// Problem is a declared path, or one of its methods, that cannot be served.
type Problem struct {
	Version string
	Path    string
	// Method is set when only that operation is left out.
	Method string
	Reason string
}

func (p Problem) Error() string {
	at := p.Path
	if p.Method != "" {
		at = p.Method + " " + at
	}
	if p.Version != "" {
		at = p.Version + " " + at
	}
	return at + ": " + p.Reason
}

// Validate reports every problem in every version of a manifest.
func Validate(manifest *sdkmanifest.GroupDefinition, opts Options) error {
	if manifest == nil {
		return nil
	}
	var errs []error
	for _, version := range manifest.Versions {
		_, problems := parseVersion(*manifest, version, opts)
		for _, p := range problems {
			errs = append(errs, p)
		}
	}
	return errors.Join(errs...)
}

// Parse resolves version and kind routes in path order. A
// path that cannot be served is reported and left out, and of two paths
// matching the same requests the first is kept.
func Parse(group sdkmanifest.GroupDefinition, version string, opts Options) ([]Route, []Problem) {
	for _, v := range group.Versions {
		if v.Name == version {
			return parseVersion(group, v, opts)
		}
	}
	return nil, []Problem{{Version: version, Reason: fmt.Sprintf("group %q has no version %q", group.Group, version)}}
}

func parseVersion(group sdkmanifest.GroupDefinition, version sdkmanifest.VersionDefinition, opts Options) ([]Route, []Problem) {
	reserved := map[string]bool{}
	for _, name := range opts.ReservedResources {
		reserved[strings.ToLower(name)] = true
	}
	kinds := map[string]string{}
	for _, name := range group.KindNamesForVersion(version.Name) {
		kind := group.Kinds[name]
		resource := kind.Resource
		if resource == "" {
			resource = strings.ToLower(kind.Plural)
		}
		if resource != "" {
			if other, exists := kinds[resource]; exists {
				return nil, []Problem{{Version: version.Name, Reason: fmt.Sprintf("duplicate resource %q for kinds %s and %s", resource, other, name)}}
			}
			kinds[resource] = name
		}
	}
	var problems []Problem
	report := func(path, method, reason string) {
		problems = append(problems, Problem{Version: version.Name, Path: path, Method: method, Reason: reason})
	}

	declared, err := version.ResolvedPaths(group.Kinds)
	if err != nil {
		return nil, []Problem{{Version: version.Name, Reason: err.Error()}}
	}
	routes := make([]Route, 0, len(declared))
	// shapes holds each accepted route's published path with its parameter
	// names blanked, since OpenAPI does not allow two templated paths that
	// differ only in parameter names.
	shapes := map[string]string{}
	probe := http.NewServeMux()
	withoutHead := slices.ContainsFunc(opts.UnservedMethods, func(method string) bool {
		return strings.EqualFold(method, http.MethodHead)
	})
	for _, full := range slices.Sorted(maps.Keys(declared)) {
		expanded := anyMethod(declared[full], opts.UnservedMethods, func(method, reason string) {
			report(full, method, reason)
		})
		ops := withoutMethods(expanded, opts.UnservedMethods, func(method string) {
			report(full, method, "the method is not served")
		})
		if withoutHead && ops.Get != nil {
			report(full, http.MethodGet, "it would also answer HEAD, which is not served")
			ops.Get = nil
		}
		authz := operationChecks(&ops, func(method, reason string) {
			report(full, method, reason)
		})
		if len(Operations(&ops)) == 0 {
			report(full, "", "no operation is served")
			continue
		}
		path := strings.TrimPrefix(full, "/")
		route := Route{Declared: "/" + path, Namespaced: strings.HasPrefix(path, NamespacedPrefix+"/"), Operations: ops, Authz: authz}
		if err := route.resolve(kinds, group.Kinds, reserved); err != nil {
			report(full, "", err.Error())
			continue
		}
		if err := route.parsePattern(); err != nil {
			report(full, "", err.Error())
			continue
		}
		shape := pathShape(route.SpecPath)
		if other, ok := shapes[shape]; ok {
			report(full, "", "differs from "+other+" only in parameter names, which OpenAPI does not allow")
			continue
		}
		if err := mountable(probe, route, routes); err != nil {
			report(full, "", err.Error())
			// The methods registered before the one that failed would otherwise
			// stay on the probe and reject later routes that are valid.
			probe = probeFor(routes)
			continue
		}
		shapes[shape] = full
		routes = append(routes, route)
	}
	return routes, problems
}

// impliedVerbs are the verbs an operation that declares no verb is checked
// with. The verb depends only on the method, so the check a route makes is
// known from the manifest alone, whatever URL or query string it is called
// with.
var impliedVerbs = map[string]string{
	http.MethodGet: "get", http.MethodHead: "get", http.MethodPost: "create",
	http.MethodPut: "update", http.MethodPatch: "patch", http.MethodDelete: "delete",
}

// authzVerbs are the verbs a declared check may use.
var authzVerbs = []string{
	// Standard verbs
	"get", "list", "watch", "create", "update", "patch", "delete", "deletecollection",
	// Custom admin verbs
	"get_permissions", "set_permissions",
}

// operationChecks removes operations with invalid extensions so they cannot be
// served without their declared access check, proxy configuration or
// long-running declaration.
func operationChecks(props *spec3.PathProps, drop func(method, reason string)) map[string]authlib.CheckRequest {
	var checks map[string]authlib.CheckRequest
	ops := Operations(props)
	for _, method := range slices.Sorted(maps.Keys(ops)) {
		check, declared, err := authzCheck(method, ops[method])
		_, _, proxyErr := ProxyTargetFromOperation(ops[method])
		err = errors.Join(err, proxyErr, longRunningCheck(ops[method]))
		if err != nil {
			drop(method, err.Error())
			*props = withoutMethods(*props, []string{method}, func(string) {})
			continue
		}
		if !declared {
			continue
		}
		if checks == nil {
			checks = map[string]authlib.CheckRequest{}
		}
		checks[method] = check
	}
	// A ServeMux GET pattern also matches HEAD, so with the HEAD operation gone
	// its requests would reach the GET operation and its check instead.
	if ops[http.MethodHead] != nil && props.Head == nil && props.Get != nil {
		drop(http.MethodGet, "it would also answer HEAD, whose extensions are invalid")
		*props = withoutMethods(*props, []string{http.MethodGet}, func(string) {})
		delete(checks, http.MethodGet)
	}
	return checks
}

func authzCheck(method string, op *spec3.Operation) (authlib.CheckRequest, bool, error) {
	resource, hasResource, err := stringExtension(op, ExtensionAuthzResource)
	if err != nil {
		return authlib.CheckRequest{}, false, err
	}
	subresource, hasSubresource, err := stringExtension(op, ExtensionAuthzSubresource)
	if err != nil {
		return authlib.CheckRequest{}, false, err
	}
	verb, hasVerb, err := stringExtension(op, ExtensionAuthzVerb)
	if err != nil {
		return authlib.CheckRequest{}, false, err
	}
	if !hasResource {
		if hasSubresource || hasVerb {
			return authlib.CheckRequest{}, false, fmt.Errorf("an authz subresource or verb needs %s", ExtensionAuthzResource)
		}
		return authlib.CheckRequest{}, false, nil
	}
	// A slash separates a resource from its subresource, so neither may contain one.
	if strings.Contains(resource, "/") {
		return authlib.CheckRequest{}, false, fmt.Errorf("%s must be a resource name, not %q; declare the subresource in %s",
			ExtensionAuthzResource, resource, ExtensionAuthzSubresource)
	}
	if strings.Contains(subresource, "/") {
		return authlib.CheckRequest{}, false, fmt.Errorf("%s must be a single path segment, not %q", ExtensionAuthzSubresource, subresource)
	}
	if !hasVerb {
		if verb = impliedVerbs[method]; verb == "" {
			return authlib.CheckRequest{}, false, fmt.Errorf("%s implies no verb, so %s must be set", method, ExtensionAuthzVerb)
		}
	}
	if !slices.Contains(authzVerbs, verb) {
		return authlib.CheckRequest{}, false, fmt.Errorf("%s must be one of %s, not %q",
			ExtensionAuthzVerb, strings.Join(authzVerbs, ", "), verb)
	}
	return authlib.CheckRequest{Verb: verb, Resource: resource, Subresource: subresource}, true, nil
}

// longRunningCheck reports an ExtensionLongRunning that is not a boolean. A host reads any other
// value as false, so a route declared with "true" would be cut off by the request timeout.
func longRunningCheck(op *spec3.Operation) error {
	value, ok := op.Extensions[ExtensionLongRunning]
	if !ok {
		return nil
	}
	if _, ok := value.(bool); !ok {
		return fmt.Errorf("%s must be a boolean, not %#v", ExtensionLongRunning, value)
	}
	return nil
}

// IsLongRunning reports whether an operation declares that its requests may last as long as a
// watch, so the host's request timeout must not end them. A host that serves a GET operation for
// HEAD requests should treat those the same way.
func IsLongRunning(op *spec3.Operation) bool {
	if op == nil {
		return false
	}
	long, ok := op.Extensions[ExtensionLongRunning].(bool)
	return ok && long
}

// IsAnyMethod reports whether an operation declares [ExtensionAnyMethod]: it is a GET operation
// that also answers the methods its path declares no operation for.
func IsAnyMethod(op *spec3.Operation) bool {
	if op == nil {
		return false
	}
	anyMethod, ok := op.Extensions[ExtensionAnyMethod].(bool)
	return ok && anyMethod
}

// anyMethods are the methods a GET operation that declares ExtensionAnyMethod also answers.
var anyMethods = []string{http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions}

// anyMethod returns a copy of props in which a GET operation that declares
// ExtensionAnyMethod is also the operation of every other method the path does not
// declare and the server serves. An operation of another method that declares the extension
// is reported and left out, unless it is the same as GET's, as in routes that Parse returned.
// A method that implies no access check verb is left out when the operation declares a check
// without a verb.
func anyMethod(props spec3.PathProps, unserved []string, report func(method, reason string)) spec3.PathProps {
	for method, op := range Operations(&props) {
		value, ok := op.Extensions[ExtensionAnyMethod]
		if !ok {
			continue
		}
		if _, isBool := value.(bool); !isBool {
			report(method, ExtensionAnyMethod+" must be a boolean")
			props = withoutMethods(props, []string{method}, func(string) {})
			continue
		}
		if method != http.MethodGet && IsAnyMethod(op) && !IsAnyMethod(props.Get) {
			report(method, ExtensionAnyMethod+" is only declared on a GET operation")
			props = withoutMethods(props, []string{method}, func(string) {})
		}
	}
	if !IsAnyMethod(props.Get) {
		return props
	}
	_, hasCheck := props.Get.Extensions[ExtensionAuthzResource]
	_, hasVerb := props.Get.Extensions[ExtensionAuthzVerb]
	slots := map[string]**spec3.Operation{
		http.MethodHead: &props.Head, http.MethodPost: &props.Post, http.MethodPut: &props.Put,
		http.MethodPatch: &props.Patch, http.MethodDelete: &props.Delete, http.MethodOptions: &props.Options,
	}
	for _, method := range anyMethods {
		if *slots[method] != nil || slices.ContainsFunc(unserved, func(m string) bool { return strings.EqualFold(m, method) }) {
			continue
		}
		if hasCheck && !hasVerb && impliedVerbs[method] == "" {
			continue
		}
		*slots[method] = props.Get
	}
	return props
}

// stringExtension returns an extension that must be a non-empty string when set.
func stringExtension(op *spec3.Operation, name string) (string, bool, error) {
	value, ok := op.Extensions[name]
	if !ok {
		return "", false, nil
	}
	s, ok := value.(string)
	if !ok || s == "" {
		return "", false, fmt.Errorf("%s must be a non-empty string", name)
	}
	return s, true, nil
}

// pathShape blanks the parameter names in a published path.
func pathShape(specPath string) string {
	segments := strings.Split(specPath, "/")
	for i, segment := range segments {
		if _, ok := parameterName(segment); ok {
			segments[i] = "{}"
		}
	}
	return strings.Join(segments, "/")
}

// probeFor registers the accepted routes on a new probe.
func probeFor(routes []Route) *http.ServeMux {
	probe := http.NewServeMux()
	for _, route := range routes {
		for method := range Operations(&route.Operations) {
			_ = handle(probe, method+" /"+route.Pattern)
		}
	}
	return probe
}

// resolve decides what the route mounts under, returning why it cannot be
// served if it would shadow something the server serves.
func (r *Route) resolve(kinds map[string]string, defs map[string]sdkmanifest.KindDefinition, reserved map[string]bool) error {
	root, below, _ := strings.Cut(r.scopePath(), "/")
	// ServeMux unescapes literal segments before matching. Use the same
	// interpretation for reservations so escaped aliases cannot shadow them.
	literalRoot, err := url.PathUnescape(root)
	if err != nil {
		return fmt.Errorf("invalid resource path: %w", err)
	}
	if name, exists := kinds[literalRoot]; exists {
		kind := defs[name]
		// The app answers a fixed name itself, so a route at exactly it shadows no
		// stored object. It stays a route of the version, as it is not one of an
		// object of the kind.
		if literalName, err := url.PathUnescape(below); err == nil && kind.HasFixedName(literalName) {
			if r.Namespaced != (kind.ClusterScoped == nil) {
				if r.Namespaced {
					return errors.New(name + " is cluster scoped, so its routes cannot be under " + NamespacedPrefix)
				}
				return errors.New(name + " is namespaced, so its routes must be under " + NamespacedPrefix)
			}
			return nil
		}
		sub, ok := strings.CutPrefix(below, "{"+NameParameter+"}/")
		first, _, _ := strings.Cut(sub, "/")
		literalFirst, err := url.PathUnescape(first)
		if err != nil {
			return fmt.Errorf("invalid subresource path: %w", err)
		}
		switch {
		case !ok:
			return errors.New("shadows the " + root + " resource; a kind route must be below " + root + "/{" + NameParameter + "}/")
		case r.Namespaced != (kind.ClusterScoped == nil):
			if r.Namespaced {
				return errors.New(name + " is cluster scoped, so its routes cannot be under " + NamespacedPrefix)
			}
			return errors.New(name + " is namespaced, so its routes must be under " + NamespacedPrefix)
		case first == "":
			return errors.New("a kind route needs a subresource below " + root + "/{" + NameParameter + "}/")
		case isParameter(first):
			// A parameter would also match built-in subresources.
			return errors.New("a kind route's subresource must start with a literal segment, not " + first)
		case routepolicy.IsBuiltinSubresource(literalFirst):
			return errors.New("shadows the " + literalFirst + " subresource every kind has")
		}
		r.KindName, r.Kind = name, &kind
		r.Subresource = sub
		return nil
	}
	switch {
	case root == "":
		return errors.New("shadows the version root")
	case isParameter(root):
		// A parameter would also match the kinds' own paths, and the reserved
		// resources'.
		return errors.New("a route must start with a literal segment, not " + root)
	case reserved[literalRoot]:
		return errors.New("shadows the " + root + " resource")
	case !r.Namespaced && literalRoot == "namespaces":
		return errors.New("only a route under " + NamespacedPrefix + "/ may start with namespaces")
	}
	return nil
}

// parsePattern sets the ServeMux pattern and published path, returning why the
// path cannot be matched. A final parameter named path matches the rest of
// the path, including slashes, with or without a trailing slash.
//
// ServeMux only accepts wildcard names that are Go identifiers, and each name
// once, which OpenAPI does not require ({flag-key} is a valid parameter). Only
// the namespace and the parent's name are read back from a match, and the
// handler gets the raw URL, so every other wildcard is renamed by position.
func (r *Route) parsePattern() error {
	versionPath := strings.TrimPrefix(r.Declared, "/")
	segments := strings.Split(versionPath, "/")
	trailingParameter := len(segments) > 1 && segments[len(segments)-1] == "" && isParameter(segments[len(segments)-2])
	if trailingParameter {
		segments = segments[:len(segments)-1]
	}
	last := len(segments) - 1
	matchesRest := false

	pattern := make([]string, len(segments))
	published := make([]string, len(segments))
	for i, segment := range segments {
		pattern[i], published[i] = segment, segment
		if segment == "." || segment == ".." || (segment == "" && i != last) {
			return errors.New("is not a clean path")
		}
		name, isParam := parameterName(segment)
		if !isParam {
			if strings.ContainsAny(segment, "{}") {
				return errors.New("a parameter must be a whole path segment: " + segment)
			}
			continue
		}
		catchAll, isCatchAll := strings.CutSuffix(name, ":*")
		if !isCatchAll {
			catchAll, isCatchAll = strings.CutSuffix(name, "...")
		}
		if !isCatchAll && name == "path" && i == last {
			catchAll, isCatchAll = name, true
		}
		switch {
		case name == "" || (isCatchAll && catchAll == ""):
			return errors.New("a parameter must have a non-empty name: " + segment)
		case strings.ContainsAny(name, "{}"):
			return errors.New("a parameter must be a whole path segment: " + segment)
		case !isCatchAll && strings.Contains(name, ":"):
			return errors.New("a parameter cannot constrain its value: " + segment)
		case isCatchAll && i != last:
			return errors.New("only the last segment can match the rest of the path: " + segment)
		case isCatchAll:
			matchesRest = true
			pattern[i] = fmt.Sprintf("{p%d...}", i)
			published[i] = "{" + catchAll + "}"
		case name == NamespaceParameter || name == NameParameter:
		default:
			pattern[i] = fmt.Sprintf("{p%d}", i)
		}
	}

	r.Pattern = strings.Join(pattern, "/")
	if trailingParameter && !matchesRest {
		r.Pattern += "/"
	}
	if strings.HasSuffix(r.Pattern, "/") {
		r.Pattern += "{$}" // otherwise the pattern matches the whole subtree
	}
	r.SpecPath = strings.Join(published, "/")
	if trailingParameter {
		r.SpecPath += "/"
	}
	return nil
}

func isParameter(segment string) bool {
	_, ok := parameterName(segment)
	return ok
}

func parameterName(segment string) (string, bool) {
	if len(segment) < 2 || segment[0] != '{' || segment[len(segment)-1] != '}' {
		return "", false
	}
	return segment[1 : len(segment)-1], true
}

// mountable registers the route on probe, returning why ServeMux refuses it.
// A conflict is reported against the earlier path it conflicts with.
func mountable(probe *http.ServeMux, route Route, earlier []Route) error {
	for _, method := range slices.Sorted(maps.Keys(Operations(&route.Operations))) {
		err := handle(probe, method+" /"+route.Pattern)
		if err == nil {
			continue
		}
		for _, other := range earlier {
			if handle(probeFor([]Route{other}), method+" /"+route.Pattern) != nil {
				return errors.New("matches the same " + method + " requests as " + other.Declared)
			}
		}
		return fmt.Errorf("cannot be matched: %w", err)
	}
	return nil
}

func handle(mux *http.ServeMux, pattern string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	mux.Handle(pattern, http.NotFoundHandler())
	return nil
}

// Operations returns the declared operations of a path by method.
func Operations(props *spec3.PathProps) map[string]*spec3.Operation {
	ops := map[string]*spec3.Operation{}
	for method, op := range map[string]*spec3.Operation{
		http.MethodGet: props.Get, http.MethodHead: props.Head, http.MethodPost: props.Post,
		http.MethodPut: props.Put, http.MethodPatch: props.Patch, http.MethodDelete: props.Delete,
		http.MethodOptions: props.Options, http.MethodTrace: props.Trace,
	} {
		if op != nil {
			ops[method] = op
		}
	}
	return ops
}

// withoutMethods returns a copy of props without the operations for methods,
// so the loaded manifest is untouched.
func withoutMethods(props spec3.PathProps, methods []string, removed func(method string)) spec3.PathProps {
	for _, method := range methods {
		var op **spec3.Operation
		switch strings.ToUpper(method) {
		case http.MethodGet:
			op = &props.Get
		case http.MethodHead:
			op = &props.Head
		case http.MethodPost:
			op = &props.Post
		case http.MethodPut:
			op = &props.Put
		case http.MethodPatch:
			op = &props.Patch
		case http.MethodDelete:
			op = &props.Delete
		case http.MethodOptions:
			op = &props.Options
		case http.MethodTrace:
			op = &props.Trace
		default:
			continue
		}
		if *op != nil {
			removed(strings.ToUpper(method))
			*op = nil
		}
	}
	return props
}
