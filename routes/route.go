package routes

import (
	"bytes"
	"context"
	"math"
	"net/http"
	"net/url"

	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v4/genproto/v3/plugin"
)

// NewRouteHandler adapts an HTTP handler to the v3 route service. Requests retain their
// full /apis/group/version URL. The original protobuf request is available through RequestFromContext.
func NewRouteHandler(handler http.Handler) pluginproto.RouteServiceServer {
	return &routeAdapter{handler: handler}
}

type routeAdapter struct {
	handler http.Handler
}

// CallRoute dispatches the original request URL, including its /apis/group/version
// prefix, through the handler and streams the HTTP response over gRPC.
func (a *routeAdapter) CallRoute(req *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
	u, err := url.Parse(req.GetUrl())
	if err != nil {
		return sendError(stream, int32(http.StatusBadRequest), err.Error())
	}
	ctx := context.WithValue(stream.Context(), requestContextKey{}, req)
	httpReq, err := http.NewRequestWithContext(ctx, req.GetMethod(), u.String(), bytes.NewReader(req.GetBody()))
	if err != nil {
		return sendError(stream, int32(http.StatusBadRequest), err.Error())
	}
	httpReq.Header = routeHeaders(req.GetHeaders())
	httpReq.RequestURI = u.RequestURI()

	rec := newResponseRecorder(stream)
	a.handler.ServeHTTP(rec, httpReq)
	rec.Flush()
	return rec.sendErr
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

// responseRecorder is an http.ResponseWriter that translates the
// response into CallRouteResponse messages. It buffers the body until Flush is
// called, then sends it as one message. The status code and headers are sent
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

// Write buffers b until the next Flush. It returns the error from a previous
// failed send, so a handler stops writing once the caller has gone away.
func (r *responseRecorder) Write(b []byte) (int, error) {
	if r.sendErr != nil {
		return 0, r.sendErr
	}
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return r.body.Write(b)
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
	r.body.Reset()
}

func (r *responseRecorder) toCallRouteResponse() *pluginproto.CallRouteResponse {
	rsp := &pluginproto.CallRouteResponse{}
	if r.body.Len() > 0 {
		rsp.SetBody(bytes.Clone(r.body.Bytes()))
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
