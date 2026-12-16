package grpcplugin

import (
	"context"
	"errors"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"testing"
)

func TestDiagnostics(t *testing.T) {
	handler := NewDiagnosticsHandler(nil, nil)
	_, err := handler.CheckHealth(t.Context(), pluginv3.CheckHealthRequest_builder{Resource: &pluginv3.ResourceObject{}}.Build())
	require.Equal(t, codes.Unimplemented, status.Code(err))
	registry := prometheus.NewRegistry()
	counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "serve_test_total", Help: "test"})
	registry.MustRegister(counter)
	counter.Inc()
	previous := prometheus.DefaultGatherer
	prometheus.DefaultGatherer = registry
	t.Cleanup(func() { prometheus.DefaultGatherer = previous })
	res, err := handler.CollectMetrics(t.Context(), &pluginv3.CollectMetricsRequest{})
	require.NoError(t, err)
	require.Contains(t, string(res.GetMetrics()), "serve_test_total 1")
	request := pluginv3.CheckHealthRequest_builder{Resource: pluginv3.ResourceObject_builder{Name: new("settings")}.Build()}.Build()
	expected := pluginv3.CheckHealthResponse_builder{Message: new("checked")}.Build()
	handler = NewDiagnosticsHandler((func(ctx context.Context, req *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
		require.Same(t, request, req)
		require.Same(t, t.Context(), ctx)
		return expected, nil
	}), func(context.Context) error {
		t.Fatal("resource checks must not invoke process health")
		return nil
	})
	got, err := handler.CheckHealth(t.Context(), request)
	require.NoError(t, err)
	require.Same(t, expected, got)
}

func TestDiagnosticsProcessHealth(t *testing.T) {
	for _, healthy := range []bool{true, false} {
		t.Run(map[bool]string{true: "healthy", false: "unhealthy"}[healthy], func(t *testing.T) {
			calls := 0
			handler := NewDiagnosticsHandler((func(context.Context, *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
				t.Fatal("process health must not invoke the resource handler")
				return nil, nil
			}), func(ctx context.Context) error {
				require.Same(t, t.Context(), ctx)
				calls++
				if !healthy {
					return errors.New("runner stuck")
				}
				return nil
			})
			res, err := handler.CheckHealth(t.Context(), &pluginv3.CheckHealthRequest{})
			require.NoError(t, err)
			require.Equal(t, 1, calls)
			if healthy {
				require.Equal(t, pluginv3.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus())
			} else {
				require.Equal(t, pluginv3.CheckHealthResponse_HEALTH_STATUS_ERROR, res.GetStatus())
				require.Equal(t, "runner stuck", res.GetMessage())
			}
		})
	}
	res, err := NewDiagnosticsHandler(nil, nil).CheckHealth(t.Context(), &pluginv3.CheckHealthRequest{})
	require.NoError(t, err)
	require.Equal(t, pluginv3.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus())
}
