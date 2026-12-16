package plugin

import (
	"context"

	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
)

// Handlers groups the services registered by a plugin.
type Handlers struct {
	// RouteHandler serves custom routes.
	RouteHandler pluginv3.RouteServiceServer

	// Admission validates and mutates resources before storage.
	Admission pluginv3.AdmissionServiceServer

	// Conversion converts resources between versions.
	Conversion pluginv3.ConversionServiceServer

	// DataQuery answers data queries.
	DataQuery pluginv3.DataServiceServer

	// Health checks the settings resource supplied on a request.
	Health HealthCheckHandler
}

func (f Handlers) IsZero() bool {
	return f.Admission == nil && f.Conversion == nil && f.RouteHandler == nil && f.DataQuery == nil && f.Health == nil
}

// HealthCheckHandler checks the settings resource supplied on a request.
type HealthCheckHandler interface {
	CheckHealth(context.Context, *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error)
}

// HealthCheckFunc adapts a function to HealthCheckHandler.
type HealthCheckFunc func(context.Context, *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error)

func (f HealthCheckFunc) CheckHealth(ctx context.Context, req *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
	return f(ctx, req)
}
