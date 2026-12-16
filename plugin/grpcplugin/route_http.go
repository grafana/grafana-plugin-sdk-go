package grpcplugin

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/textproto"
	"slices"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// RouteInfo is what a host knows about a route request beyond its URL: the API
// group, version and namespace it was called in, the route's declared path,
// and, for a subresource route, the parent object.
type RouteInfo struct {
	Group     string
	Version   string
	Namespace string
	// Path is the route as the manifest declares it, such as "/search" or a
	// subresource name. The request URL still carries the concrete path.
	Path string
	// Resource is the parent object of a subresource route. The host sets its
	// resource, kind, name and, when the object exists, its resourceVersion, raw
	// JSON and decrypted secure values. An unset group, version or namespace is
	// filled from the RouteInfo.
	Resource *pluginproto.ResourceObject
}

type routeInfoKey struct{}

// WithRouteInfo returns a context that gives [NewRouteHTTPHandler] the route
// metadata of the request.
func WithRouteInfo(ctx context.Context, info RouteInfo) context.Context {
	return context.WithValue(ctx, routeInfoKey{}, info)
}

func routeInfoFrom(ctx context.Context) (RouteInfo, bool) {
	info, ok := ctx.Value(routeInfoKey{}).(RouteInfo)
	return info, ok
}

// NewRouteHTTPHandler returns an HTTP handler that forwards each request to the
// plugin's route service and writes the plugin's response. Hosts add the
// request's [RouteInfo] with [WithRouteInfo]; without it the plugin gets only
// the method, URL, headers and body.
//
// The caller's credentials are not forwarded: Authorization, Cookie,
// X-Grafana-Id and the other credential headers are dropped, and the caller
// reaches the plugin only as the access token the client adds (see
// [WithAuthentication]). The Host header is not forwarded either.
//
// The plugin's response headers are filtered as Grafana filters plugin resource
// responses: Set-Cookie, the hop-by-hop headers and the headers named in
// Connection are dropped, Content-Security-Policy is "sandbox", and a response
// without a Content-Type, other than a 204, is application/json.
//
// Errors are written as a Kubernetes Status. An error with a Kubernetes status,
// such as one from k8s.io/apimachinery/pkg/api/errors, keeps it; a gRPC status
// that describes the caller's request maps to the matching HTTP status, so a
// plugin rejecting the caller's token is a 403. Other errors are a 500.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
func NewRouteHTTPHandler(client RouteClient) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if client == nil {
			writeRouteError(w, errors.New("no route client is configured"))
			return
		}
		req, err := routeRequestFromHTTP(r)
		if err != nil {
			writeRouteError(w, err)
			return
		}
		stream, err := client.CallRoute(r.Context(), req)
		if err != nil {
			writeRouteError(w, err)
			return
		}
		forwardRouteResponse(w, stream)
	})
}

// credentialHeaders carry the caller's credentials to the host. The plugin gets
// the caller only as the delegated access token.
var credentialHeaders = []string{
	"Authorization",
	"Proxy-Authorization",
	"Cookie",
	"X-Grafana-Id",
	"X-Id-Token",
	"X-Access-Token",
}

// isCredentialHeader matches case-insensitively, because hosts may build header
// maps with non-canonical keys.
func isCredentialHeader(key string) bool {
	return slices.ContainsFunc(credentialHeaders, func(name string) bool { return strings.EqualFold(key, name) })
}

// maxBodyPrealloc bounds how much of a declared body length is allocated
// before the body is read.
const maxBodyPrealloc = 1 << 20

