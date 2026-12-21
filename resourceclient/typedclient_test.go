package resourceclient_test

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
	widgetv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1"
)

func TestTypedClientConstruction(t *testing.T) {
	mux := http.NewServeMux()
	prefix := "/apis/" + widgetv1.APIGroup + "/v1/namespaces/stacks-1/widgets"
	mux.HandleFunc("GET "+prefix+"/one", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		obj := widgetv1.NewWidget()
		obj.Name, obj.Namespace, obj.Spec.Title = "one", "stacks-1", "loaded"
		require.NoError(t, json.MarshalWrite(w, obj))
	})
	mux.HandleFunc("POST "+prefix, func(w http.ResponseWriter, r *http.Request) {
		var obj widgetv1.Widget
		require.NoError(t, json.UnmarshalRead(r.Body, &obj))
		require.Equal(t, "stacks-1", obj.Namespace)
		require.Equal(t, widgetv1.APIGroup+"/v1", obj.APIVersion)
		require.Equal(t, "Widget", obj.Kind)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		require.NoError(t, json.MarshalWrite(w, &obj))
	})
	mux.HandleFunc("PUT "+prefix+"/one/status", func(w http.ResponseWriter, r *http.Request) {
		var obj widgetv1.Widget
		require.NoError(t, json.UnmarshalRead(r.Body, &obj))
		require.Equal(t, "All", r.URL.Query().Get("dryRun"))
		require.Equal(t, "42", obj.ResourceVersion)
		require.Equal(t, widgetv1.WidgetKind().GroupVersionKind(), obj.GroupVersionKind())
		require.Equal(t, "one", obj.Name)
		require.Equal(t, "stacks-1", obj.Namespace)
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.MarshalWrite(w, &obj))
	})
	mux.HandleFunc("GET "+prefix+"/one/describe", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "test", r.Header.Get("X-Example"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"description":"example"}`))
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	api, err := resourceclient.NewHTTPAPIClient(server.URL, server.Client())
	require.NoError(t, err)
	registry := resourceclient.NewClientRegistry(api, resourceclient.DefaultClientConfig())

	// The generated client uses the same concrete registry as generic wrappers.
	generated, err := widgetv1.NewWidgetClientFromRegistry(registry)
	require.NoError(t, err)
	id := resource.Identifier{Namespace: "stacks-1", Name: "one"}
	got, err := generated.Get(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, "loaded", got.Spec.Title)

	status := widgetv1.WidgetStatus{ObservedGeneration: new(int64(7))}
	updated, err := generated.UpdateStatus(t.Context(), id, status, resource.UpdateOptions{
		ResourceVersion: "42", DryRun: true, Subresource: "ignored",
	})
	require.NoError(t, err)
	require.Equal(t, status.ObservedGeneration, updated.Status.ObservedGeneration)
	desc, err := generated.DescribeWidget(t.Context(), id, widgetv1.DescribeWidgetRequest{
		Headers: http.Header{"X-Example": {"test"}},
	})
	require.NoError(t, err)
	require.Equal(t, "example", desc.Description)

	namespaced := resourceclient.NewNamespaced(generated.TypedClient, "stacks-1")
	got, err = namespaced.Get(t.Context(), "one")
	require.NoError(t, err)
	require.Equal(t, "loaded", got.Spec.Title)
	obj := widgetv1.NewWidget()
	obj.Name, obj.Namespace = "two", "overridden"
	created, err := namespaced.Create(t.Context(), obj, resource.CreateOptions{})
	require.NoError(t, err)
	require.Equal(t, "two", created.Name)
	require.Equal(t, "stacks-1", created.Namespace)
}
