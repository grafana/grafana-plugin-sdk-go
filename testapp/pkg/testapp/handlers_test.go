package testapp

import (
	"encoding/json/v2"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/plugintest"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1"
)

// TestHandlers calls the app's handlers with plugintest, without a gRPC server.
// The tests in app_test.go call them through the plugin's server.
func TestHandlers(t *testing.T) {
	handlers := newConfig(t).Handlers
	ctx := types.WithAuthInfo(t.Context(), plugintest.User("default", "alice"))

	t.Run("admission", func(t *testing.T) {
		rsp, err := plugintest.Admit(ctx, handlers.Admission, pluginproto.AdmissionReviewRequest_OPERATION_CREATE,
			widgetV1(t, "  Gizmo  ", testappv1.WidgetSpecSizeLarge, "b", "a"), nil)
		require.NoError(t, err)
		require.True(t, rsp.GetAllowed(), rsp.GetError().GetMessage())
		var mutated testappv1.Widget
		require.NoError(t, json.Unmarshal(rsp.GetObjectBytes(), &mutated))
		require.Equal(t, "Gizmo", mutated.Spec.Title)
	})

	t.Run("conversion", func(t *testing.T) {
		rsp, err := plugintest.Convert(ctx, handlers.Conversion, testappv1.GroupVersion.WithKind("Widget"),
			[]byte(`{"apiVersion":"testapp-app/v1alpha1","kind":"Widget","metadata":{"name":"w1"},"spec":{"title":"Gizmo","size":42}}`))
		require.NoError(t, err)
		require.Nil(t, rsp.GetError(), rsp.GetError().GetMessage())
		var v1 testappv1.Widget
		require.NoError(t, json.Unmarshal(rsp.GetConverted()[0].GetRaw(), &v1))
		require.Equal(t, testappv1.WidgetSpecSizeMedium, v1.Spec.Size)
	})

	t.Run("go-restful route", func(t *testing.T) {
		req, err := plugintest.NewRouteRequest(http.MethodGet, "/apis/testapp.ext.grafana.app/v1alpha1/greet/Alice", nil)
		require.NoError(t, err)
		rsp, err := plugintest.CallRoute(ctx, handlers.CallRoute, req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rsp.Code, string(rsp.Body))
		require.JSONEq(t, `{"message":"Hello, Alice!"}`, string(rsp.Body))
	})

	t.Run("route with the caller", func(t *testing.T) {
		req, err := plugintest.NewRouteRequest(http.MethodGet, "/apis/testapp.ext.grafana.app/v1alpha1/namespaces/default/hello", nil)
		require.NoError(t, err)
		rsp, err := plugintest.CallRoute(ctx, handlers.CallRoute, req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rsp.Code, string(rsp.Body))
		require.JSONEq(t, `{"message":"Hello, alice!","namespace":"default","user":"alice"}`, string(rsp.Body))
	})

	t.Run("route on a widget", func(t *testing.T) {
		w := testappv1.NewWidget()
		w.APIVersion, w.Kind = testappv1.GroupVersion.String(), "Widget"
		w.Name, w.Namespace, w.ResourceVersion = "w1", "default", "1"
		w.Spec = testappv1.WidgetSpec{Title: "Gizmo", Size: testappv1.WidgetSpecSizeLarge, Tags: []string{"blue", "round"}}
		parent, err := json.Marshal(w)
		require.NoError(t, err)
		req, err := plugintest.NewRouteRequest(http.MethodGet, "/apis/testapp-app/v1/namespaces/default/widgets/w1/describe", nil,
			plugintest.WithParent(parent))
		require.NoError(t, err)
		rsp, err := plugintest.CallRoute(ctx, handlers.CallRoute, req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rsp.Code, string(rsp.Body))
		require.JSONEq(t, `{"description":"w1 is a large widget titled \"Gizmo\", tagged blue, round."}`, string(rsp.Body))
	})
}

func TestWidgetRuntimeIdleExpiration(t *testing.T) {
	for _, tc := range []struct {
		name     string
		variable string
		timeout  time.Duration
	}{
		{"code default", "", 5 * time.Minute},
		{"Grafana forwards flat keys", "GF_PLUGIN_INSTANCES_WIDGETS_TESTAPP_APP_IDLE_TIMEOUT", 2 * time.Second},
		{"plugin and resource", "GF_PLUGIN_TESTAPP_APP_INSTANCES_WIDGETS_TESTAPP_APP_IDLE_TIMEOUT", 2 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.variable != "" {
				t.Setenv(tc.variable, "2s")
			}
			synctest.Test(t, func(t *testing.T) {
				config, err := plugin.ConfigureDefaults(Configure)
				require.NoError(t, err)
				before := counterValue(t, "plugins_instance_evictions_total")
				req := pluginproto.CallRouteRequest_builder{
					Group: new(testappv1.APIGroup), Version: new("v1"), Namespace: new("default"),
					Resource: pluginproto.ResourceObject_builder{
						Group: new(testappv1.APIGroup), Version: new("v1"), Namespace: new("default"),
						Resource: new("widgets"), Name: new("w1"), Rv: new("1"),
						Raw: widgetV1(t, "Gizmo", testappv1.WidgetSpecSizeLarge),
					}.Build(),
					Path: new("describe"), Method: new("GET"), Url: new("/apis/testapp-app/v1/namespaces/default/widgets/w1/describe"),
				}.Build()
				for range 2 {
					rsp, err := plugintest.CallRoute(t.Context(), config.Handlers.CallRoute, req)
					require.NoError(t, err)
					require.Equal(t, http.StatusOK, rsp.Code)
					require.Contains(t, string(rsp.Body), "Gizmo")
					time.Sleep(tc.timeout)
					synctest.Wait()
				}
				require.Equal(t, before+2, counterValue(t, "plugins_instance_evictions_total"))
				require.NoError(t, config.Close())
			})
		})
	}
}

func TestSettingsBypassWidgetRuntime(t *testing.T) {
	config, err := plugin.ConfigureDefaults(Configure)
	require.NoError(t, err)
	before := counterValue(t, "plugins_instance_evictions_total")
	req, err := plugintest.NewRouteRequest(http.MethodGet, "/apis/testapp-app/v1/namespaces/default/app/instance/resources/test", nil,
		plugintest.WithParent([]byte(`{"apiVersion":"testapp-app/v1","kind":"Settings","metadata":{"name":"instance","namespace":"default","resourceVersion":"1"},"spec":{"endpoint":"https://example.com"}}`)))
	require.NoError(t, err)
	rsp, err := plugintest.CallRoute(t.Context(), config.Handlers.CallRoute, req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rsp.Code, string(rsp.Body))
	require.JSONEq(t, `{"url":"https://example.com"}`, string(rsp.Body))
	require.NoError(t, config.Close())
	// No widget runtime was created for settings, so shutdown has nothing to retire.
	require.Equal(t, before, counterValue(t, "plugins_instance_evictions_total"))
}