// readRequestBody uses the declared length as a bounded allocation hint, and
// reads to EOF whatever the body's real length.
func readRequestBody(r *http.Request) ([]byte, error) {
	if r.Body == nil || r.Body == http.NoBody {
		return nil, nil
	}
	if r.ContentLength <= 0 {
		return io.ReadAll(r.Body)
	}
	// One byte more than the body, so reading to EOF does not grow the buffer.
	b := make([]byte, 0, min(r.ContentLength, maxBodyPrealloc)+1)
	for {
		n, err := r.Body.Read(b[len(b):cap(b)])
		b = b[:len(b)+n]
		if err != nil {
			if err == io.EOF { //nolint:errorlint // as io.ReadAll, only a bare EOF ends the body
				return b, nil
			}
			return b, err
		}
		if len(b) == cap(b) {
			b = slices.Grow(b, cap(b))
		}
	}
}

func routeRequestFromHTTP(r *http.Request) (*pluginproto.CallRouteRequest, error) {
	body, err := readRequestBody(r)
	if err != nil {
		return nil, err
	}

	headers := make(map[string]*pluginproto.StringList, len(r.Header))
	for key, values := range r.Header {
		if isCredentialHeader(key) {
			continue
		}
		headers[key] = pluginproto.StringList_builder{Values: values}.Build()
	}

	build := pluginproto.CallRouteRequest_builder{
		Method:  new(r.Method),
		Path:    new(r.URL.Path),
		Url:     new(r.URL.String()),
		Headers: headers,
	}
	if len(body) > 0 {
		build.Body = body
	}
	if info, ok := routeInfoFrom(r.Context()); ok {
		build.Group, build.Version, build.Namespace, build.Path = new(info.Group), new(info.Version), new(info.Namespace), new(info.Path)
		build.Resource = routeResource(info)
	}
	return build.Build(), nil
}

// routeResource fills the parent's unset group, version and namespace from
// info. A field the host set is kept, even when empty, as it is for a core or
// cluster-scoped resource. The host's object may be shared by requests, so a
// copy is filled.
func routeResource(info RouteInfo) *pluginproto.ResourceObject {
	obj := info.Resource
	if obj == nil || (obj.HasGroup() && obj.HasVersion() && obj.HasNamespace()) {
		return obj
	}
	obj = proto.CloneOf(obj)
	if !obj.HasGroup() {
		obj.SetGroup(info.Group)
	}
	if !obj.HasVersion() {
		obj.SetVersion(info.Version)
	}
	if !obj.HasNamespace() {
		obj.SetNamespace(info.Namespace)
	}
	return obj
}

func forwardRouteResponse(w http.ResponseWriter, stream pluginproto.RouteService_CallRouteClient) {
	wroteHeader := false
	// ResponseController finds a Flusher behind wrappers that only implement
	// Unwrap.
	controller := http.NewResponseController(w)
	for {
		resp, err := stream.Recv()
		if err == io.EOF { //nolint:errorlint // only a bare EOF ends the stream
			return
		}
		if err != nil {
			if !wroteHeader {
				writeRouteError(w, err)
			}
			return
		}
		if !wroteHeader {
			if err := writeRouteResponseHeader(w, resp); err != nil {
				writeRouteError(w, err)
				return
			}
			wroteHeader = true
		}
		if _, err := w.Write(resp.GetBody()); err != nil { //nolint:gosec // the plugin's own response, sent with CSP sandbox
			return
		}
		// Best effort: a writer that can't flush still gets the whole response.
		_ = controller.Flush()
	}
}

// apiStatus is k8s.io/apimachinery/pkg/api/errors.APIStatus.
type apiStatus interface {
	Status() metav1.Status
}

func writeRouteError(w http.ResponseWriter, err error) {
	var withStatus apiStatus
	if errors.As(err, &withStatus) {
		writeStatus(w, withStatus.Status())
		return
	}
	if st, ok := status.FromError(err); ok {
		if code, reason, ok := httpStatusFromGRPC(st.Code()); ok {
			writeStatus(w, metav1.Status{Status: metav1.StatusFailure, Code: code, Reason: reason, Message: st.Message()})
			return
		}
	}
	writeStatus(w, metav1.Status{
		Status:  metav1.StatusFailure,
		Code:    http.StatusInternalServerError,
		Reason:  metav1.StatusReasonInternalError,
		Message: "call route: " + err.Error(),
	})
}

