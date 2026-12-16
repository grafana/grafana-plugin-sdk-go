package plugintest

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"testing"

	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

func TestNewRouteRequest(t *testing.T) {
	req, err := NewRouteRequest(http.MethodGet, "/apis/example.grafana.app/v1/namespaces/default/hello?name=Bob", nil, WithHeader("x-trace", "1"))
	require.NoError(t, err)
	require.Equal(t, "example.grafana.app", req.GetGroup())
	require.Equal(t, "v1", req.GetVersion())
	require.Equal(t, "default", req.GetNamespace())
	require.Equal(t, "hello", req.GetPath())
	require.Equal(t, "/apis/example.grafana.app/v1/namespaces/default/hello?name=Bob", req.GetUrl())
	require.Equal(t, []string{"1"}, req.GetHeaders()["X-Trace"].GetValues())

	req, err = NewRouteRequest(http.MethodPost, "/apis/example.grafana.app/v1/echo", []byte("ping"))
	require.NoError(t, err)
	require.Empty(t, req.GetNamespace(), "a cluster route")
	require.Equal(t, "echo", req.GetPath())
	require.Equal(t, []byte("ping"), req.GetBody())

	parent := []byte(`{"apiVersion":"example.grafana.app/v1","kind":"Widget","metadata":{"name":"w1","namespace":"default","resourceVersion":"7"}}`)
	req, err = NewRouteRequest(http.MethodGet, "/apis/example.grafana.app/v1/namespaces/default/widgets/w1/describe", nil, WithParent(parent))
	require.NoError(t, err)
	require.Equal(t, "describe", req.GetPath(), "relative to the object")
	require.Equal(t, "widgets", req.GetResource().GetResource())
	require.Equal(t, "w1", req.GetResource().GetName())
	require.Equal(t, "7", req.GetResource().GetRv())
	require.Equal(t, parent, req.GetResource().GetRaw())

	_, err = NewRouteRequest(http.MethodGet, "/api/dashboards", nil)
	require.Error(t, err)
	_, err = NewRouteRequest(http.MethodGet, "/apis/example.grafana.app/v1/echo", nil, WithParent(parent))
	require.Error(t, err, "a route on an object names it")
	_, err = NewRouteRequest(http.MethodGet, "/apis/example.grafana.app/v1/namespaces/default/widgets/w1/describe", nil,
		WithParent([]byte(`{"metadata":{"name":"w1"}}`)))
	require.ErrorContains(t, err, "resourceVersion")
}

func TestCallRoute(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /apis/example.grafana.app/v1/namespaces/{namespace}/hello", func(w http.ResponseWriter, r *http.Request) {
		caller, _ := types.AuthInfoFrom(r.Context())
		namespace, err := auth.RequestNamespace(r.Context())
		require.NoError(t, err)
		w.Header().Set("X-Namespace", namespace)
		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprintf(w, "hello, %s", caller.GetUsername())
		w.(http.Flusher).Flush()
		_, _ = w.Write([]byte("!"))
	})
	handler := routes.NewRouteHandler(mux)
	ctx := types.WithAuthInfo(t.Context(), User("default", "alice"))

	req, err := NewRouteRequest(http.MethodGet, "/apis/example.grafana.app/v1/namespaces/default/hello", nil)
	require.NoError(t, err)
	rsp, err := CallRoute(ctx, handler, req)
	require.NoError(t, err)
	require.Equal(t, http.StatusAccepted, rsp.Code)
	require.Equal(t, "default", rsp.Header.Get("X-Namespace"), "the handler sees the request's namespace")
	require.Equal(t, "hello, alice!", string(rsp.Body), "the body of every message")

	t.Run("requests are checked as the server checks them", func(t *testing.T) {
		_, err := CallRoute(ctx, handler, pluginproto.CallRouteRequest_builder{Url: new("/hello")}.Build())
		require.Equal(t, codes.InvalidArgument, status.Code(err), err)
	})

	t.Run("without a handler", func(t *testing.T) {
		_, err := CallRoute(ctx, nil, req)
		require.Equal(t, codes.Unimplemented, status.Code(err), err)
	})
}

