package grpcplugin

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// admissionOnly serves admission and nothing else.
type admissionOnly struct {
	UnimplementedClient
	calls int
}

func (c *admissionOnly) AdmissionReview(context.Context, *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	c.calls++
	return pluginproto.AdmissionReviewResponse_builder{Allowed: new(true)}.Build(), nil
}

// everyCall calls each method of c and returns their errors.
func everyCall(ctx context.Context, c Client) map[string]error {
	errs := map[string]error{}
	_, errs["AdmissionReview"] = c.AdmissionReview(ctx, &pluginproto.AdmissionReviewRequest{})
	_, errs["ConvertObjects"] = c.ConvertObjects(ctx, &pluginproto.ConvertObjectsRequest{})
	_, errs["CallRoute"] = c.CallRoute(ctx, &pluginproto.CallRouteRequest{})
	_, errs["QueryChunkedData"] = c.QueryChunkedData(ctx, &pluginproto.QueryChunkedDataRequest{})
	_, errs["CheckHealth"] = c.CheckHealth(ctx, &pluginproto.CheckHealthRequest{})
	_, errs["CollectMetrics"] = c.CollectMetrics(ctx, &pluginproto.CollectMetricsRequest{})
	return errs
}

func TestUnimplementedClient(t *testing.T) {
	for method, err := range everyCall(t.Context(), UnimplementedClient{}) {
		require.Equal(t, codes.Unimplemented, status.Code(err), method)
	}

	c := &admissionOnly{}
	rsp, err := c.AdmissionReview(t.Context(), &pluginproto.AdmissionReviewRequest{})
	require.NoError(t, err)
	require.True(t, rsp.GetAllowed())
	_, err = c.ConvertObjects(t.Context(), &pluginproto.ConvertObjectsRequest{})
	require.Equal(t, codes.Unimplemented, status.Code(err))
}

func TestClientFunc(t *testing.T) {
	t.Run("resolves the client on each call", func(t *testing.T) {
		target := &admissionOnly{}
		resolved := 0
		var c Client = ClientFunc(func(context.Context) (Client, error) {
			resolved++
			return target, nil
		})
		for range 2 {
			rsp, err := c.AdmissionReview(t.Context(), &pluginproto.AdmissionReviewRequest{})
			require.NoError(t, err)
			require.True(t, rsp.GetAllowed())
		}
		require.Equal(t, 2, resolved)
		require.Equal(t, 2, target.calls)

		for method, err := range everyCall(t.Context(), c) {
			if method != "AdmissionReview" {
				require.Equal(t, codes.Unimplemented, status.Code(err), method)
			}
		}
	})

	t.Run("returns the resolver's error", func(t *testing.T) {
		unreachable := errors.New("the plugin is not running")
		c := ClientFunc(func(context.Context) (Client, error) { return nil, unreachable })
		for method, err := range everyCall(t.Context(), c) {
			require.ErrorIs(t, err, unreachable, method)
		}
	})
}
