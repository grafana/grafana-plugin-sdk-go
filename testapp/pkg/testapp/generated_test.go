package testapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1alpha1"
)

// The generated route parameter objects copy their parameters.
func TestRouteParamsDeepCopy(t *testing.T) {
	name := "grafana"
	in := testappv1.GetHelloRequestParamsObject{Name: &name}

	out, ok := in.DeepCopyObject().(*testappv1.GetHelloRequestParamsObject)
	require.True(t, ok)
	require.NotNil(t, out.Name)
	require.Equal(t, "grafana", *out.Name)

	name = "changed"
	require.Equal(t, "grafana", *out.Name, "the copy must not share the parameter")
}

// The generated route client sends the route's query parameters, and leaves out unset ones.
func TestRouteClientSendsQuery(t *testing.T) {
	var paths []string
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		queries = append(queries, r.URL.Query())
		_, _ = w.Write([]byte(`{"message":"hi"}`))
	}))
	defer srv.Close()
	api, err := resourceclient.NewHTTPAPIClient(srv.URL, srv.Client())
	require.NoError(t, err)
	routes, err := testappv1.NewCustomRouteClientFromRegistry(resourceclient.NewClientRegistry(api, resourceclient.DefaultClientConfig()), "default")
	require.NoError(t, err)

	name := "grafana"
	_, err = routes.GetHello(t.Context(), "default", testappv1.GetHelloRequest{Params: testappv1.GetHelloRequestParams{Name: &name}})
	require.NoError(t, err)
	_, err = routes.GetHello(t.Context(), "default", testappv1.GetHelloRequest{})
	require.NoError(t, err)
	const hello = "/apis/testapp.ext.grafana.app/v1alpha1/namespaces/default/hello"
	require.Equal(t, []string{hello, hello}, paths)
	require.Equal(t, []url.Values{{"name": {"grafana"}}, {}}, queries)
}
