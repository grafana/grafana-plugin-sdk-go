package devserver

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/conversion"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

// httpRequest is an HTTP request as Grafana receives it: the request of POST /api/http, and what a
// file in requests/http holds.
type httpRequest struct {
	// Method is the HTTP method. The default is GET.
	Method string `json:"method,omitempty"`
	// Path is the request's path and query string, /apis/{group}/{version}/….
	Path    string              `json:"path"`
	Headers map[string][]string `json:"headers,omitempty"`
	// Body is a JSON string, sent as it is, or any other JSON value, sent encoded, with
	// Content-Type: application/json unless Headers set a content type.
	Body jsontext.Value `json:"body,omitzero"`
	// Resource, if set, is the object the path names, in place of its saved file: an edit the
	// page sends without saving it. A request on no one object cannot have one.
	Resource jsontext.Value `json:"resource,omitzero"`
}

// incoming is a request to resolve, from POST /api/http or /apis.
type incoming struct {
	method  string
	path    string // the path and query string
	headers map[string][]string
	body    []byte
	// resource is an edited object, in place of the saved file (httpRequest.Resource).
	resource []byte
}

func (h httpRequest) incoming() (incoming, error) {
	in := incoming{method: strings.ToUpper(h.Method), path: strings.TrimSpace(h.Path), headers: h.Headers}
	if in.method == "" {
		in.method = http.MethodGet
	}
	if len(h.Resource) > 0 && h.Resource.Kind() != 'n' {
		if h.Resource.Kind() != '{' {
			return in, errors.New("resource: a JSON object")
		}
		in.resource = h.Resource.Clone()
	}
	switch {
	case len(h.Body) == 0 || h.Body.Kind() == 'n':
	case h.Body.Kind() == '"':
		var s string
		if err := json.Unmarshal(h.Body, &s); err != nil {
			return in, fmt.Errorf("body: %w", err)
		}
		in.body = []byte(s)
	default:
		body := h.Body.Clone()
		if err := body.Compact(); err != nil {
			return in, fmt.Errorf("body: %w", err)
		}
		in.body = body
		if http.Header(h.Headers).Get("Content-Type") == "" {
			in.headers = make(map[string][]string, len(h.Headers)+1)
			maps.Copy(in.headers, h.Headers)
			in.headers["Content-Type"] = []string{"application/json"}
		}
	}
	return in, nil
}

// apiError is an answer the dev server gives itself, as Grafana would: a Kubernetes Status.
type apiError struct {
	Code    int
	Reason  string
	Message string
}

func (e *apiError) Error() string { return e.Message }

func (e *apiError) status() kubeStatus {
	return kubeStatus{Kind: "Status", APIVersion: "v1", Status: "Failure", Message: e.Message, Reason: e.Reason, Code: e.Code}
}

type kubeStatus struct {
	Kind       string `json:"kind"`
	APIVersion string `json:"apiVersion"`
	Status     string `json:"status"`
	Message    string `json:"message"`
	Reason     string `json:"reason,omitempty"`
	Code       int    `json:"code"`
}

func notFound(format string, args ...any) error {
	return &apiError{Code: http.StatusNotFound, Reason: "NotFound", Message: fmt.Sprintf(format, args...)}
}

func badRequest(format string, args ...any) error {
	return &apiError{Code: http.StatusBadRequest, Reason: "BadRequest", Message: fmt.Sprintf(format, args...)}
}

// notStored answers a request that would store an object.
func notStored(method, resource string) error {
	return &apiError{Code: http.StatusMethodNotAllowed, Reason: "MethodNotAllowed", Message: fmt.Sprintf(
		"%s %s: the dev server does not store objects. Send the object to admission (requests/admission), or save it in the resources directory", method, resource)}
}

// asAPIError returns the apiError for an error from resolving or calling: itself, or the plugin's
// gRPC status, which Grafana reports as a failure of the call.
func asAPIError(err error) *apiError {
	if e, ok := errors.AsType[*apiError](err); ok {
		return e
	}
	st, ok := status.FromError(err)
	if !ok {
		return &apiError{Code: http.StatusInternalServerError, Reason: "InternalError", Message: err.Error()}
	}
	if st.Code() == codes.Unavailable {
		return &apiError{Code: http.StatusServiceUnavailable, Reason: "ServiceUnavailable", Message: "the plugin is not reachable: " + st.Message()}
	}
	return &apiError{Code: http.StatusInternalServerError, Reason: "InternalError", Message: fmt.Sprintf("the plugin returned %s: %s", st.Code(), st.Message())}
}

