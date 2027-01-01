package testapp

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	goplugin "github.com/hashicorp/go-plugin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/grpcplugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/pluginconfig"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/manifestdata"

	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1"
	testappv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1alpha1"
)

// clients calls the test app over the grafana.plugin.v3 services.
type clients struct {
	admission  pluginproto.AdmissionServiceClient
	conversion pluginproto.ConversionServiceClient
	route      pluginproto.RouteServiceClient
	health     pluginproto.HealthServiceClient
	metrics    pluginproto.MetricsServiceClient
	data       pluginproto.DataServiceClient
	signer     jose.Signer
}

// serve serves the test app as plugin.Run does in server mode with authentication skipped: the
// same adapters, behind the same authentication interceptors.
func serve(t *testing.T) clients {
	t.Helper()
	return serveWithOptions(t, newConfig(t))
}

func newConfig(tb testing.TB) plugin.RunOpts {
	tb.Helper()
	config, err := plugin.ConfigureDefaults(Configure)
	require.NoError(tb, err)
	tb.Cleanup(func() { require.NoError(tb, config.Close()) })
	return config
}

func serveWithOptions(tb testing.TB, setup plugin.RunOpts) clients {
	tb.Helper()

	plugins := grpcplugin.NewPluginSet(setup.Handlers.Admission, setup.Handlers.Conversion, setup.Handlers.CallRoute, setup.Handlers.QueryChunkedData, grpcplugin.NewHealthHandler(setup.Handlers.CheckHealth.CheckHealth, setup.Healthy), grpcplugin.NewMetricsHandler(), auth.Settings{InsecureSkipAuthentication: true}, "")
	reqAuth := auth.NewRequestAuthenticator(auth.Settings{InsecureSkipAuthentication: true})
	server := grpc.NewServer(
		grpc.ChainUnaryInterceptor(reqAuth.UnaryServerInterceptor()),
		grpc.ChainStreamInterceptor(reqAuth.StreamServerInterceptor()),
	)
	for _, p := range plugins {
		require.NoError(tb, p.(goplugin.GRPCPlugin).GRPCServer(nil, server))
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(tb, err)
	go func() { _ = server.Serve(listener) }()
	tb.Cleanup(server.Stop)

	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(tb, err)
	tb.Cleanup(func() { _ = conn.Close() })

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(tb, err)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, (&jose.SignerOptions{}).WithType("at+jwt"))
	require.NoError(tb, err)

	return clients{
		admission:  pluginproto.NewAdmissionServiceClient(conn),
		conversion: pluginproto.NewConversionServiceClient(conn),
		route:      pluginproto.NewRouteServiceClient(conn),
		health:     pluginproto.NewHealthServiceClient(conn),
		metrics:    pluginproto.NewMetricsServiceClient(conn),
		data:       pluginproto.NewDataServiceClient(conn),
		signer:     signer,
	}
}

// as returns ctx with an access token for user in namespace, as the dev server sends.
func (c clients) as(t *testing.T, ctx context.Context, user, namespace string) context.Context {
	t.Helper()
	claims, err := json.Marshal(map[string]any{
		"sub":       "access-policy:grafana",
		"namespace": namespace,
		"act":       map[string]any{"sub": "user:1", "identifier": "1", "type": "user", "username": user},
	})
	require.NoError(t, err)
	signed, err := c.signer.Sign(claims)
	require.NoError(t, err)
	token, err := signed.CompactSerialize()
	require.NoError(t, err)
	return metadata.AppendToOutgoingContext(ctx, auth.AccessTokenMetadataKey, token)
}

func widgetV1(t *testing.T, title string, size testappv1.WidgetSpecSize, tags ...string) []byte {
	t.Helper()
	w := testappv1.NewWidget()
	w.APIVersion = testappv1.GroupVersion.String()
	w.Kind = "Widget"
	w.Name = "w1"
	w.Namespace = "default"
	w.Spec = testappv1.WidgetSpec{Title: title, Size: size, Tags: tags}
	raw, err := json.Marshal(w)
	require.NoError(t, err)
	return raw
}

