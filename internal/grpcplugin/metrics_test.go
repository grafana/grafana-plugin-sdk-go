package grpcplugin

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestMetrics(t *testing.T) {
	registry := prometheus.NewRegistry()
	counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "serve_test_total", Help: "test"})
	registry.MustRegister(counter)
	counter.Inc()
	previous := prometheus.DefaultGatherer
	prometheus.DefaultGatherer = registry
	t.Cleanup(func() { prometheus.DefaultGatherer = previous })
	res, err := NewMetricsHandler().CollectMetrics(t.Context(), &pluginproto.CollectMetricsRequest{})
	require.NoError(t, err)
	require.Contains(t, string(res.GetMetrics()), "serve_test_total 1")
}
