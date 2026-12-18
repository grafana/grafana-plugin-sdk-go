package routes

import (
	"bytes"
	"context"
	"math"
	"net/http"
	"strings"

	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// NewHandler adapts an HTTP handler to the v3 route service. Requests retain their
// full /apis/group/version URL. The original protobuf request is available through RequestFromContext.
func NewHandler(handler http.Handler) pluginproto.RouteServiceServer {
	return &routeAdapter{handler: handler}
}

type routeAdapter struct {
	handler http.Handler
}

// CallRoute dispatches the original request URL, including its /apis/group/version
// prefix, through the handler and streams the HTTP response over gRPC.
func (a *routeAdapter) CallRoute(req *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
	ctx := context.WithValue(stream.Context(), requestContextKey{}, req)
	httpReq, err := http.NewRequestWithContext(ctx, req.GetMethod(), req.GetUrl(), bytes.NewReader(req.GetBody()))
	if err != nil {
		return sendError(stream, int32(http.StatusBadRequest), err.Error())
	}
	if !routeURLMatchesScope(req, httpReq.URL.Path) {
		return sendError(stream, int32(http.StatusBadRequest), "route URL does not match the request scope")
	}
	httpReq.Header = routeHeaders(req.GetHeaders())
	httpReq.RequestURI = httpReq.URL.RequestURI()

	rec := newResponseRecorder(stream)
	a.handler.ServeHTTP(rec, httpReq)
	rec.Flush()
	return rec.sendErr
}

// routeURLMatchesScope binds HTTP routing to the scope checked by the gRPC
// service. Standalone adapter calls without API metadata keep their plain URLs.
func routeURLMatchesScope(req *pluginproto.CallRouteRequest, path string) bool {
	if req.GetGroup() == "" {
		return true
	}
	apiPath, ok := strings.CutPrefix(path, "/apis/")
	if !ok || strings.Contains(path, "//") {
		return false
	}
	// A mux must not clean this into a different group or namespace.
	for segment := range strings.SplitSeq(apiPath, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	group, rest, _ := strings.Cut(apiPath, "/")
	version, rest, _ := strings.Cut(rest, "/")
	namespace := ""
	if namespaced, ok := strings.CutPrefix(rest, "namespaces/"); ok {
		namespace, _, _ = strings.Cut(namespaced, "/")
		if namespace == "" {
			return false
		}
	}
	return group == req.GetGroup() && version == req.GetVersion() && namespace == req.GetNamespace()
}

type requestContextKey struct{}

// RequestFromContext returns the original CallRouteRequest supplied to the HTTP
// adapter, or nil outside a route call. Treat the request and its parent as
// read-only; use the generated getters to access metadata and secure values.
func RequestFromContext(ctx context.Context) *pluginproto.CallRouteRequest {
	req, _ := ctx.Value(requestContextKey{}).(*pluginproto.CallRouteRequest)
	return req
}

// routeHeaders flattens the v3 StringList header representation into an http.Header.
func routeHeaders(headers map[string]*pluginproto.StringList) http.Header {
	h := make(http.Header, len(headers))
	for k, v := range headers {
		if v == nil {
			continue
		}
		for _, value := range v.GetValues() {
			h.Add(k, value)
		}
	}
	return h
}

const routeChunkSize = 64 << 10

// responseRecorder is an http.ResponseWriter that translates the
// response into CallRouteResponse messages. It flushes at routeChunkSize or
// when the handler calls Flush. The status code and headers are sent
// only in the first message. They are fixed by the first WriteHeader, Write, or Flush.
type responseRecorder struct {
	stream          grpc.ServerStreamingServer[pluginproto.CallRouteResponse]
	header          http.Header
	committedHeader http.Header
	wroteHeader     bool
	body            bytes.Buffer
	statusCode      int
	sentHeader      bool
	sendErr         error
}

var _ http.Flusher = (*responseRecorder)(nil)

func newResponseRecorder(stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) *responseRecorder {
	return &responseRecorder{
		stream:     stream,
		header:     make(http.Header),
		statusCode: http.StatusOK,
	}
}

func (r *responseRecorder) Header() http.Header {
	return r.header
}

// Write copies b into bounded chunks. A failed send stops this write and all
// subsequent writes. Sent messages own their buffers; handlers may reuse b.
func (r *responseRecorder) Write(b []byte) (int, error) {
	if r.sendErr != nil {
		return 0, r.sendErr
	}
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	written := 0
	for len(b) > 0 {
		n := min(len(b), routeChunkSize-r.body.Len())
		_, _ = r.body.Write(b[:n])
		written += n
		b = b[n:]
		if r.body.Len() == routeChunkSize {
			r.Flush()
			if r.sendErr != nil {
				return written, r.sendErr
			}
		}
	}
	return written, nil
}

func (r *responseRecorder) WriteHeader(statusCode int) {
	if r.wroteHeader {
		return
	}
	r.wroteHeader = true
	r.committedHeader = r.header.Clone()
	r.statusCode = statusCode
}

// Flush implements [http.Flusher] by sending the buffered body as one
// CallRouteResponse message.
func (r *responseRecorder) Flush() {
	if r.sendErr != nil || r.sentHeader && r.body.Len() == 0 {
		return
	}
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	r.sendErr = r.stream.Send(r.toCallRouteResponse())
}

func (r *responseRecorder) toCallRouteResponse() *pluginproto.CallRouteResponse {
	rsp := &pluginproto.CallRouteResponse{}
	if r.body.Len() > 0 {
		rsp.SetBody(r.body.Bytes())
		// Transfer ownership; never reuse storage retained by a sent message.
		r.body = bytes.Buffer{}
	}
	if r.sentHeader {
		return rsp
	}

	headers := make(map[string]*pluginproto.StringList, len(r.committedHeader))
	for k, v := range r.committedHeader {
		sl := &pluginproto.StringList{}
		sl.SetValues(v)
		headers[k] = sl
	}

	code := r.statusCode
	if code < 0 || code > math.MaxInt32 {
		code = http.StatusInternalServerError
	}

	rsp.SetCode(int32(code))
	rsp.SetHeaders(headers)
	r.sentHeader = true
	return rsp
}

func sendError(stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse], code int32, msg string) error {
	rsp := &pluginproto.CallRouteResponse{}
	rsp.SetCode(code)
	if len(msg) > 0 {
		rsp.SetBody([]byte(msg))
	}
	return stream.Send(rsp)
}