func TestCheckHealth(t *testing.T) {
	c := serve(t)
	ctx := context.Background()

	res, err := c.health.CheckHealth(ctx, pluginproto.CheckHealthRequest_builder{Resource: pluginproto.ResourceObject_builder{Group: new("testapp-app"), Version: new("v1"), Namespace: new("default")}.Build()}.Build())
	require.NoError(t, err)
	require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus(), res.GetMessage())
	require.Contains(t, res.GetMessage(), "nobody")

	res, err = c.health.CheckHealth(c.as(t, ctx, "alice", "default"), pluginproto.CheckHealthRequest_builder{Resource: pluginproto.ResourceObject_builder{Group: new("testapp-app"), Version: new("v1"), Namespace: new("default")}.Build()}.Build())
	require.NoError(t, err)
	require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus(), res.GetMessage())
	require.JSONEq(t, `{"namespace":"default","user":"alice","amplitude":1}`, string(res.GetJsonDetails()))

	t.Run("with a data source", func(t *testing.T) {
		res, err := c.health.CheckHealth(ctx, pluginproto.CheckHealthRequest_builder{
			Resource: dataSourceObject(`{"amplitude": 2.5}`),
		}.Build())
		require.NoError(t, err)
		require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus(), res.GetMessage())
		require.JSONEq(t, `{"application":"testapp","features":{"rulerApiEnabled":false}}`, string(res.GetJsonDetails()))
	})

	t.Run("invalid data source settings fail the check", func(t *testing.T) {
		for _, jsonData := range []string{`{"amplitude": 0}`, `{"amplitude": "loud"}`} {
			res, err := c.health.CheckHealth(ctx, pluginproto.CheckHealthRequest_builder{
				Resource: dataSourceObject(jsonData),
			}.Build())
			require.NoError(t, err)
			require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR, res.GetStatus(), jsonData)
			require.Contains(t, res.GetMessage(), "settings:", jsonData)
		}
	})

	t.Run("app settings with a decrypted API token", func(t *testing.T) {
		obj := appSettingsObject(`{"endpoint": "https://example.com"}`)
		obj.SetDecryptedSecureValues(map[string]string{"apiToken": "dev-key"})
		res, err := c.health.CheckHealth(ctx, pluginproto.CheckHealthRequest_builder{Resource: obj}.Build())
		require.NoError(t, err)
		require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus(), res.GetMessage())
		require.True(t, strings.HasSuffix(res.GetMessage(), ", with an API token"), res.GetMessage())
		require.NotContains(t, res.GetMessage(), "dev-key")
	})

	t.Run("app settings", func(t *testing.T) {
		for spec, message := range map[string]string{
			`{"endpoint": "https://example.com", "retries": 3}`:  "",
			`{"endpoint": "https://example.com"}`:                "",
			`{"endpoint": "https://example.com", "retries": -1}`: "settings: retries must be 0 or more, not -1",
			`{"retries": 1}`:  "settings: endpoint is required",
			`{"endpoint": 1}`: "settings:",
		} {
			res, err := c.health.CheckHealth(ctx, pluginproto.CheckHealthRequest_builder{Resource: appSettingsObject(spec)}.Build())
			require.NoError(t, err)
			if message == "" {
				require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus(), spec+": "+res.GetMessage())
				continue
			}
			require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR, res.GetStatus(), spec)
			require.Contains(t, res.GetMessage(), message, spec)
		}
	})
}

