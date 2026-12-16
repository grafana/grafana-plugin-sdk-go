// Package service defines plugin protocol v3 handlers and host clients.
// All methods use the generated protobuf messages. Streaming handlers receive a
// server stream; host clients return a client stream.
package service

import (
	"context"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"google.golang.org/grpc"
)

// AdmissionService validates and mutates resources.
type AdmissionService = pluginv3.AdmissionServiceServer

// ConversionService converts resources between versions.
type ConversionService = pluginv3.ConversionServiceServer

// RouteService serves HTTP-style requests over a server stream.
type RouteService = pluginv3.RouteServiceServer

// DataService answers data queries over a server stream.
type DataService = pluginv3.DataServiceServer

// HealthCheckHandler checks the settings resource supplied on a request.
type HealthCheckHandler interface {
	CheckHealth(context.Context, *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error)
}

// HealthCheckFunc adapts a function to HealthCheckHandler.
type HealthCheckFunc func(context.Context, *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error)

func (f HealthCheckFunc) CheckHealth(ctx context.Context, req *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
	return f(ctx, req)
}

// DiagnosticsService serves health checks and process metrics.
// Plugins register only HealthCheckHandler; the SDK supplies metrics collection.
type DiagnosticsService = pluginv3.DiagnosticsServiceServer

// RouteClient calls a plugin's routes and receives its response stream.
type RouteClient interface {
	CallRoute(context.Context, *pluginv3.CallRouteRequest) (grpc.ServerStreamingClient[pluginv3.CallRouteResponse], error)
}

// Client calls admission, conversion, routes and diagnostics without gRPC call options.
// grpcplugin.NewClientV3 and grpcplugin.WithAuthentication provide implementations.
type Client interface {
	AdmissionService
	ConversionService
	RouteClient
	DiagnosticsService
}

// Handlers groups the services registered by a plugin.
type Handlers struct {
	// RouteHandler serves custom routes.
	RouteHandler RouteService

	// Admission validates and mutates resources before storage.
	Admission AdmissionService

	// Conversion converts resources between versions.
	Conversion ConversionService

	// DataQuery answers data queries.
	DataQuery DataService

	// Health checks the settings resource supplied on a request.
	Health HealthCheckHandler
}
