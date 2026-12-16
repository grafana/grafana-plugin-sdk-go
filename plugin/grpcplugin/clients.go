package grpcplugin

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v4/genproto/v3/plugin"
)

// UnimplementedClient answers every call with codes.Unimplemented. Embed it in
// a Client that serves only some of the services, and implement those.
type UnimplementedClient struct{}

var _ Client = UnimplementedClient{}

// AdmissionReview implements [Client].
func (UnimplementedClient) AdmissionReview(context.Context, *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	return nil, status.Error(codes.Unimplemented, "admission is not served")
}

// ConvertObjects implements [Client].
func (UnimplementedClient) ConvertObjects(context.Context, *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	return nil, status.Error(codes.Unimplemented, "conversion is not served")
}

// CallRoute implements [Client].
func (UnimplementedClient) CallRoute(context.Context, *pluginproto.CallRouteRequest) (grpc.ServerStreamingClient[pluginproto.CallRouteResponse], error) {
	return nil, status.Error(codes.Unimplemented, "routes are not served")
}

// QueryChunkedData implements [Client].
func (UnimplementedClient) QueryChunkedData(context.Context, *pluginproto.QueryChunkedDataRequest) (grpc.ServerStreamingClient[pluginproto.QueryChunkedDataResponse], error) {
	return nil, status.Error(codes.Unimplemented, "data queries are not served")
}

// CheckHealth implements [Client].
func (UnimplementedClient) CheckHealth(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	return nil, status.Error(codes.Unimplemented, "health is not served")
}

// CollectMetrics implements [Client].
func (UnimplementedClient) CollectMetrics(context.Context, *pluginproto.CollectMetricsRequest) (*pluginproto.CollectMetricsResponse, error) {
	return nil, status.Error(codes.Unimplemented, "metrics are not served")
}

// ClientFunc is a Client that finds the client to call for each request, such
// as a plugin's client once the host has started it. An error is returned from
// the call. A func that only returns an error is a client for a plugin that
// can't be reached.
type ClientFunc func(ctx context.Context) (Client, error)

var _ Client = ClientFunc(nil)

// AdmissionReview implements [Client].
func (f ClientFunc) AdmissionReview(ctx context.Context, in *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	c, err := f(ctx)
	if err != nil {
		return nil, err
	}
	return c.AdmissionReview(ctx, in)
}

// ConvertObjects implements [Client].
func (f ClientFunc) ConvertObjects(ctx context.Context, in *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	c, err := f(ctx)
	if err != nil {
		return nil, err
	}
	return c.ConvertObjects(ctx, in)
}

// CallRoute implements [Client].
func (f ClientFunc) CallRoute(ctx context.Context, in *pluginproto.CallRouteRequest) (grpc.ServerStreamingClient[pluginproto.CallRouteResponse], error) {
	c, err := f(ctx)
	if err != nil {
		return nil, err
	}
	return c.CallRoute(ctx, in)
}

// QueryChunkedData implements [Client].
func (f ClientFunc) QueryChunkedData(ctx context.Context, in *pluginproto.QueryChunkedDataRequest) (grpc.ServerStreamingClient[pluginproto.QueryChunkedDataResponse], error) {
	c, err := f(ctx)
	if err != nil {
		return nil, err
	}
	return c.QueryChunkedData(ctx, in)
}

// CheckHealth implements [Client].
func (f ClientFunc) CheckHealth(ctx context.Context, in *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	c, err := f(ctx)
	if err != nil {
		return nil, err
	}
	return c.CheckHealth(ctx, in)
}

// CollectMetrics implements [Client].
func (f ClientFunc) CollectMetrics(ctx context.Context, in *pluginproto.CollectMetricsRequest) (*pluginproto.CollectMetricsResponse, error) {
	c, err := f(ctx)
	if err != nil {
		return nil, err
	}
	return c.CollectMetrics(ctx, in)
}