func TestCheckHealthUpstream(t *testing.T) {
	c := serve(t)
	for _, code := range []int{http.StatusOK, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				user, password, ok := r.BasicAuth()
				if !ok || user != "testapp" || password != "upstream-password" || r.Header.Get("X-Api-Key") != "upstream-key" {
					t.Error("upstream did not receive the configured credentials")
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				w.WriteHeader(code)
			}))
			defer upstream.Close()
			data, err := json.Marshal(map[string]any{
				"url": upstream.URL, "basicAuth": true, "basicAuthUser": "testapp", "httpHeaderName1": "X-Api-Key",
			})
			require.NoError(t, err)
			obj := dataSourceObject(string(data))
			obj.SetDecryptedSecureValues(map[string]string{"basicAuthPassword": "upstream-password", "httpHeaderValue1": "upstream-key"})
			res, err := c.health.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: obj}.Build())
			require.NoError(t, err)
			if code == http.StatusOK {
				require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus(), res.GetMessage())
			} else {
				require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR, res.GetStatus())
				require.Contains(t, res.GetMessage(), "HTTP 503")
			}
		})
	}
}

// dataSourceObject is a data source in the default namespace, with jsonData.
func dataSourceObject(jsonData string) *pluginproto.ResourceObject {
	raw := `{"apiVersion": "testapp-app.datasource.grafana.app/v0alpha1", "kind": "DataSource",
		"metadata": {"name": "ds1", "namespace": "default", "resourceVersion": "7"},
		"spec": {"title": "Waves", "jsonData": ` + jsonData + `}}`
	return pluginproto.ResourceObject_builder{
		Group:     new("testapp-app.datasource.grafana.app"),
		Version:   new("v0alpha1"),
		Kind:      new("DataSource"),
		Resource:  new("datasources"),
		Namespace: new("default"),
		Name:      new("ds1"),
		Rv:        new("7"),
		Raw:       []byte(raw),
	}.Build()
}

// appSettingsObject is the app's settings object, instance, in the default namespace: its values
// are directly in spec.
func appSettingsObject(spec string) *pluginproto.ResourceObject {
	raw := `{"apiVersion": "testapp-app/v1", "kind": "Settings",
		"metadata": {"name": "instance", "namespace": "default", "resourceVersion": "7"},
		"spec": ` + spec + `}`
	return pluginproto.ResourceObject_builder{
		Group:     new(testappv1.APIGroup),
		Version:   new(testappv1.APIVersion),
		Kind:      new("Settings"),
		Resource:  new("app"),
		Namespace: new("default"),
		Name:      new("instance"),
		Rv:        new("7"),
		Raw:       []byte(raw),
	}.Build()
}

func TestAdmission(t *testing.T) {
	c := serve(t)
	ctx := context.Background()
	review := func(object []byte) *pluginproto.AdmissionReviewResponse {
		t.Helper()
		res, err := c.admission.AdmissionReview(ctx, pluginproto.AdmissionReviewRequest_builder{
			Operation:   pluginproto.AdmissionReviewRequest_OPERATION_CREATE.Enum(),
			Kind:        pluginproto.GroupVersionKind_builder{Group: new(testappv1.APIGroup), Version: new(testappv1.APIVersion), Kind: new("Widget")}.Build(),
			ObjectBytes: object,
		}.Build())
		require.NoError(t, err)
		return res
	}

	t.Run("mutated, then allowed", func(t *testing.T) {
		res := review(widgetV1(t, "  Gizmo  ", testappv1.WidgetSpecSizeLarge, "b", "a", "b"))
		require.True(t, res.GetAllowed(), res.GetError().GetMessage())
		var mutated testappv1.Widget
		require.NoError(t, json.Unmarshal(res.GetObjectBytes(), &mutated))
		require.Equal(t, "Gizmo", mutated.Spec.Title)
		require.Equal(t, []string{"a", "b"}, mutated.Spec.Tags)
		require.Equal(t, "large", mutated.GetLabels()[sizeLabel])
	})

	t.Run("no title", func(t *testing.T) {
		res := review(widgetV1(t, "   ", testappv1.WidgetSpecSizeSmall))
		require.False(t, res.GetAllowed())
		require.Contains(t, res.GetError().GetMessage(), "spec.title is required")
		require.EqualValues(t, 422, res.GetError().GetCode())
		require.Equal(t, "Invalid", res.GetError().GetReason())
	})

	t.Run("too many tags", func(t *testing.T) {
		res := review(widgetV1(t, "Gizmo", testappv1.WidgetSpecSizeSmall, "a", "b", "c", "d", "e", "f"))
		require.False(t, res.GetAllowed())
		require.Contains(t, res.GetError().GetMessage(), "at most 5 tags")
	})
}

