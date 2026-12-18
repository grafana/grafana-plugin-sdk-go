package plugin

import (
	"context"

	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// Handlers groups the services registered by a plugin.
type Handlers struct {
	// CallRoute serves custom routes, including settings resources paths.
	// Settings routes receive the settings object as their request parent.
	// Proxy paths are handled by Grafana Router and do not reach this handler.
	CallRoute pluginproto.RouteServiceServer

	// Admission validates and mutates resources before storage. Without it,
	// the admission service is not registered, and hosts allow every request.
	Admission pluginproto.AdmissionServiceServer

	// Conversion converts resources between versions.
	Conversion pluginproto.ConversionServiceServer

	// QueryChunkedData answers data queries.
	QueryChunkedData pluginproto.QueryChunkedDataServer

	// CheckHealth checks the settings resource supplied on a request.
	CheckHealth pluginproto.HealthServiceServer
}

// Instance holds handlers and shared cleanup for one parent resource revision.
// InstanceFactoryFunc constructs it; ManageInstances manages its lifetime.
type Instance struct {
	// CallRoute serves custom routes, including settings resources paths.
	// Settings routes receive the settings object as their request parent.
	// Proxy paths are handled by Grafana Router and do not reach this handler.
	CallRoute pluginproto.RouteServiceServer

	// QueryChunkedData answers data queries.
	QueryChunkedData pluginproto.QueryChunkedDataServer

	// CheckHealth checks the settings resource supplied on a request.
	CheckHealth pluginproto.HealthServiceServer

	// Close releases shared dependencies once, after all requests using this
	// entry finish. It is also called when the factory returns handlers with an error.
	Close func() error
}

// CheckHealthHandlerFunc adapts a function to pluginproto.HealthServiceServer.
type CheckHealthHandlerFunc func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error)

func (f CheckHealthHandlerFunc) CheckHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	return f(ctx, req)
}

// CallRouteHandlerFunc adapts a function to pluginproto.RouteServiceServer.
type CallRouteHandlerFunc func(*pluginproto.CallRouteRequest, grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error

func (f CallRouteHandlerFunc) CallRoute(req *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
	return f(req, stream)
}

// QueryChunkedDataHandlerFunc adapts a function to pluginproto.QueryChunkedDataServer.
type QueryChunkedDataHandlerFunc func(*pluginproto.QueryChunkedDataRequest, grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error

func (f QueryChunkedDataHandlerFunc) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	return f(req, stream)
}
