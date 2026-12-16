package plugin

import (
	"bytes"
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/service"
)

// NewDiagnosticsHandler serves the supplied health check and the process's default metrics registry.
// A nil check returns Unimplemented for CheckHealth.
func NewDiagnosticsHandler(check service.HealthCheckHandler) pluginv3.DiagnosticsServiceServer {
	return &diagnosticsServer{check: check}
}

type diagnosticsServer struct {
	pluginv3.UnimplementedDiagnosticsServiceServer
	check service.HealthCheckHandler
}

func (d *diagnosticsServer) CheckHealth(ctx context.Context, req *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
	if d.check == nil {
		return nil, status.Error(codes.Unimplemented, "CheckHealth is not configured")
	}
	return d.check.CheckHealth(ctx, req)
}

func (*diagnosticsServer) CollectMetrics(context.Context, *pluginv3.CollectMetricsRequest) (*pluginv3.CollectMetricsResponse, error) {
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
	return pluginv3.CollectMetricsResponse_builder{Metrics: buf.Bytes()}.Build(), nil
}