func TestConversion(t *testing.T) {
	c := serve(t)
	convert := func(object []byte, version string) []byte {
		t.Helper()
		res, err := c.conversion.ConvertObjects(context.Background(), pluginproto.ConvertObjectsRequest_builder{
			Target:  pluginproto.GroupVersionKind_builder{Group: new(testappv1.APIGroup), Version: new(version), Kind: new("Widget")}.Build(),
			Objects: [][]byte{object},
		}.Build())
		require.NoError(t, err)
		require.Nil(t, res.GetError(), res.GetError().GetMessage())
		require.Len(t, res.GetConverted(), 1)
		return res.GetConverted()[0].GetRaw()
	}

	old := testappv1alpha1.NewWidget()
	old.APIVersion = testappv1alpha1.GroupVersion.String()
	old.Kind = "Widget"
	old.Name = "w1"
	old.Spec = testappv1alpha1.WidgetSpec{Title: "Gizmo", Size: 42}
	raw, err := json.Marshal(old)
	require.NoError(t, err)

	var v1 testappv1.Widget
	require.NoError(t, json.Unmarshal(convert(raw, "v1"), &v1))
	require.Equal(t, testappv1.GroupVersion.String(), v1.APIVersion)
	require.Equal(t, testappv1.WidgetSpecSizeMedium, v1.Spec.Size)
	require.Equal(t, "Gizmo", v1.Spec.Title)

	var back testappv1alpha1.Widget
	require.NoError(t, json.Unmarshal(convert(widgetV1(t, "Gizmo", testappv1.WidgetSpecSizeSmall), "v1alpha1"), &back))
	require.Equal(t, testappv1alpha1.GroupVersion.String(), back.APIVersion)
	require.Equal(t, int64(smallCentimetres), back.Spec.Size)
}

// callRoute calls a route and returns its status code and body.
func (c clients) callRoute(t *testing.T, ctx context.Context, req *pluginproto.CallRouteRequest) (int32, []byte) {
	t.Helper()
	stream, err := c.route.CallRoute(ctx, req)
	require.NoError(t, err)
	var code int32
	var body []byte
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return code, body
		}
		require.NoError(t, err)
		if msg.GetCode() != 0 {
			code = msg.GetCode()
		}
		body = append(body, msg.GetBody()...)
	}
}

