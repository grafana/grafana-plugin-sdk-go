package grpcplugin

import (
	"context"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"google.golang.org/grpc"
)

// RouteClient calls a plugin's routes and receives its response stream.
type RouteClient interface {
	CallRoute(context.Context, *pluginv3.CallRouteRequest) (grpc.ServerStreamingClient[pluginv3.CallRouteResponse], error)
}

// DataClient calls a plugin's data queries and receives their response stream.
type DataClient interface {
	QueryChunkedData(context.Context, *pluginv3.QueryChunkedDataRequest) (grpc.ServerStreamingClient[pluginv3.QueryChunkedDataResponse], error)
}

// Client calls admission, conversion, routes, diagnostics and data queries without gRPC call options.
// grpcplugin.NewClientV3 and grpcplugin.WithAuthentication provide implementations.
type Client interface {
	pluginv3.AdmissionServiceServer
	pluginv3.ConversionServiceServer
	RouteClient
	DataClient
	pluginv3.DiagnosticsServiceServer
}
