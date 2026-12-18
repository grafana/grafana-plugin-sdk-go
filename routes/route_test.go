package routes

import (
	"context"
	"github.com/emicklei/go-restful/v3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
	"io"
	"net/http"
	"testing"
)

// fakeStream is a minimal grpc.ServerStreamingServer[*pluginproto.CallRouteResponse]
// that records the responses sent to it.
type fakeStream struct {
	ctx     context.Context
	sent    []*pluginproto.CallRouteResponse
	sendErr error
}

func (s *fakeStream) Send(rsp *pluginproto.CallRouteResponse) error {
	if s.sendErr != nil {
		return s.sendErr
	}
	s.sent = append(s.sent, rsp)
	return nil
}
func (s *fakeStream) Context() context.Context   { return s.ctx }
func (*fakeStream) SendMsg(any) error            { return nil }
func (*fakeStream) RecvMsg(any) error            { return nil }
func (*fakeStream) SetHeader(metadata.MD) error  { return nil }
func (*fakeStream) SendHeader(metadata.MD) error { return nil }
func (*fakeStream) SetTrailer(metadata.MD)       {}

func newStream() *fakeStream {
	return &fakeStream{ctx: context.Background()}
}

func TestRestfulRouteAdapter_FullURL(t *testing.T) {
	for _, tt := range []struct {
		name      string
		route     string
		url       string
		path      string
		namespace string
		parent    *pluginproto.ResourceObject
	}{
		{name: "cluster", route: "/foo", url: "/apis/test.grafana.app/v1alpha1/foo?query=a%2Bb&query=c", path: "foo"},
		{name: "namespaced", route: "/namespaces/{namespace}/bar", url: "/apis/test.grafana.app/v1alpha1/namespaces/default/bar?query=a%2Bb&query=c", path: "bar", namespace: "default"},
		{name: "resource", route: "/namespaces/{namespace}/things/{name}/baz", url: "/apis/test.grafana.app/v1alpha1/namespaces/default/things/example/baz?query=a%2Bb&query=c", path: "baz", namespace: "default", parent: pluginproto.ResourceObject_builder{Resource: new("things"), Name: new("example")}.Build()},
		{name: "escaped path", route: "/foo/{value}", url: "/apis/test.grafana.app/v1alpha1/foo/a%2Bb?query=a%2Bb&query=c", path: "foo/{value}"},
		{name: "absolute URL", route: "/foo", url: "https://example.com/apis/test.grafana.app/v1alpha1/foo?query=a%2Bb&query=c", path: "foo"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			ws := new(restful.WebService).Path("/apis/test.grafana.app/v1alpha1")
			ws.Route(ws.POST(tt.route).To(func(r *restful.Request, w *restful.Response) {
				called = true
				require.Equal(t, tt.url, r.Request.URL.String())
				require.Equal(t, []string{"a+b", "c"}, r.Request.URL.Query()["query"])
				require.Equal(t, "example", r.Request.Header.Get("X-Test"))
				body, err := io.ReadAll(r.Request.Body)
				require.NoError(t, err)
				require.Equal(t, "payload", string(body))
				info := RequestFromContext(r.Request.Context())
				require.NotNil(t, info)
				require.Equal(t, "test.grafana.app", info.GetGroup())
				require.Equal(t, "v1alpha1", info.GetVersion())
				require.Equal(t, tt.namespace, info.GetNamespace())
				if tt.parent != nil {
					require.Equal(t, tt.parent.GetName(), info.GetResource().GetName())
					require.Equal(t, tt.parent.GetResource(), info.GetResource().GetResource())
				}
				w.WriteHeader(http.StatusCreated)
				_, err = w.Write([]byte("ok"))
				require.NoError(t, err)
			}))
			adapter := &routeAdapter{handler: restful.NewContainer().Add(ws)}
			req := pluginproto.CallRouteRequest_builder{
				Group: new("test.grafana.app"), Version: new("v1alpha1"),
				Namespace: &tt.namespace, Resource: tt.parent, Path: &tt.path,
				Method: new(http.MethodPost), Url: &tt.url, Body: []byte("payload"),
				Headers: map[string]*pluginproto.StringList{"X-Test": pluginproto.StringList_builder{Values: []string{"example"}}.Build()},
			}.Build()
			stream := newStream()
			require.NoError(t, adapter.CallRoute(req, stream))
			require.True(t, called, "full API route was not reached")
			require.Len(t, stream.sent, 1)
			require.Equal(t, int32(http.StatusCreated), stream.sent[0].GetCode())
			require.Equal(t, "ok", string(stream.sent[0].GetBody()))
		})
	}
}