func TestRoutes(t *testing.T) {
	c := serve(t)
	ctx := context.Background()
	group, version := new(testappv1.APIGroup), new(testappv1.APIVersion)

	t.Run("namespaced route on the version", func(t *testing.T) {
		code, body := c.callRoute(t, c.as(t, ctx, "alice", "default"), pluginproto.CallRouteRequest_builder{
			Group: new("testapp.ext.grafana.app"), Version: new("v1alpha1"), Namespace: new("default"),
			Path: new("hello"), Method: new("GET"),
			Url: new("/apis/testapp.ext.grafana.app/v1alpha1/namespaces/default/hello"),
		}.Build())
		require.Equal(t, int32(200), code, string(body))
		require.JSONEq(t, `{"message":"Hello, alice!","namespace":"default","user":"alice"}`, string(body))

		_, body = c.callRoute(t, ctx, pluginproto.CallRouteRequest_builder{
			Group: new("testapp.ext.grafana.app"), Version: new("v1alpha1"), Namespace: new("default"),
			Path: new("hello"), Method: new("GET"),
			Url: new("/apis/testapp.ext.grafana.app/v1alpha1/namespaces/default/hello?name=Bob"),
		}.Build())
		require.Contains(t, string(body), `"Hello, Bob!"`)
	})

	t.Run("cluster-scoped route on the version", func(t *testing.T) {
		code, body := c.callRoute(t, ctx, pluginproto.CallRouteRequest_builder{
			Group: new("testapp.ext.grafana.app"), Version: new("v1alpha1"),
			Path: new("echo"), Method: new("POST"),
			Url:  new("/apis/testapp.ext.grafana.app/v1alpha1/echo"),
			Body: []byte(`{"message":"ping"}`),
		}.Build())
		require.Equal(t, int32(200), code, string(body))
		require.JSONEq(t, `{"message":"ping","length":4}`, string(body))

		code, _ = c.callRoute(t, ctx, pluginproto.CallRouteRequest_builder{
			Group: new("testapp.ext.grafana.app"), Version: new("v1alpha1"),
			Path: new("echo"), Method: new("POST"),
			Url:  new("/apis/testapp.ext.grafana.app/v1alpha1/echo"),
			Body: []byte(`not json`),
		}.Build())
		require.Equal(t, int32(400), code)
	})

	t.Run("route with Go types", func(t *testing.T) {
		code, body := c.callRoute(t, ctx, pluginproto.CallRouteRequest_builder{
			Group: group, Version: new("v1alpha1"), Namespace: new("default"),
			Path: new("summarizenotes"), Method: new("POST"),
			Url:  new("/apis/testapp-app/v1alpha1/namespaces/default/summarizenotes?severity=warning"),
			Body: []byte(`{"notes":[{"widget":"w1","text":"a"},{"widget":"w1","text":"b","severity":"warning"}]}`),
		}.Build())
		require.Equal(t, int32(200), code, string(body))
		require.JSONEq(t, `{"count":2,"notes":[{"widget":"w1","text":"b","severity":"warning"}]}`, string(body))
	})

	t.Run("route on a widget", func(t *testing.T) {
		code, body := c.callRoute(t, ctx, pluginproto.CallRouteRequest_builder{
			Group: group, Version: version, Namespace: new("default"),
			Resource: pluginproto.ResourceObject_builder{
				Group: group, Version: version, Namespace: new("default"),
				Resource: new("widgets"), Name: new("w1"), Rv: new("1"),
				Raw: widgetV1(t, "Gizmo", testappv1.WidgetSpecSizeLarge, "blue", "round"),
			}.Build(),
			Path: new("describe"), Method: new("GET"),
			Url: new("/apis/testapp-app/v1/namespaces/default/widgets/w1/describe"),
		}.Build())
		require.Equal(t, int32(200), code, string(body))
		require.JSONEq(t, `{"description":"w1 is a large widget titled \"Gizmo\", tagged blue, round."}`, string(body))
	})

	t.Run("unknown route", func(t *testing.T) {
		code, _ := c.callRoute(t, ctx, pluginproto.CallRouteRequest_builder{
			Group: group, Version: version, Namespace: new("default"),
			Path: new("nope"), Method: new("GET"),
			Url: new("/apis/testapp-app/v1/namespaces/default/nope"),
		}.Build())
		require.Equal(t, int32(404), code)
	})
}

func TestMetrics(t *testing.T) {
	c := serve(t)
	ctx := context.Background()
	c.callRoute(t, ctx, pluginproto.CallRouteRequest_builder{
		Group: new("testapp.ext.grafana.app"), Version: new("v1alpha1"), Namespace: new("default"),
		Path: new("hello"), Method: new("GET"),
		Url: new("/apis/testapp.ext.grafana.app/v1alpha1/namespaces/default/hello"),
	}.Build())

	c.callRoute(t, ctx, pluginproto.CallRouteRequest_builder{
		Group: new(testappv1.APIGroup), Version: new("v1"), Namespace: new("default"),
		Resource: pluginproto.ResourceObject_builder{
			Group: new(testappv1.APIGroup), Version: new("v1"), Namespace: new("default"),
			Resource: new("widgets"), Name: new("metrics-widget"), Rv: new("1"),
			Raw: widgetV1(t, "Gizmo", testappv1.WidgetSpecSizeLarge),
		}.Build(),
		Path: new("describe"), Method: new("GET"), Url: new("/apis/testapp-app/v1/namespaces/default/widgets/metrics-widget/describe"),
	}.Build())

	res, err := c.metrics.CollectMetrics(ctx, &pluginproto.CollectMetricsRequest{})
	require.NoError(t, err)
	text := string(res.GetMetrics())
	require.Contains(t, text, `testapp_route_calls_total{route="hello"}`)
	require.Contains(t, text, "# TYPE testapp_widget_admissions_total counter")
	require.Contains(t, text, "# TYPE plugins_instance_cached_entries gauge")
	require.Contains(t, text, `plugins_instance_cached_entries{group="testapp-app",resource="widgets"}`)
	require.Contains(t, text, "# TYPE plugins_instance_draining_entries gauge")
	require.Contains(t, text, "# TYPE plugins_instance_construction_failures_total counter")
}

