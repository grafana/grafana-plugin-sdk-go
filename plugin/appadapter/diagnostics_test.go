package appadapter

import (
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"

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
	checks []health.Check
}

func (a *diagnosticsFakeApp) HealthChecks() []health.Check { return a.checks }

type healthHandlerApp struct {
	diagnosticsFakeApp
	got *pluginv3.CheckHealthRequest
	res *pluginv3.CheckHealthResponse
	err error
}

func (a *healthHandlerApp) CheckHealth(_ context.Context, req *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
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

	t.Run("handler gets the request and decides the result", func(t *testing.T) {
		want := healthResponse(pluginv3.CheckHealthResponse_HEALTH_STATUS_ERROR, "bad key", []byte(`{"x":1}`))
		a := &healthHandlerApp{res: want}
		req := pluginv3.CheckHealthRequest_builder{
			Resource: pluginv3.ResourceObject_builder{
				Group:     new("my-app"),
				Version:   new("v0alpha1"),
				Kind:      new("Settings"),
				Namespace: new("stacks-1"),
				Name:      new("instance"),
			}.Build(),
		}.Build()
		res, err := NewDiagnosticsAdapter(a).CheckHealth(context.Background(), req)
		require.NoError(t, err)
		require.Same(t, want, res, "the handler's response is returned as is")
		require.Same(t, req, a.got, "the handler gets the request as is")
	})

	t.Run("handler errors fail the request", func(t *testing.T) {
		a := &healthHandlerApp{err: errors.New("boom")}
		_, err := NewDiagnosticsAdapter(a).CheckHealth(context.Background(), &pluginv3.CheckHealthRequest{})
		require.EqualError(t, err, "boom")
	})
}

func TestDiagnosticsCollectMetrics(t *testing.T) {
	// The app registers its metrics with the default registry.
	counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "diagnostics_test_app_total", Help: "test"})
	prometheus.MustRegister(counter)
	t.Cleanup(func() { prometheus.Unregister(counter) })
	counter.Add(3)
	res, err := NewDiagnosticsAdapter(&diagnosticsFakeApp{}).
		CollectMetrics(context.Background(), &pluginv3.CollectMetricsRequest{})
	require.NoError(t, err)
	text := string(res.GetMetrics().GetPrometheus())
	require.Contains(t, text, "diagnostics_test_app_total 3")
	// The default registry's Go runtime metrics are included, as on a /metrics endpoint.
	require.Contains(t, text, "go_goroutines")
}