func writeStatus(w http.ResponseWriter, s metav1.Status) {
	if s.Code == 0 {
		s.Code = http.StatusInternalServerError
	}
	s.Kind, s.APIVersion = "Status", "v1"
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(int(s.Code))
	_ = json.MarshalWrite(w, s)
}

// httpStatusFromGRPC maps the codes that describe the caller's request. Codes
// such as FailedPrecondition and Internal describe a failing plugin, which the
// caller cannot fix, and stay a 500.
func httpStatusFromGRPC(code codes.Code) (int32, metav1.StatusReason, bool) {
	switch code {
	case codes.InvalidArgument, codes.OutOfRange:
		return http.StatusBadRequest, metav1.StatusReasonBadRequest, true
	case codes.Unauthenticated:
		return http.StatusUnauthorized, metav1.StatusReasonUnauthorized, true
	case codes.PermissionDenied:
		return http.StatusForbidden, metav1.StatusReasonForbidden, true
	case codes.NotFound:
		return http.StatusNotFound, metav1.StatusReasonNotFound, true
	case codes.AlreadyExists:
		return http.StatusConflict, metav1.StatusReasonAlreadyExists, true
	case codes.Aborted:
		return http.StatusConflict, metav1.StatusReasonConflict, true
	case codes.ResourceExhausted:
		return http.StatusTooManyRequests, metav1.StatusReasonTooManyRequests, true
	case codes.Unimplemented:
		return http.StatusNotImplemented, metav1.StatusReasonMethodNotAllowed, true
	case codes.Unavailable:
		return http.StatusServiceUnavailable, metav1.StatusReasonServiceUnavailable, true
	case codes.DeadlineExceeded:
		return http.StatusGatewayTimeout, metav1.StatusReasonTimeout, true
	default:
		return 0, "", false
	}
}

func writeRouteResponseHeader(w http.ResponseWriter, resp *pluginproto.CallRouteResponse) error {
	code := int(resp.GetCode())
	if code == 0 {
		code = http.StatusOK
	}
	if code < 100 || code > 999 {
		return status.Errorf(codes.Internal, "the plugin answered with HTTP status %d", code)
	}

	headers := http.Header{}
	for key, list := range resp.GetHeaders() {
		if values := list.GetValues(); len(values) > 0 {
			key = textproto.CanonicalMIMEHeaderKey(key)
			headers[key] = append(headers[key], values...)
		}
	}
	removeResponseHeaders(headers)
	dst := w.Header()
	for key, values := range headers {
		dst[key] = append(dst[key], values...)
	}
	dst.Set("Content-Security-Policy", "sandbox")
	if code != http.StatusNoContent && dst.Get("Content-Type") == "" {
		dst.Set("Content-Type", "application/json")
	}
	w.WriteHeader(code)
	return nil
}

// hopHeaders describe one connection and are not forwarded. The list is
// net/http/httputil.ReverseProxy's, with User-Agent, as Grafana uses for plugin
// resource responses.
var hopHeaders = []string{
	"Connection",
	"Proxy-Connection",
	"Keep-Alive",
	"Proxy-Authenticate",
	"Proxy-Authorization",
	"Te",
	"Trailer",
	"Transfer-Encoding",
	"Upgrade",
	"User-Agent",
}

// removeResponseHeaders drops the headers named in Connection, the hop-by-hop
// headers and Set-Cookie. The keys of h must be canonical.
func removeResponseHeaders(h http.Header) {
	for _, field := range h["Connection"] {
		for name := range strings.SplitSeq(field, ",") {
			if name = textproto.TrimString(name); name != "" {
				delete(h, textproto.CanonicalMIMEHeaderKey(name))
			}
		}
	}
	for _, name := range hopHeaders {
		delete(h, name)
	}
	delete(h, "Set-Cookie")
}