func TestTicker(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	before := counterValue(t, "testapp_ticker_ticks_total")
	runner := newTicker("watcher", time.Millisecond)
	go func() { done <- runner.Run(ctx) }()
	require.Eventually(t, func() bool { return counterValue(t, "testapp_ticker_ticks_total") > before }, 5*time.Second, time.Millisecond)
	cancel()
	require.NoError(t, <-done)
	require.ErrorContains(t, runner.HealthCheck(t.Context()), "not running")
}

func TestTickerHealth(t *testing.T) {
	const interval = time.Minute
	runner := newTicker("watcher", interval)
	require.ErrorContains(t, runner.HealthCheck(t.Context()), "not running")
	runner.lastTick.Store(time.Now().UnixNano())
	require.NoError(t, runner.HealthCheck(t.Context()))
	runner.lastTick.Store(time.Now().Add(-3 * interval).UnixNano())
	require.ErrorContains(t, runner.HealthCheck(t.Context()), "stopped ticking")
}

// counterValue returns the value of the counter name in the default registry, summed over its labels.
func counterValue(t *testing.T, name string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)
	var total float64
	for _, f := range families {
		if f.GetName() != name {
			continue
		}
		for _, m := range f.GetMetric() {
			total += m.GetCounter().GetValue()
		}
	}
	return total
}

func TestManagedWidgetRevisions(t *testing.T) {
	c := serve(t)
	original := widgetV1(t, "Original", testappv1.WidgetSpecSizeSmall)
	updated := widgetV1(t, "Updated", testappv1.WidgetSpecSizeLarge)
	for _, tc := range []struct {
		rv    string
		raw   []byte
		title string
	}{
		{"1", original, "Original"}, {"1", original, "Original"},
		{"2", updated, "Updated"}, {"1", original, "Original"},
	} {
		code, body := c.callRoute(t, t.Context(), pluginproto.CallRouteRequest_builder{
			Group: new("testapp-app"), Version: new("v1"), Namespace: new("default"),
			Resource: pluginproto.ResourceObject_builder{Group: new("testapp-app"), Version: new("v1"), Namespace: new("default"), Resource: new("widgets"), Name: new("w1"), Rv: new(tc.rv), Raw: tc.raw}.Build(),
			Path:     new("describe"), Method: new("GET"), Url: new("/apis/testapp-app/v1/namespaces/default/widgets/w1/describe"),
		}.Build())
		require.Equal(t, int32(200), code, string(body))
		require.Contains(t, string(body), tc.title)
	}
}

func TestSettingsResourceRoute(t *testing.T) {
	c := serve(t)
	code, body := c.callRoute(t, context.Background(), pluginproto.CallRouteRequest_builder{
		Group: new(testappv1.APIGroup), Version: new(testappv1.APIVersion), Namespace: new("default"),
		Path: new("resources/test"), Method: new("GET"),
		Url: new("/apis/testapp-app/v1/namespaces/default/app/instance/resources/test"),
		Resource: pluginproto.ResourceObject_builder{
			Group: new(testappv1.APIGroup), Version: new(testappv1.APIVersion), Namespace: new("default"), Resource: new("app"), Name: new("instance"), Rv: new("1"),
			Raw: []byte(`{"apiVersion":"testapp-app/v1","kind":"Settings","metadata":{"name":"instance","namespace":"default"},"spec":{"endpoint":"https://example.com"}}`),
		}.Build(),
	}.Build())
	require.Equal(t, int32(http.StatusOK), code, string(body))
	require.JSONEq(t, `{"url":"https://example.com"}`, string(body))
}

