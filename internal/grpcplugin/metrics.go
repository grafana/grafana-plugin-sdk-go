package grpcplugin

import (
	"bytes"
	"context"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
)

// NewMetricsHandler serves the process's default metrics registry.
func NewMetricsHandler() pluginproto.MetricsServiceServer { return &metricsServer{} }

type metricsServer struct{}

func (*metricsServer) CollectMetrics(context.Context, *pluginproto.CollectMetricsRequest) (*pluginproto.CollectMetricsResponse, error) {
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil && len(families) == 0 {
		return nil, err
	}
	if err != nil {
		logging.DefaultLogger.Warn("Some metrics could not be gathered", "error", err)
	}
	var buf bytes.Buffer
	for _, family := range families {
		if _, err := expfmt.MetricFamilyToText(&buf, family); err != nil {
			return nil, err
		}
	}
	return pluginproto.CollectMetricsResponse_builder{Metrics: buf.Bytes()}.Build(), nil
}
