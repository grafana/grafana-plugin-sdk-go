package testapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1alpha1"
)

// The generated clients and server implementations share the same typed contracts.
var _ testappv1.RouteServer = (*testappv1.CustomRouteClient)(nil)

// The generated route client sends the route's query parameters, and leaves out unset ones.
func TestRouteClientSendsQuery(t *testing.T) {
	handler := newRoutes(nil)
	var paths []string
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		queries = append(queries, r.URL.Query())
		handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	api, err := resourceclient.NewHTTPAPIClient(srv.URL, srv.Client())
	require.NoError(t, err)
	routes, err := testappv1.NewCustomRouteClientFromRegistry(resourceclient.NewClientRegistry(api, resourceclient.DefaultClientConfig()), "default")
	require.NoError(t, err)

	name := "grafana"
	response, err := routes.GetHello(t.Context(), "default", testappv1.GetHelloRequest{Params: testappv1.GetHelloRequestParams{Name: &name}})
	require.NoError(t, err)
	require.Equal(t, "Hello, grafana!", response.Message)
	require.Equal(t, "default", response.Namespace)
	response, err = routes.GetHello(t.Context(), "default", testappv1.GetHelloRequest{})
	require.NoError(t, err)
	require.Equal(t, "Hello, world!", response.Message)
	const hello = "/apis/testapp.ext.grafana.app/v1alpha1/namespaces/default/hello"
	require.Equal(t, []string{hello, hello}, paths)
	require.Equal(t, []url.Values{{"name": {"grafana"}}, {}}, queries)
}

type failingServer struct {
	routeServer
	err error
}

func (s *failingServer) Echo(ctx context.Context, req testappv1.EchoRequest) (*testappv1.EchoResponse, error) {
	return nil, s.err
}

func TestGeneratedRouteErrors(t *testing.T) {
	const prefix = "/apis/testapp.ext.grafana.app/v1alpha1/"
	mux := http.NewServeMux()
	server := &failingServer{}
	testappv1.RegisterRoutes(mux, server)
	for _, query := range []string{"name=one&name=two", "name=%XX"} {
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, httptest.NewRequest(http.MethodGet, prefix+"namespaces/default/hello?"+query, nil))
		require.Equal(t, http.StatusBadRequest, out.Code)
	}
	call := func(body string) *httptest.ResponseRecorder {
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, httptest.NewRequest(http.MethodPost, prefix+"echo", strings.NewReader(body)))
		return out
	}
	server.err = errors.New("private details")
	require.Equal(t, http.StatusBadRequest, call(`{} {}`).Code)
	out := call(`{}`)
	require.Equal(t, http.StatusInternalServerError, out.Code)
	require.NotContains(t, out.Body.String(), "private details")
	server.err = resourceclient.NewServerResponseError(errors.New("edit conflict"), http.StatusConflict)
	out = call(`{}`)
	require.Equal(t, http.StatusConflict, out.Code)
	require.Equal(t, "application/json", out.Header().Get("Content-Type"))
	require.ErrorContains(t, resourceclient.ParseAPIError(out.Body.Bytes(), out.Code, nil), "edit conflict")
}
