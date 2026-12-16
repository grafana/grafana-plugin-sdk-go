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

// AdmissionClient reviews resource admission requests.
type AdmissionClient interface {
	AdmissionReview(context.Context, *pluginv3.AdmissionReviewRequest) (*pluginv3.AdmissionReviewResponse, error)
}

// ConversionClient converts resources between API versions.
type ConversionClient interface {
	ConvertObjects(context.Context, *pluginv3.ConvertObjectsRequest) (*pluginv3.ConvertObjectsResponse, error)
}

// DiagnosticsClient checks health and collects process metrics.
type DiagnosticsClient interface {
	CheckHealth(context.Context, *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error)
	CollectMetrics(context.Context, *pluginv3.CollectMetricsRequest) (*pluginv3.CollectMetricsResponse, error)
}

// Client calls admission, conversion, routes, diagnostics and data queries without gRPC call options.
// grpcplugin.NewClientV3 and grpcplugin.WithAuthentication provide implementations.
type Client interface {
	AdmissionClient
	ConversionClient
	RouteClient
	DataClient
	DiagnosticsClient
}
