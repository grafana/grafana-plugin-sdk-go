package grpcplugin

import (
	"context"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"google.golang.org/grpc"
)

// RouteClient calls a plugin's routes and receives its response stream.
type RouteClient interface {
	CallRoute(context.Context, *pluginproto.CallRouteRequest) (grpc.ServerStreamingClient[pluginproto.CallRouteResponse], error)
}

// DataClient calls a plugin's data queries and receives their response stream.
type DataClient interface {
	QueryChunkedData(context.Context, *pluginproto.QueryChunkedDataRequest) (grpc.ServerStreamingClient[pluginproto.QueryChunkedDataResponse], error)
}

// AdmissionClient reviews resource admission requests.
type AdmissionClient interface {
	AdmissionReview(context.Context, *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error)
}

// ConversionClient converts resources between API versions.
type ConversionClient interface {
	ConvertObjects(context.Context, *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error)
}

// HealthClient checks resource and process health.
type HealthClient interface {
	CheckHealth(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error)
}

// MetricsClient collects process metrics for the host.
type MetricsClient interface {
	CollectMetrics(context.Context, *pluginproto.CollectMetricsRequest) (*pluginproto.CollectMetricsResponse, error)
}

// Client calls admission, conversion, routes, health, metrics and data queries without gRPC call options.
// grpcplugin.NewClientV3 and grpcplugin.WithAuthentication provide implementations.
type Client interface {
	AdmissionClient
	ConversionClient
	RouteClient
	DataClient
	HealthClient
	MetricsClient
}
