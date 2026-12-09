package appadapter

import (
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/health"
)

type testCheck struct {
	name string
	err  error
}

func (c testCheck) HealthCheck(context.Context) error { return c.err }
func (c testCheck) HealthCheckName() string           { return c.name }

type diagnosticsFakeApp struct {
	fakeApp
	checks     []health.Check
	collectors []prometheus.Collector
}

func (a *diagnosticsFakeApp) HealthChecks() []health.Check                 { return a.checks }
func (a *diagnosticsFakeApp) PrometheusCollectors() []prometheus.Collector { return a.collectors }

type healthHandlerApp struct {
	diagnosticsFakeApp
	got *app.HealthCheckRequest
	res *app.HealthCheckResult
	err error
}

func (a *healthHandlerApp) CheckHealth(_ context.Context, req *app.HealthCheckRequest) (*app.HealthCheckResult, error) {
	a.got = req
	return a.res, a.err
}

func TestDiagnosticsCheckHealth(t *testing.T) {
	t.Run("no checks and no handler is OK", func(t *testing.T) {
		res, err := NewDiagnosticsAdapter(&diagnosticsFakeApp{}).CheckHealth(context.Background(), &pluginv3.CheckHealthRequest{})
		require.NoError(t, err)
		require.Equal(t, pluginv3.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus())
		require.Equal(t, "OK", res.GetMessage())
	})

	t.Run("passing checks are counted", func(t *testing.T) {
		a := &diagnosticsFakeApp{checks: []health.Check{testCheck{name: "a"}, testCheck{name: "b"}}}
		res, err := NewDiagnosticsAdapter(a).CheckHealth(context.Background(), &pluginv3.CheckHealthRequest{})
		require.NoError(t, err)
		require.Equal(t, pluginv3.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus())
		require.Equal(t, "2 health checks passed", res.GetMessage())
	})

	t.Run("failed checks report an error without calling the handler", func(t *testing.T) {
		a := &healthHandlerApp{diagnosticsFakeApp: diagnosticsFakeApp{checks: []health.Check{
			testCheck{name: "informer"}, testCheck{name: "watcher", err: errors.New("not synced")},
		}}}
		res, err := NewDiagnosticsAdapter(a).CheckHealth(context.Background(), &pluginv3.CheckHealthRequest{})
		require.NoError(t, err)
		require.Equal(t, pluginv3.CheckHealthResponse_HEALTH_STATUS_ERROR, res.GetStatus())
		require.Equal(t, "1 of 2 health checks failed: watcher", res.GetMessage())
		require.JSONEq(t, `{"failedChecks":[{"name":"watcher","error":"not synced"}]}`, string(res.GetJsonDetails()))
		require.Nil(t, a.got)
	})

	t.Run("handler gets the parent and decides the result", func(t *testing.T) {
		a := &healthHandlerApp{res: &app.HealthCheckResult{Status: app.HealthStatusError, Message: "bad key", JSONDetails: []byte(`{"x":1}`)}}
		req := pluginv3.CheckHealthRequest_builder{
			Namespace: new("stacks-1"),
			Headers:   map[string]string{"X-Test": "yes"},
			Parent: pluginv3.RouteResource_builder{
				Resource:              new("settings"),
				Name:                  new("default"),
				Rv:                    new("7"),
				Raw:                   []byte(`{"spec":{}}`),
				DecryptedSecureValues: map[string]string{"apiKey": "test-value"},
			}.Build(),
		}.Build()
		res, err := NewDiagnosticsAdapter(a).CheckHealth(context.Background(), req)
		require.NoError(t, err)
		require.Equal(t, pluginv3.CheckHealthResponse_HEALTH_STATUS_ERROR, res.GetStatus())
		require.Equal(t, "bad key", res.GetMessage())
		require.JSONEq(t, `{"x":1}`, string(res.GetJsonDetails()))

		require.Equal(t, "stacks-1", a.got.Namespace)
		require.Equal(t, "yes", a.got.Headers.Get("X-Test"))
		require.NotNil(t, a.got.Parent)
		require.Equal(t, "settings", a.got.Parent.Resource)
		require.Equal(t, "default", a.got.Parent.Name)
		require.Equal(t, "7", a.got.Parent.ResourceVersion)
		require.JSONEq(t, `{"spec":{}}`, string(a.got.Parent.Raw))
		require.Equal(t, "test-value", string(a.got.Parent.DecryptedSecureValues["apiKey"]))
	})

	t.Run("handler errors fail the request", func(t *testing.T) {
		a := &healthHandlerApp{err: errors.New("boom")}
		_, err := NewDiagnosticsAdapter(a).CheckHealth(context.Background(), &pluginv3.CheckHealthRequest{})
		require.EqualError(t, err, "boom")
	})
}

func TestDiagnosticsCollectMetrics(t *testing.T) {
	counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "diagnostics_test_app_total", Help: "test"})
	counter.Add(3)
	res, err := NewDiagnosticsAdapter(&diagnosticsFakeApp{collectors: []prometheus.Collector{counter}}).
		CollectMetrics(context.Background(), &pluginv3.CollectMetricsRequest{})
	require.NoError(t, err)
	text := string(res.GetMetrics().GetPrometheus())
	require.Contains(t, text, "diagnostics_test_app_total 3")
	// The default registry's Go runtime metrics are included, as on a /metrics endpoint.
	require.Contains(t, text, "go_goroutines")
}
