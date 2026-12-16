package grpcplugin

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// routeStream returns responses, then err (io.EOF when nil).
type routeStream struct {
	grpc.ClientStream
	responses []*pluginproto.CallRouteResponse
	err       error
}

func (s *routeStream) Recv() (*pluginproto.CallRouteResponse, error) {
	if len(s.responses) == 0 {
		if s.err != nil {
			return nil, s.err
		}
		return nil, io.EOF
	}
	resp := s.responses[0]
	s.responses = s.responses[1:]
	return resp, nil
}

// routeClient records the request and answers with stream, or err.
type routeClient struct {
	got    *pluginproto.CallRouteRequest
	stream *routeStream
	err    error
}

func (c *routeClient) CallRoute(_ context.Context, in *pluginproto.CallRouteRequest) (grpc.ServerStreamingClient[pluginproto.CallRouteResponse], error) {
	c.got = in
	if c.err != nil {
		return nil, c.err
	}
	if c.stream == nil {
		return &routeStream{}, nil
	}
	return c.stream, nil
}

func routeResponse(code int32, headers map[string][]string, body string) *pluginproto.CallRouteResponse {
	h := map[string]*pluginproto.StringList{}
	for k, v := range headers {
		h[k] = pluginproto.StringList_builder{Values: v}.Build()
	}
	return pluginproto.CallRouteResponse_builder{Code: new(code), Headers: h, Body: []byte(body)}.Build()
}