type admissionFunc func(context.Context, *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error)

func (f admissionFunc) AdmissionReview(ctx context.Context, req *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	return f(ctx, req)
}

type conversionFunc func(context.Context, *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error)

func (f conversionFunc) ConvertObjects(ctx context.Context, req *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	return f(ctx, req)
}

type widget struct {
	APIVersion string         `json:"apiVersion"`
	Kind       string         `json:"kind"`
	Metadata   map[string]any `json:"metadata"`
}

func TestAdmit(t *testing.T) {
	var got *pluginproto.AdmissionReviewRequest
	var namespace string
	handler := admissionFunc(func(ctx context.Context, req *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
		got = req
		namespace, _ = auth.RequestNamespace(ctx)
		return pluginproto.AdmissionReviewResponse_builder{Allowed: new(true)}.Build(), nil
	})
	obj := widget{APIVersion: "example.grafana.app/v1", Kind: "Widget", Metadata: map[string]any{"name": "w1", "namespace": "default"}}
	old := []byte(`{"apiVersion":"example.grafana.app/v1","kind":"Widget","metadata":{"name":"w1","namespace":"default"}}`)

	rsp, err := Admit(t.Context(), handler, pluginproto.AdmissionReviewRequest_OPERATION_UPDATE, obj, old)
	require.NoError(t, err)
	require.True(t, rsp.GetAllowed())
	require.Equal(t, pluginproto.AdmissionReviewRequest_OPERATION_UPDATE, got.GetOperation())
	require.Equal(t, "example.grafana.app", got.GetKind().GetGroup())
	require.Equal(t, "v1", got.GetKind().GetVersion())
	require.Equal(t, "Widget", got.GetKind().GetKind())
	raw, err := json.Marshal(obj)
	require.NoError(t, err)
	require.JSONEq(t, string(raw), string(got.GetObjectBytes()))
	require.Equal(t, old, got.GetOldObjectBytes(), "JSON is sent as it is")
	require.Equal(t, "default", namespace, "the objects' namespace")

	_, err = Admit(t.Context(), handler, pluginproto.AdmissionReviewRequest_OPERATION_CREATE, widget{Kind: "Widget"}, nil)
	require.ErrorContains(t, err, "apiVersion and a kind")

	rsp, err = Admit(t.Context(), nil, pluginproto.AdmissionReviewRequest_OPERATION_CREATE, obj, nil)
	require.NoError(t, err)
	require.True(t, rsp.GetAllowed(), "without a handler, as hosts allow it")
}

func TestConvert(t *testing.T) {
	var got *pluginproto.ConvertObjectsRequest
	handler := conversionFunc(func(_ context.Context, req *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
		got = req
		return pluginproto.ConvertObjectsResponse_builder{}.Build(), nil
	})
	target := schema.GroupVersionKind{Group: "example.grafana.app", Version: "v2", Kind: "Widget"}
	in := func(ns string) widget {
		return widget{APIVersion: "example.grafana.app/v1", Kind: "Widget", Metadata: map[string]any{"name": "w", "namespace": ns}}
	}

	_, err := Convert(t.Context(), handler, target, in("default"), in("default"))
	require.NoError(t, err)
	require.Equal(t, "v2", got.GetTarget().GetVersion())
	require.Len(t, got.GetObjects(), 2)
	require.Equal(t, "default", got.GetNamespace(), "the namespace the objects share")

	_, err = Convert(t.Context(), handler, target, in("default"), in("other"))
	require.NoError(t, err)
	require.Empty(t, got.GetNamespace())

	_, err = Convert(t.Context(), nil, target, in("default"))
	require.Equal(t, codes.Unimplemented, status.Code(err), err)
}
