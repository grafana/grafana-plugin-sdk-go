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

// Client calls admission, conversion, routes and diagnostics without gRPC call options.
// grpcplugin.NewClientV3 and grpcplugin.WithAuthentication provide implementations.
type Client interface {
	pluginv3.AdmissionServiceServer
	pluginv3.ConversionServiceServer
	RouteClient
	pluginv3.DiagnosticsServiceServer
}