// callInfo says what an HTTP request called. It is the first event of POST /api/http.
type callInfo struct {
	// Call is health, query, route, get or list.
	Call   string `json:"call"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Group  string `json:"group"`
	// Version is the version the call was for, and RewrittenFrom the one in the path, when that
	// version is a rewrite of it.
	Version       string `json:"version"`
	RewrittenFrom string `json:"rewrittenFrom,omitempty"`
	Namespace     string `json:"namespace,omitempty"`
	Resource      string `json:"resource,omitempty"`
	Kind          string `json:"kind,omitempty"`
	// Route is the route that was called, as the manifest declares it.
	Route string `json:"route,omitempty"`
	// Objects are the saved objects the call used.
	Objects []savedRef `json:"objects,omitempty"`
	// TraceID is the request's trace (see GET /api/traces/{id}).
	TraceID string `json:"traceId,omitempty"`
}

// savedRef is a saved object that a call used.
type savedRef struct {
	File            string `json:"file"`
	Name            string `json:"name"`
	Variant         string `json:"variant,omitempty"`
	ResourceVersion string `json:"resourceVersion"`
	// ConvertedFrom is the version the object was saved at, when it was converted.
	ConvertedFrom string `json:"convertedFrom,omitempty"`
}

// plan is a resolved request: the call to make, with what it needs.
type plan struct {
	api    sdkmanifest.GroupDefinition
	info   callInfo
	health *pluginproto.CheckHealthRequest
	query  *pluginproto.QueryChunkedDataRequest
	route  *pluginproto.CallRouteRequest
	// objects are what a get or a list returns.
	objects [][]byte
}

// readManifest reads the plugin manifest, or returns nil if there is none.
func (s *Server) readManifest() (*sdkmanifest.PluginManifest, error) {
	if s.manifestFile == "" {
		return nil, nil
	}
	f, err := os.Open(s.manifestFile) // #nosec G304 -- the CLI selects the local manifest.
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck
	m, err := manifestio.Read(f, manifestio.WithScriptWarnings(manifestcheck.Scripts, nil), manifestio.WithPartialRoutes(func(manifestio.RouteProblem) {}))
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// resolve turns an HTTP request into the call Grafana would make. ctx carries the access token,
// for the conversions a saved object at another version needs.
func (s *Server) resolve(ctx context.Context, in incoming, now time.Time) (*plan, error) {
	rawPath, rawQuery, _ := strings.Cut(in.path, "?")
	segments := strings.Split(strings.TrimPrefix(rawPath, "/"), "/")
	if len(segments) < 3 || segments[0] != "apis" || segments[1] == "" || segments[2] == "" {
		return nil, badRequest("path %q: use /apis/{group}/{version}/…", rawPath)
	}
	// A final empty segment distinguishes routes like /hello and /hello/.
	for i, seg := range segments {
		if (seg == "" && i != len(segments)-1) || seg == "." || seg == ".." {
			return nil, badRequest("path %q has an empty, . or .. segment", rawPath)
		}
	}
	manifest, err := s.readManifest()
	if err != nil {
		return nil, &apiError{Code: http.StatusInternalServerError, Reason: "InternalError", Message: "plugin manifest: " + err.Error()}
	}
	if manifest == nil {
		return nil, &apiError{Code: http.StatusInternalServerError, Reason: "InternalError",
			Message: "no plugin manifest: the dev server reads the plugin's APIs from it (--manifest)"}
	}
	group, versionName, rest := segments[1], segments[2], segments[3:]
	p := &plan{info: callInfo{Method: in.method, Path: in.path, Group: group, Version: versionName}}
	api, version, err := findVersion(manifest, group, versionName)
	if err != nil {
		return nil, err
	}
	p.api = api
	if version.Rewrite != "" {
		p.info.RewrittenFrom = versionName
		if _, version, err = findVersion(manifest, group, version.Rewrite); err != nil {
			return nil, err
		}
		p.info.Version = version.Name
	}
	if !version.Served {
		return nil, notFound("%s/%s is not served", group, version.Name)
	}
	namespace := ""
	if len(rest) >= 2 && rest[0] == "namespaces" && rest[1] != "" {
		namespace, rest = rest[1], rest[2:]
	}
	p.info.Namespace = namespace
	var kindName string
	if len(rest) > 0 {
		kindName = findKind(api, version, rest[0], namespace != "")
	}
	// Saved reads can run entirely in the dev server for frontend-only apps.
	if !manifest.Server && (in.method != http.MethodGet || len(rest) > 2 || kindName == "") {
		return nil, notFound("the plugin manifest does not declare a plugin server")
	}
	if kindName != "" {
		return s.resolveKind(ctx, p, in, version, kindName, rest, rawQuery, now)
	}
	if in.resource != nil {
		return nil, badRequest("resource: %s names no object", rawPath)
	}
	// A route the version declares.
	route, err := matchRoute(p.api, version, in.method, namespace, rest, "")
	if err != nil {
		return nil, err
	}
	p.info.Call, p.info.Route = "route", route.Declared
	p.route = routeCall(p.info, in, route.RequestPath(), strings.Join(rest, "/"), rawQuery, nil)
	return p, nil
}

func findVersion(manifest *sdkmanifest.PluginManifest, group, version string) (sdkmanifest.GroupDefinition, sdkmanifest.VersionDefinition, error) {
	for _, api := range manifest.APIs {
		if api.Group != group {
			continue
		}
		for _, v := range api.Versions {
			if v.Name == version {
				return api, v, nil
			}
		}
		return sdkmanifest.GroupDefinition{}, sdkmanifest.VersionDefinition{}, notFound("the plugin does not declare %s/%s", group, version)
	}
	return sdkmanifest.GroupDefinition{}, sdkmanifest.VersionDefinition{}, notFound("the plugin does not declare the API group %s", group)
}

// findKind returns the kind of a version whose objects are at resource, in a namespace or not.
func findKind(api sdkmanifest.GroupDefinition, version sdkmanifest.VersionDefinition, resource string, namespaced bool) string {
	for _, name := range api.KindNamesForVersion(version.Name) {
		kind := api.Kinds[name]
		if kind.Resource == resource && (kind.ClusterScoped == nil) == namespaced {
			return name
		}
	}
	return ""
}

// matchRoute returns the declared route of a version that a request matches. rest is the path
// after the namespace. With kind set, only that kind's routes match. A route Grafana's proxy runs
// is a 501, since the dev server does not proxy.
func matchRoute(api sdkmanifest.GroupDefinition, version sdkmanifest.VersionDefinition, method, namespace string, rest []string, kindName string) (routes.Route, error) {
	parsed, _ := routes.Parse(api, version.Name, routes.Options{})
	mux := http.NewServeMux()
	byPattern := map[string]routes.Route{}
	for _, route := range parsed {
		if route.KindName != kindName {
			continue
		}
		for m := range routes.Operations(&route.Operations) {
			pattern := m + " /" + strings.TrimPrefix(route.Pattern, "/")
			if _, dup := byPattern[pattern]; dup {
				continue
			}
			byPattern[pattern] = route
			mux.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
		}
	}
	rel := strings.Join(rest, "/")
	if namespace != "" {
		rel = "namespaces/" + namespace + "/" + rel
	}
	_, pattern := mux.Handler(&http.Request{Method: method, URL: &url.URL{Path: "/" + rel}})
	route, ok := byPattern[pattern]
	if !ok {
		where := "the version"
		if kindName != "" {
			where = "the kind " + kindName
		}
		return routes.Route{}, notFound("%s %s: %s declares no such route", method, "/"+strings.Join(rest, "/"), where)
	}
	ops := routes.Operations(&route.Operations)
	op := ops[method]
	if op == nil && method == http.MethodHead {
		op = ops[http.MethodGet]
	}
	if op != nil {
		if _, proxy, err := routes.ProxyTargetFromOperation(op); err == nil && proxy {
			return routes.Route{}, &apiError{Code: http.StatusNotImplemented, Reason: "NotImplemented",
				Message: fmt.Sprintf("%s %s is run by Grafana's proxy, not by the plugin; the dev server does not proxy", method, route.Declared)}
		}
	}
	return route, nil
}

// resolveKind resolves a request on a kind's objects: rest starts with the kind's resource.
func (s *Server) resolveKind(ctx context.Context, p *plan, in incoming, version sdkmanifest.VersionDefinition, kindName string, rest []string, rawQuery string, now time.Time) (*plan, error) {
	kind := p.api.Kinds[kindName]
	p.info.Resource, p.info.Kind = kind.Resource, kindName
	group, namespace := p.info.Group, p.info.Namespace
	// Lists and object reads accept a final slash. Keep it on custom routes.
	if len(rest) <= 3 && rest[len(rest)-1] == "" {
		rest = rest[:len(rest)-1]
	}
	if len(rest) == 1 {
		return s.resolveList(ctx, p, in, version, kindName)
	}
	pathName := rest[1]
	name, _ := splitVariant(pathName)
	if len(rest) == 2 && in.method != http.MethodGet {
		return nil, notStored(in.method, kind.Resource+"/"+name)
	}
	if len(kind.FixedNames) > 0 && !kind.HasFixedName(name) {
		return nil, notFound("%s has only the names %s", kindName, strings.Join(kind.FixedNames, ", "))
	}
	saved, err := loadParent(s.resourcesDir, group, namespace, pathName, kindName, kind.Resource, in.resource)
	if err != nil {
		return nil, err
	}
	raws, refs, err := s.atVersion(ctx, []savedObject{saved}, p.api, version.Name, kindName, namespace)
	if err != nil {
		return nil, err
	}
	p.info.Objects = refs
	if len(rest) == 2 {
		p.info.Call, p.objects = "get", raws
		return p, nil
	}
	resource, err := s.resourceObject(saved, version.Name, raws[0])
	if err != nil {
		return nil, err
	}
	sub := rest[2:]
	switch {
	case len(sub) == 1 && sub[0] == "health" && hasHealth(kind.Versions[version.Name]):
		if in.method != http.MethodGet {
			return nil, &apiError{Code: http.StatusMethodNotAllowed, Reason: "MethodNotAllowed", Message: "health: use GET"}
		}
		p.info.Call = "health"
		p.health = pluginproto.CheckHealthRequest_builder{Resource: resource, Headers: stringLists(in.headers)}.Build()
		return p, nil
	case len(sub) == 1 && sub[0] == "query" && hasQuery(kind.Versions[version.Name]):
		if in.method != http.MethodPost {
			return nil, &apiError{Code: http.StatusMethodNotAllowed, Reason: "MethodNotAllowed", Message: "query: use POST"}
		}
		req, err := queryCall(in, now)
		if err != nil {
			return nil, err
		}
		req.SetResource(resource)
		p.info.Call, p.query = "query", req
		return p, nil
	}
	// A route on the object. The plugin gets the object's name, without the variant.
	rest = append([]string{kind.Resource, name}, sub...)
	route, err := matchRoute(p.api, version, in.method, namespace, rest, kindName)
	path := route.RequestPath()
	if e, ok := errors.AsType[*apiError](err); ok && e.Code == http.StatusNotFound && sub[0] == "resources" && isPluginSettings(kindName, kind) {
		// Grafana sends any request below a plugin's settings resources to the plugin, as v0 sent
		// CallResource, whether the plugin declares the route or not.
		route.Declared, err = kind.Resource+"/{name}/resources", nil
		path = strings.Join(sub, "/")
	}
	if err != nil {
		return nil, err
	}
	p.info.Call, p.info.Route = "route", route.Declared
	p.route = routeCall(p.info, in, path, strings.Join(sub, "/"), rawQuery, resource)
	return p, nil
}

// resolveList plans a request on a kind's list: a GET reads the saved objects.
func (s *Server) resolveList(ctx context.Context, p *plan, in incoming, version sdkmanifest.VersionDefinition, kindName string) (*plan, error) {
	kind := p.api.Kinds[kindName]
	if in.method != http.MethodGet {
		return nil, notStored(in.method, kind.Resource)
	}
	if in.resource != nil {
		return nil, badRequest("resource: a list names no one object")
	}
	group, namespace := p.info.Group, p.info.Namespace
	objects, err := listSaved(s.resourcesDir, group, namespace, kind.Resource)
	if err != nil {
		return nil, &apiError{Code: http.StatusInternalServerError, Reason: "InternalError", Message: err.Error()}
	}
	for _, object := range objects {
		if err := object.checkKind(kindName); err != nil {
			return nil, fmt.Errorf("%s: %w", object.File, err)
		}
	}
	raws, refs, err := s.atVersion(ctx, objects, p.api, version.Name, kindName, namespace)
	if err != nil {
		return nil, err
	}
	p.info.Call, p.info.Objects, p.objects = "list", refs, raws
	return p, nil
}

// resourceObject is the object a call on saved carries, with raw, its JSON at version, and its
// rendered decrypted secure values.
func (s *Server) resourceObject(saved savedObject, version string, raw []byte) (*pluginproto.ResourceObject, error) {
	resource := pluginproto.ResourceObject_builder{
		Group:     new(saved.Group),
		Version:   new(version),
		Kind:      new(saved.Kind),
		Resource:  new(saved.Resource),
		Namespace: new(saved.Namespace),
		Name:      new(saved.Name),
		Rv:        new(saved.RV),
		Raw:       raw,
	}.Build()
	if len(saved.decrypted) > 0 {
		values, err := s.renderer.decrypted(saved.decrypted)
		if err != nil {
			return nil, badRequest("%s: %s", saved.File, err)
		}
		resource.SetDecryptedSecureValues(values)
	}
	return resource, nil
}

// loadParent checks a saved or edited object before conversion and dispatch.
func loadParent(dir, group, namespace, pathName, kindName, resource string, content []byte) (savedObject, error) {
	var saved savedObject
	var err error
	if content != nil {
		saved, err = editedObject(group, namespace, resource, pathName, content)
	} else {
		saved, err = readSaved(dir, group, namespace, resource, pathName)
	}
	if err == nil {
		err = saved.checkKind(kindName)
	}
	if err != nil && content != nil {
		return savedObject{}, badRequest("resource: %s", err)
	}
	if errors.Is(err, fs.ErrNotExist) {
		file, _ := savedFile("", group, namespace, resource, pathName)
		return savedObject{}, notFound("%s %q has no saved object: create %s in the resources directory", resource, pathName, filepath.ToSlash(file))
	}
	if err != nil {
		return savedObject{}, &apiError{Code: http.StatusInternalServerError, Reason: "InternalError", Message: fmt.Sprintf("%s: %s", saved.File, err)}
	}
	return saved, nil
}

// editedObject reads content as the object at group, namespace, resource and name (with its
// variant), in place of its saved file.
func editedObject(group, namespace, resource, pathName string, content []byte) (savedObject, error) {
	file, err := savedFile("", group, namespace, resource, pathName)
	if err != nil {
		return savedObject{}, err
	}
	o := savedObject{File: filepath.ToSlash(file) + " (edited)", Group: group, Namespace: namespace, Resource: resource}
	o.Name, o.Variant = splitVariant(pathName)
	if err := o.read(content); err != nil {
		return o, err
	}
	return o, nil
}

// atVersion runs local rules on saved objects and batches plugin pairs in input order.
func (s *Server) atVersion(ctx context.Context, objects []savedObject, api sdkmanifest.GroupDefinition, version, kind, namespace string) ([][]byte, []savedRef, error) {
	group := api.Group

	raws := make([][]byte, len(objects))
	refs := make([]savedRef, len(objects))
	var convert []int
	for i, o := range objects {
		if o.Group != group || o.Kind != kind {
			return nil, nil, fmt.Errorf("expected %s/%s, got %s/%s", group, kind, o.Group, o.Kind)
		}
		refs[i] = savedRef{File: o.File, Name: o.Name, Variant: o.Variant, ResourceVersion: o.RV}
		raws[i] = o.raw
		from := o.version()
		if from == version {
			continue
		}
		refs[i].ConvertedFrom = from
		convert = append(convert, i)
	}
	if len(convert) == 0 {
		return raws, refs, nil
	}
	in := make([][]byte, len(convert))
	for j, i := range convert {
		in[j] = objects[i].raw
	}
	target := gvk{Group: group, Version: version, Kind: kind}
	req := pluginproto.ConvertObjectsRequest_builder{Target: target.proto(), Namespace: new(namespace), Objects: in}.Build()
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	rules, err := conversion.New(api, conversionBackend{s.conversion})
	if err != nil {
		return nil, nil, err
	}
	res, err := rules.ConvertObjects(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	if st := res.GetError(); st != nil {
		code := int(st.GetCode())
		if code == 0 {
			code = http.StatusInternalServerError
		}
		return nil, nil, &apiError{Code: code, Reason: st.GetReason(), Message: fmt.Sprintf("convert %s to %s: %s", objects[convert[0]].File, version, st.GetMessage())}
	}
	converted := res.GetConverted()
	for j, i := range convert {
		raw := converted[j].GetRaw()
		var meta objectMeta
		if err := json.Unmarshal(raw, &meta); err != nil {
			return nil, nil, fmt.Errorf("invalid converted object %d: %w", j, err)
		}
		if meta.APIVersion != group+"/"+version || meta.Kind != kind {
			return nil, nil, fmt.Errorf("converted object %d: expected %s/%s %s, got %s %s", j, group, version, kind, meta.APIVersion, meta.Kind)
		}
		raws[i], err = restoreMetadata(objects[i].raw, raw)
		if err != nil {
			return nil, nil, err
		}
	}
	return raws, refs, nil
}

// routeCall sends the declared pattern in Path and the concrete request in Url.
func routeCall(info callInfo, in incoming, pattern, sub, rawQuery string, parent *pluginproto.ResourceObject) *pluginproto.CallRouteRequest {
	u := "/apis/" + info.Group + "/" + info.Version
	if info.Namespace != "" {
		u += "/namespaces/" + info.Namespace
	}
	if parent != nil {
		u += "/" + parent.GetResource() + "/" + parent.GetName()
	}
	u += "/" + sub
	if rawQuery != "" {
		u += "?" + rawQuery
	}
	req := pluginproto.CallRouteRequest_builder{
		Group:     new(info.Group),
		Version:   new(info.Version),
		Namespace: new(info.Namespace),
		Method:    new(in.method),
		Path:      new(pattern),
		Url:       new(u),
		Headers:   stringLists(in.headers),
		Resource:  parent,
	}.Build()
	if len(in.body) > 0 {
		req.SetBody(in.body)
	}
	return req
}

// grafanaQueryRequest is the body of a query request, as Grafana's query API takes it.
type grafanaQueryRequest struct {
	From    jsontext.Value   `json:"from,omitzero"`
	To      jsontext.Value   `json:"to,omitzero"`
	Queries []jsontext.Value `json:"queries"`
	Debug   bool             `json:"debug,omitempty"`
	Schema  string           `json:"$schema,omitempty"`
}

// grafanaQuery is what the dev server reads from a query. The whole query is the query model.
type grafanaQuery struct {
	RefID         string     `json:"refId"`
	QueryType     string     `json:"queryType"`
	MaxDataPoints int64      `json:"maxDataPoints"`
	IntervalMS    float64    `json:"intervalMs"`
	TimeRange     *timeRange `json:"timeRange"`
}

// defaultFrom and defaultTo are Grafana's default time range.
const (
	defaultFrom = `"now-6h"`
	defaultTo   = `"now"`
)

// queryCall builds the QueryChunkedDataRequest of a query request's body.
func queryCall(in incoming, now time.Time) (*pluginproto.QueryChunkedDataRequest, error) {
	var body grafanaQueryRequest
	if err := json.Unmarshal(in.body, &body, json.RejectUnknownMembers(true)); err != nil {
		return nil, badRequest("query body: %s", err)
	}
	if len(body.Queries) == 0 {
		return nil, badRequest(`query body: send at least one query in "queries"`)
	}
	from, to := body.From, body.To
	if len(from) == 0 {
		from = jsontext.Value(defaultFrom)
	}
	if len(to) == 0 {
		to = jsontext.Value(defaultTo)
	}
	queries := make([]*pluginproto.DataQuery, len(body.Queries))
	for i, raw := range body.Queries {
		if raw.Kind() != '{' {
			return nil, badRequest("queries[%d]: a query is a JSON object", i)
		}
		var q grafanaQuery
		if err := json.Unmarshal(raw, &q); err != nil {
			return nil, badRequest("queries[%d]: %s", i, err)
		}
		if q.RefID == "" {
			q.RefID = string(rune('A' + i%26))
		}
		qFrom, qTo := from, to
		if q.TimeRange != nil {
			qFrom, qTo = q.TimeRange.From, q.TimeRange.To
		}
		start, err := parseTime(qFrom, now)
		if err != nil {
			return nil, badRequest("query %q: from: %s", q.RefID, err)
		}
		end, err := parseTime(qTo, now)
		if err != nil {
			return nil, badRequest("query %q: to: %s", q.RefID, err)
		}
		model := raw.Clone()
		if err := model.Compact(); err != nil {
			return nil, badRequest("queries[%d]: %s", i, err)
		}
		queries[i] = pluginproto.DataQuery_builder{
			RefId:         new(q.RefID),
			QueryType:     new(q.QueryType),
			MaxDataPoints: new(q.MaxDataPoints),
			IntervalMs:    new(int64(q.IntervalMS)),
			TimeRange:     pluginproto.TimeRange_builder{FromEpochMs: new(start.UnixMilli()), ToEpochMs: new(end.UnixMilli())}.Build(),
			Json:          model,
		}.Build()
	}
	return pluginproto.QueryChunkedDataRequest_builder{
		Queries: queries,
		Headers: stringLists(in.headers),
		Format:  new(pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_JSON),
	}.Build(), nil
}

// savedRequests returns the requests the manifest declares on a saved object, at its version.
func savedRequests(manifest *sdkmanifest.PluginManifest, o savedObject) []savedRequest {
	if o.Error != "" {
		return nil
	}
	api, version, err := findVersion(manifest, o.Group, o.version())
	if err != nil || !version.Served {
		return nil
	}
	kindName := findKind(api, version, o.Resource, o.Namespace != "")
	if kindName == "" {
		return nil
	}
	item := "/apis/" + o.Group + "/" + version.Name
	if o.Namespace != "" {
		item += "/namespaces/" + o.Namespace
	}
	item += "/" + o.Resource + "/" + o.pathName()
	requests := []savedRequest{{Method: http.MethodGet, Path: item, Label: "read"}}
	if !manifest.Server {
		return requests
	}
	entry := api.Kinds[kindName].Versions[version.Name]
	if hasHealth(entry) {
		requests = append(requests, savedRequest{Method: http.MethodGet, Path: item + "/health", Label: "health"})
	}
	if hasQuery(entry) {
		requests = append(requests, savedRequest{Method: http.MethodPost, Path: item + "/query", Label: "query", Body: sampleQueryBody()})
	}
	parsed, _ := routes.Parse(api, version.Name, routes.Options{})
	for _, route := range parsed {
		if route.Kind == nil || route.Kind.Resource != o.Resource {
			continue
		}
		for _, method := range slices.Sorted(maps.Keys(routes.Operations(&route.Operations))) {
			op := routes.Operations(&route.Operations)[method]
			if _, proxy, err := routes.ProxyTargetFromOperation(op); err != nil || proxy {
				continue
			}
			requests = append(requests, savedRequest{Method: method, Path: item + "/" + fillPath(route.Subresource), Label: route.Subresource})
		}
	}
	return requests
}

// isPluginSettings reports whether a kind is a plugin's settings: an app's Settings or a data
// source's DataSource.
func isPluginSettings(kindName string, kind sdkmanifest.KindDefinition) bool {
	return (kindName == "Settings" && kind.Resource == "app") || (kindName == "DataSource" && kind.Resource == "datasources")
}

// hasHealth reports whether a kind declares a health endpoint: health, without endpoint: false.
func hasHealth(kind sdkmanifest.VersionedKindDefinition) bool {
	return kind.Health != nil && (kind.Health.Endpoint == nil || *kind.Health.Endpoint)
}

// hasQuery reports whether a kind declares a query endpoint.
func hasQuery(kind sdkmanifest.VersionedKindDefinition) bool {
	return kind.Query != nil && (kind.Query.Endpoint == nil || *kind.Query.Endpoint)
}

func sampleQueryBody() map[string]any {
	return map[string]any{"from": "now-1h", "to": "now", "queries": []any{map[string]any{"refId": "A"}}}
}

// fillPath gives a route's path parameters sample values.
func fillPath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "{") {
			parts[i] = "example"
		}
	}
	return strings.Join(parts, "/")
}

// The generated gRPC client also takes optional call options.
type conversionBackend struct {
	client pluginproto.ConversionServiceClient
}

func (b conversionBackend) ConvertObjects(ctx context.Context, req *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	return b.client.ConvertObjects(ctx, req)
}

// Stored metadata is authoritative for both local and backend conversions.
func restoreMetadata(original, converted []byte) ([]byte, error) {
	var stored struct {
		Metadata jsontext.Value `json:"metadata"`
	}
	if err := json.Unmarshal(original, &stored); err != nil {
		return nil, err
	}
	var out map[string]jsontext.Value
	if err := json.Unmarshal(converted, &out); err != nil {
		return nil, err
	}
	if stored.Metadata == nil {
		delete(out, "metadata")
	} else {
		out["metadata"] = stored.Metadata
	}
	return json.Marshal(out)
}
