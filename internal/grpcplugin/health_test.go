package grpcplugin

import (
	"context"
	"errors"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"testing"
)

func TestHealth(t *testing.T) {
	handler := NewHealthHandler(nil, nil)
	_, err := handler.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: &pluginproto.ResourceObject{}}.Build())
	require.Equal(t, codes.Unimplemented, status.Code(err))
	request := pluginproto.CheckHealthRequest_builder{Resource: pluginproto.ResourceObject_builder{Name: new("settings")}.Build()}.Build()
	expected := pluginproto.CheckHealthResponse_builder{Message: new("checked")}.Build()
	handler = NewHealthHandler((func(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
		require.Same(t, request, req)
		require.Same(t, t.Context(), ctx)
		return expected, nil
	}), func(context.Context) error {
		t.Fatal("resource checks must not invoke process health")
		return nil
	})
	got, err := handler.CheckHealth(t.Context(), request)
	require.NoError(t, err)
	require.Same(t, expected, got)
}

func TestHealthProcessHealth(t *testing.T) {
	for _, healthy := range []bool{true, false} {
		t.Run(map[bool]string{true: "healthy", false: "unhealthy"}[healthy], func(t *testing.T) {
			calls := 0
			handler := NewHealthHandler((func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
				t.Fatal("process health must not invoke the resource handler")
				return nil, nil
			}), func(ctx context.Context) error {
				require.Same(t, t.Context(), ctx)
				calls++
				if !healthy {
					return errors.New("runner stuck")
				}
				return nil
			})
			res, err := handler.CheckHealth(t.Context(), &pluginproto.CheckHealthRequest{})
			require.NoError(t, err)
			require.Equal(t, 1, calls)
			if healthy {
				require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus())
			} else {
				require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR, res.GetStatus())
				require.Equal(t, "runner stuck", res.GetMessage())
			}
		})
	}
	res, err := NewHealthHandler(nil, nil).CheckHealth(t.Context(), &pluginproto.CheckHealthRequest{})
	require.NoError(t, err)
	require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus())
}