func TestRestfulRouteAdapter_InvalidURL(t *testing.T) {
	adapter := &routeAdapter{handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler must not be called for an invalid URL")
	})}
	req := &pluginproto.CallRouteRequest{}
	req.SetUrl("://not-a-url")

	stream := newStream()
	require.NoError(t, adapter.CallRoute(req, stream))
	require.Len(t, stream.sent, 1)
	require.Equal(t, int32(http.StatusBadRequest), stream.sent[0].GetCode())
}

func TestHTTPRouteAdapter_ResponseCommit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		write  func(http.ResponseWriter)
		status int
	}{
		{"explicit status", func(w http.ResponseWriter) { w.WriteHeader(http.StatusCreated) }, http.StatusCreated},
		{"implicit status", func(w http.ResponseWriter) { _, _ = w.Write([]byte("body")) }, http.StatusOK},
		{"flush", func(w http.ResponseWriter) { w.(http.Flusher).Flush() }, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := NewHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-Test", "original")
				tc.write(w)
				w.Header().Set("X-Test", "changed")
				w.WriteHeader(http.StatusInternalServerError)
			}))
			stream := newStream()
			require.NoError(t, a.CallRoute(&pluginproto.CallRouteRequest{}, stream))
			require.Len(t, stream.sent, 1)
			require.Equal(t, int32(tc.status), stream.sent[0].GetCode())
			require.Equal(t, []string{"original"}, stream.sent[0].GetHeaders()["X-Test"].GetValues())
		})
	}
}

func TestRouteHandlerMetadataAndStreaming(t *testing.T) {
	values := map[string]string{"token": "secret"}
	handler := NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := RequestFromContext(r.Context())
		require.Equal(t, "example.app", info.GetGroup())
		require.Equal(t, "v1", info.GetVersion())
		require.Equal(t, "tenant", info.GetNamespace())
		parent := info.GetResource()
		require.Equal(t, "Settings", parent.GetKind())
		require.Equal(t, "settings", parent.GetResource())
		require.Equal(t, "instance", parent.GetName())
		require.Equal(t, "7", parent.GetRv())
		require.JSONEq(t, `{"spec":{}}`, string(parent.GetRaw()))
		require.Equal(t, "secret", parent.GetDecryptedSecureValues()["token"])
		require.Equal(t, "/apis/example.app/v1/namespaces/tenant/stream?q=a%2Bb", r.RequestURI)
		w.Header().Set("X-Test", "value")
		w.WriteHeader(http.StatusAccepted)
		_, err := w.Write([]byte("first"))
		require.NoError(t, err)
		w.(http.Flusher).Flush()
		_, err = w.Write([]byte("second"))
		require.NoError(t, err)
	}))
	request := pluginproto.CallRouteRequest_builder{
		Group: new("example.app"), Version: new("v1"), Namespace: new("tenant"), Method: new("GET"), Url: new("/apis/example.app/v1/namespaces/tenant/stream?q=a%2Bb"),
		Resource: pluginproto.ResourceObject_builder{Kind: new("Settings"), Resource: new("settings"), Name: new("instance"), Rv: new("7"), Raw: []byte(`{"spec":{}}`), DecryptedSecureValues: values}.Build(),
	}.Build()
	stream := newStream()
	require.NoError(t, handler.CallRoute(request, stream))
	require.Equal(t, "secret", values["token"])
	require.Len(t, stream.sent, 2)
	require.EqualValues(t, http.StatusAccepted, stream.sent[0].GetCode())
	require.Equal(t, "first", string(stream.sent[0].GetBody()))
	require.Equal(t, []string{"value"}, stream.sent[0].GetHeaders()["X-Test"].GetValues())
	require.Zero(t, stream.sent[1].GetCode())
	require.Empty(t, stream.sent[1].GetHeaders())
	require.Equal(t, "second", string(stream.sent[1].GetBody()))
}

