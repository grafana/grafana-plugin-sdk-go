package grpcplugin

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v4/genproto/v3/plugin"
)

// NewHealthHandler serves resource and process health checks.
// Requests without a resource use healthy, the same check as /healthz.
// A nil resource handler returns Unimplemented for requests with a resource.
func NewHealthHandler(check func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error), healthy func(context.Context) error) pluginproto.HealthServiceServer {
	return &healthServer{check: check, healthy: healthy}
}

type healthServer struct {
	pluginproto.UnimplementedHealthServiceServer
	check   func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error)
	healthy func(context.Context) error
}

func (d *healthServer) CheckHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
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