func TestSettingsResourceCatchAll(t *testing.T) {
	c := serve(t)
	code, body := c.callRoute(t, t.Context(), pluginproto.CallRouteRequest_builder{
		Group: new(testappv1.APIGroup), Version: new(testappv1.APIVersion), Namespace: new("default"),
		Path: new("resources/test/a/b/c"), Method: new("GET"),
		Url: new("/apis/testapp-app/v1/namespaces/default/app/instance/resources/test/a/b/c"),
	}.Build())
	require.Equal(t, int32(http.StatusOK), code)
	require.JSONEq(t, `{"path":"a/b/c","segments":["a","b","c"]}`, string(body))
	var decoded testappv1.GetSettingsResourceTestWithPathResponse
	require.NoError(t, json.Unmarshal(body, &decoded))
	require.Equal(t, "a/b/c", decoded["path"])
	require.Equal(t, []any{"a", "b", "c"}, decoded["segments"])
}

func TestDeclaredHealthDetails(t *testing.T) {
	c := serve(t)
	for _, resource := range []string{"app", "datasources"} {
		t.Run(resource, func(t *testing.T) {
			group, version := testappv1.APIGroup, testappv1.APIVersion
			if resource == "datasources" {
				group, version = "testapp-app.datasource.grafana.app", "v0alpha1"
			}
			response, err := c.health.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: pluginproto.ResourceObject_builder{
				Group: new(group), Version: new(version), Namespace: new("default"), Resource: new(resource), Name: new("instance"),
			}.Build()}.Build())
			require.NoError(t, err)
			require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, response.GetStatus())
			require.JSONEq(t, `{"application":"testapp","features":{"rulerApiEnabled":false}}`, string(response.GetJsonDetails()))
		})
	}
}

func TestSharedConfig(t *testing.T) {
	cfg, err := pluginconfig.Load[manifestdata.Config](pluginconfig.Sources{
		Args: []string{"cfg:plugin.testapp-app.app.watcher.interval=90s"},
	})
	require.NoError(t, err)
	require.Equal(t, 90*time.Second, cfg.Watcher.Interval)
}

func TestRunnerConfig(t *testing.T) {
	defaults, err := pluginconfig.Defaults[manifestdata.Config]()
	require.NoError(t, err)
	require.Equal(t, 50, defaults.PropertyX)
	require.Equal(t, 5*time.Minute, defaults.Watcher.Interval)
	require.Equal(t, 10*time.Minute, defaults.Reconciler.Interval)
	t.Setenv("GF_PLUGIN_APP_WATCHER_INTERVAL", "2m")
	stop := errors.New("stop before serving")
	err = plugin.Run(func(cfg manifestdata.Config) (plugin.RunOpts, error) {
		opts, err := Configure(cfg)
		require.NoError(t, err)
		require.Equal(t, 2*time.Minute, opts.Runnables[0].(*ticker).interval)
		require.Equal(t, 10*time.Minute, opts.Runnables[1].(*ticker).interval)
		return opts, stop
	})
	require.ErrorIs(t, err, stop)
	t.Setenv("GF_PLUGIN_APP_WATCHER_INTERVAL", "5min")
	require.ErrorContains(t, plugin.Run(Configure), "app.watcher.interval")
	for _, value := range []string{"0s", "-1m"} {
		t.Setenv("GF_PLUGIN_APP_WATCHER_INTERVAL", value)
		require.ErrorContains(t, plugin.Run(Configure), "intervals must be positive")
	}
	for _, value := range []int{0, 100} {
		defaults.PropertyX = value
		require.NoError(t, defaults.Validate())
	}
	for _, value := range []int{-1, 101} {
		defaults.PropertyX = value
		require.ErrorContains(t, defaults.Validate(), "propertyX")
	}
}
