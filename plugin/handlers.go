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

	// Admission validates and mutates resources before storage.
	Admission pluginproto.AdmissionServiceServer

	// Conversion converts resources between versions.
	Conversion pluginproto.ConversionServiceServer

	// DataQuery answers data queries.
	DataQuery pluginproto.DataServiceServer

	// Health checks the settings resource supplied on a request.
	Health HealthCheckHandler
}

// ResourceHandlers are used by the instance manager when the request includes a parent resource
type ResourceHandlers struct {
	// RouteHandler serves custom routes, including settings resources paths.
	// Settings routes receive the settings object as their request parent.
	// Proxy paths are handled by Grafana Router and do not reach this handler.
	RouteHandler pluginproto.RouteServiceServer

	// DataQuery answers data queries.
	DataQuery pluginproto.DataServiceServer

	// Health checks the settings resource supplied on a request.
	Health HealthCheckHandler

	// Close releases shared dependencies once, after all requests using this
	// instance finish. It is also called on a partially returned instance on error.
	Close func() error
}

// HealthCheckHandler checks the settings resource supplied on a request.
type HealthCheckHandler interface {
	CheckHealth(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error)
}

// HealthCheckFunc adapts a function to HealthCheckHandler.
type HealthCheckFunc func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error)

func (f HealthCheckFunc) CheckHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	return f(ctx, req)
}
