package plugin

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// Handlers groups the services registered by a plugin.
type Handlers struct {
	// RouteHandler serves custom routes, including settings resources paths.
	// Settings routes receive the settings object as their request parent.
	// Proxy paths are handled by Grafana Router and do not reach this handler.
	RouteHandler pluginproto.RouteServiceServer

	// Admission validates and mutates resources before storage. Without it,
	// the admission service is not registered, and hosts allow every request.
	Admission pluginproto.AdmissionServiceServer

	// Conversion converts resources between versions.
	Conversion pluginproto.ConversionServiceServer

	// DataQuery answers data queries.
	DataQuery pluginproto.DataServiceServer

	// Health checks the settings resource supplied on a request.
	Health pluginproto.HealthServiceServer
}

// ResourceRuntime holds handlers and shared cleanup for one parent resource revision.
// ResourceRuntimeFactory constructs it; WithResourceRuntime manages its lifetime.
type ResourceRuntime struct {
	// RouteHandler serves custom routes, including settings resources paths.
	// Settings routes receive the settings object as their request parent.
	// Proxy paths are handled by Grafana Router and do not reach this handler.
	RouteHandler pluginproto.RouteServiceServer

	// DataQuery answers data queries.
	DataQuery pluginproto.DataServiceServer

	// Health checks the settings resource supplied on a request.
	Health pluginproto.HealthServiceServer

	// Close releases shared dependencies once, after all requests using this
	// entry finish. It is also called when the factory returns handlers with an error.
	Close func() error
}

// HealthCheckFunc adapts a function to pluginproto.HealthServiceServer.
type HealthCheckFunc func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error)

func (f HealthCheckFunc) CheckHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	return f(ctx, req)
}