func TestRequestFromContext(t *testing.T) {
	require.Nil(t, RequestFromContext(t.Context()))
	parent := pluginproto.ResourceObject_builder{Group: new("example.app"), Version: new("v2"), Name: new("a")}.Build()
	req := pluginproto.CallRouteRequest_builder{Group: new("example.app"), Version: new("v1"), Method: new("GET"), Url: new("/apis/example.app/v1/route"), Resource: parent}.Build()
	h := NewHandler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got := RequestFromContext(r.Context())
		require.Same(t, req, got)
		require.Same(t, parent, got.GetResource())
		require.Equal(t, "v1", got.GetVersion())
		require.Equal(t, "v2", got.GetResource().GetVersion())
	}))
	require.NoError(t, h.CallRoute(req, newStream()))
}

func TestRouteHandlerChunksOwnTheirBodies(t *testing.T) {
	stream := newStream()
	body := make([]byte, 2*routeChunkSize+13)
	for i := range body {
		body[i] = byte(i)
	}
	original := append([]byte(nil), body...)
	handler := NewHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Test", "original")
		w.WriteHeader(http.StatusAccepted)
		n, err := w.Write(body)
		require.NoError(t, err)
		require.Equal(t, len(body), n)
		require.Len(t, stream.sent, 2, "full chunks must send before the handler returns")
		clear(body) // HTTP handlers may reuse the caller's buffer after Write.
		w.Header().Set("X-Test", "changed")
		w.(http.Flusher).Flush()
		_, err = w.Write([]byte("tail"))
		require.NoError(t, err)
	}))
	require.NoError(t, handler.CallRoute(&pluginproto.CallRouteRequest{}, stream))
	require.Len(t, stream.sent, 4)
	var got []byte
	for i, chunk := range stream.sent {
		require.LessOrEqual(t, len(chunk.GetBody()), routeChunkSize)
		got = append(got, chunk.GetBody()...)
		if i > 0 {
			require.Zero(t, chunk.GetCode())
			require.Empty(t, chunk.GetHeaders())
		}
	}
	require.Equal(t, append(original, []byte("tail")...), got)
	require.EqualValues(t, http.StatusAccepted, stream.sent[0].GetCode())
	require.Equal(t, []string{"original"}, stream.sent[0].GetHeaders()["X-Test"].GetValues())
}

func TestRouteHandlerChunkSendFailure(t *testing.T) {
	stream := newStream()
	stream.sendErr = io.ErrClosedPipe
	handler := NewHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n, err := w.Write(make([]byte, 2*routeChunkSize))
		require.Equal(t, routeChunkSize, n)
		require.ErrorIs(t, err, io.ErrClosedPipe)
		n, err = w.Write([]byte("more"))
		require.Zero(t, n)
		require.ErrorIs(t, err, io.ErrClosedPipe)
	}))
	require.ErrorIs(t, handler.CallRoute(&pluginproto.CallRouteRequest{}, stream), io.ErrClosedPipe)
}

func TestRouteURLMatchesAuthenticatedScope(t *testing.T) {
	for _, target := range []string{
		"/apis/other.app/v1/namespaces/tenant-a/route",
		"/apis/example.app/v2/namespaces/tenant-a/route",
		"/apis/example.app/v1/namespaces/tenant-b/route",
		"https://example.com/apis/example.app/v1/namespaces/tenant-b/route",
		"/apis/example.app/v1/namespaces/tenant-a/../tenant-b/route",
		"/apis/example.app/v1/namespaces/tenant-a/%2e%2e/tenant-b/route",
		"/apis/example.app/v1/namespaces//tenant-a/route",
		"/apis/example.app/v1/route",
	} {
		t.Run(target, func(t *testing.T) {
			handler := NewHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("mismatched URL reached handler") }))
			request := pluginproto.CallRouteRequest_builder{Group: new("example.app"), Version: new("v1"), Namespace: new("tenant-a"), Method: new("GET"), Url: new(target)}.Build()
			stream := newStream()
			require.NoError(t, handler.CallRoute(request, stream))
			require.Len(t, stream.sent, 1)
			require.EqualValues(t, http.StatusBadRequest, stream.sent[0].GetCode())
		})
	}
}