func TestRouteHTTPHandlerRequest(t *testing.T) {
	parent := pluginproto.ResourceObject_builder{
		Resource: new("widgets"), Kind: new("Widget"), Name: new("w1"), Rv: new("7"), Raw: []byte(`{}`),
	}.Build()
	info := RouteInfo{Group: "example.grafana.app", Version: "v1", Namespace: "stacks-1", Path: "/status", Resource: parent}

	client := &routeClient{}
	r := httptest.NewRequestWithContext(WithRouteInfo(t.Context(), info), http.MethodPost, "/apis/example.grafana.app/v1/namespaces/stacks-1/widgets/w1/status?x=1", strings.NewReader(`{"a":1}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Custom", "kept")
	for _, h := range []string{"Authorization", "Cookie", "X-Grafana-Id", "X-Id-Token", "X-Access-Token", "Proxy-Authorization"} {
		r.Header.Set(h, "secret")
	}
	r.Header["authorization"] = []string{"lowercase"} // a non-canonical key

	NewRouteHTTPHandler(client).ServeHTTP(httptest.NewRecorder(), r)

	got := client.got
	require.NotNil(t, got)
	require.Equal(t, http.MethodPost, got.GetMethod())
	require.Equal(t, "/apis/example.grafana.app/v1/namespaces/stacks-1/widgets/w1/status?x=1", got.GetUrl())
	require.Equal(t, "/status", got.GetPath(), "the declared route, not the URL path")
	require.Equal(t, "example.grafana.app", got.GetGroup())
	require.Equal(t, "v1", got.GetVersion())
	require.Equal(t, "stacks-1", got.GetNamespace())
	require.JSONEq(t, `{"a":1}`, string(got.GetBody()))

	headers := map[string][]string{}
	for k, v := range got.GetHeaders() {
		headers[k] = v.GetValues()
	}
	require.Equal(t, map[string][]string{"Content-Type": {"application/json"}, "X-Custom": {"kept"}}, headers, "credential headers are dropped")

	res := got.GetResource()
	require.Equal(t, "example.grafana.app", res.GetGroup())
	require.Equal(t, "v1", res.GetVersion())
	require.Equal(t, "stacks-1", res.GetNamespace())
	require.Equal(t, "Widget", res.GetKind())
	require.Equal(t, "w1", res.GetName())
	require.Equal(t, "7", res.GetRv())
	require.False(t, parent.HasGroup(), "the host's object is not changed")
}

func TestRouteHTTPHandlerKeepsResourceFields(t *testing.T) {
	// A core resource has an empty group, which is kept.
	parent := pluginproto.ResourceObject_builder{Group: new(""), Version: new("v2"), Namespace: new("")}.Build()
	client := &routeClient{}
	ctx := WithRouteInfo(t.Context(), RouteInfo{Group: "example.grafana.app", Version: "v1", Namespace: "stacks-1", Resource: parent})
	NewRouteHTTPHandler(client).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/x", nil))

	res := client.got.GetResource()
	require.Same(t, parent, res)
	require.Empty(t, res.GetGroup())
	require.Equal(t, "v2", res.GetVersion())
}

func TestRouteHTTPHandlerWithoutRouteInfo(t *testing.T) {
	client := &routeClient{}
	NewRouteHTTPHandler(client).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/some/path", nil))

	require.Equal(t, "/some/path", client.got.GetPath())
	require.False(t, client.got.HasGroup())
	require.False(t, client.got.HasResource())
	require.Empty(t, client.got.GetBody())
}

func TestRouteHTTPHandlerResponse(t *testing.T) {
	client := &routeClient{stream: &routeStream{responses: []*pluginproto.CallRouteResponse{
		routeResponse(http.StatusCreated, map[string][]string{
			"x-plugin":                {"a", "b"},
			"Set-Cookie":              {"session=1"},
			"Connection":              {"X-Drop, keep-alive"},
			"X-Drop":                  {"named in Connection"},
			"Transfer-Encoding":       {"chunked"},
			"Content-Security-Policy": {"default-src *"},
		}, "hello "),
		routeResponse(0, nil, "world"),
	}}}
	w := httptest.NewRecorder()
	NewRouteHTTPHandler(client).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x", nil))

	require.Equal(t, http.StatusCreated, w.Code)
	require.Equal(t, "hello world", w.Body.String())
	require.Equal(t, []string{"a", "b"}, w.Header().Values("X-Plugin"))
	require.Equal(t, "sandbox", w.Header().Get("Content-Security-Policy"))
	require.Equal(t, "application/json", w.Header().Get("Content-Type"))
	for _, h := range []string{"Set-Cookie", "Connection", "X-Drop", "Transfer-Encoding"} {
		require.Empty(t, w.Header().Values(h), h)
	}
	require.True(t, w.Flushed)
}

func TestRouteHTTPHandlerNoContent(t *testing.T) {
	client := &routeClient{stream: &routeStream{responses: []*pluginproto.CallRouteResponse{routeResponse(http.StatusNoContent, nil, "")}}}
	w := httptest.NewRecorder()
	NewRouteHTTPHandler(client).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/x", nil))

	require.Equal(t, http.StatusNoContent, w.Code)
	require.Empty(t, w.Header().Get("Content-Type"))
}

func TestRouteHTTPHandlerErrors(t *testing.T) {
	tests := []struct {
		name    string
		client  RouteClient
		code    int
		reason  metav1.StatusReason
		message string
	}{
		{"no client", nil, http.StatusInternalServerError, metav1.StatusReasonInternalError, "no route client"},
		{"kubernetes status", &routeClient{err: apierrors.NewServiceUnavailable("starting")}, http.StatusServiceUnavailable, metav1.StatusReasonServiceUnavailable, "starting"},
		{"wrapped kubernetes status", &routeClient{err: errors.Join(errors.New("ctx"), apierrors.NewNotFound(metav1.SchemeGroupVersion.WithResource("widgets").GroupResource(), "w1"))}, http.StatusNotFound, metav1.StatusReasonNotFound, "w1"},
		{"grpc status", &routeClient{err: status.Error(codes.PermissionDenied, "wrong audience")}, http.StatusForbidden, metav1.StatusReasonForbidden, "wrong audience"},
		{"grpc status the caller can't fix", &routeClient{err: status.Error(codes.Internal, "boom")}, http.StatusInternalServerError, metav1.StatusReasonInternalError, "boom"},
		{"other error", &routeClient{err: errors.New("dial failed")}, http.StatusInternalServerError, metav1.StatusReasonInternalError, "dial failed"},
		{"stream error before the response", &routeClient{stream: &routeStream{err: status.Error(codes.Unavailable, "gone")}}, http.StatusServiceUnavailable, metav1.StatusReasonServiceUnavailable, "gone"},
		{"invalid status code", &routeClient{stream: &routeStream{responses: []*pluginproto.CallRouteResponse{routeResponse(42, nil, "")}}}, http.StatusInternalServerError, metav1.StatusReasonInternalError, "HTTP status 42"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var client RouteClient
			if tt.client != nil {
				client = tt.client
			}
			w := httptest.NewRecorder()
			NewRouteHTTPHandler(client).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x", nil))

			require.Equal(t, tt.code, w.Code)
			require.Equal(t, "application/json", w.Header().Get("Content-Type"))
			var got metav1.Status
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			require.Equal(t, "Status", got.Kind)
			require.Equal(t, metav1.StatusFailure, got.Status)
			require.Equal(t, int32(tt.code), got.Code)
			require.Equal(t, tt.reason, got.Reason)
			require.Contains(t, got.Message, tt.message)
		})
	}
}

func TestRouteHTTPHandlerStreamErrorAfterResponse(t *testing.T) {
	client := &routeClient{stream: &routeStream{
		responses: []*pluginproto.CallRouteResponse{routeResponse(http.StatusOK, nil, "partial")},
		err:       status.Error(codes.Unavailable, "gone"),
	}}
	w := httptest.NewRecorder()
	NewRouteHTTPHandler(client).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x", nil))

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "partial", w.Body.String(), "the response already started, so it is cut short")
}

func TestReadRequestBody(t *testing.T) {
	for _, tt := range []struct {
		name     string
		body     string
		declared int64
	}{
		{"declared", "hello", 5},
		{"unknown length", "hello", -1},
		{"longer than declared", "hello world", 5},
		{"shorter than declared", "hi", 5},
		{"large", strings.Repeat("x", 3<<20), 3 << 20},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/x", io.NopCloser(strings.NewReader(tt.body)))
			r.ContentLength = tt.declared
			got, err := readRequestBody(r)
			require.NoError(t, err)
			require.Equal(t, tt.body, string(got))
		})
	}
}
