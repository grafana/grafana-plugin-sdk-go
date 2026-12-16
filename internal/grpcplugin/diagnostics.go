package grpcplugin

import (
	"bytes"
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

// NewDiagnosticsHandler serves the supplied health check and the process's default metrics registry.
// Requests without a resource use healthy, the same check as /healthz.
// A nil resource handler returns Unimplemented for requests with a resource.
func NewDiagnosticsHandler(check func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error), healthy func(context.Context) error) pluginproto.DiagnosticsServiceServer {
	return &diagnosticsServer{check: check, healthy: healthy}
}

type diagnosticsServer struct {
	pluginproto.UnimplementedDiagnosticsServiceServer
	check   func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error)
	healthy func(context.Context) error
}

func (d *diagnosticsServer) CheckHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	if req.GetResource() == nil {
		result := pluginproto.CheckHealthResponse_builder{Status: pluginproto.CheckHealthResponse_HEALTH_STATUS_OK.Enum()}.Build()
		if d.healthy != nil {
			if err := d.healthy(ctx); err != nil {
				result.SetStatus(pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR)
				result.SetMessage(err.Error())
			}
		}
		return result, nil
	}
	if d.check == nil {
		return nil, status.Error(codes.Unimplemented, "CheckHealth is not configured")
	}
	return d.check(ctx, req)
}

func (*diagnosticsServer) CollectMetrics(context.Context, *pluginproto.CollectMetricsRequest) (*pluginproto.CollectMetricsResponse, error) {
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
