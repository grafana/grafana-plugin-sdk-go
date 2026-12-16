package grpcplugin

import (
	"context"
	"github.com/grafana/authlib/authn"
	"testing"

	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestServicesRequireGroupVersion(t *testing.T) {
	for _, missing := range []string{"group", "version", "both"} {
		t.Run(missing, func(t *testing.T) {
			group, version := "example.app", "v1"
			if missing != "version" {
				group = ""
			}
			if missing != "group" {
				version = ""
			}
			kind := pluginv3.GroupVersionKind_builder{Group: &group, Version: &version}.Build()
			parent := pluginv3.ResourceObject_builder{Group: &group, Version: &version}.Build()
			// These wrappers run even when authentication is disabled for local development.
			a := serverAuth{insecure: true}
			server := &authenticationTestServer{check: func(context.Context) error { t.Fatal("invalid request reached handler"); return nil }}
			admission := authenticatedAdmissionServer{server, a}
			_, err := admission.AdmissionReview(t.Context(), pluginv3.AdmissionReviewRequest_builder{Kind: kind}.Build())
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			conversion := authenticatedConversionServer{server, a}
			_, err = conversion.ConvertObjects(t.Context(), pluginv3.ConvertObjectsRequest_builder{Target: kind}.Build())
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			route := authenticatedRouteServer{server, a}
			err = route.CallRoute(pluginv3.CallRouteRequest_builder{Group: &group, Version: &version}.Build(), &authenticationTestStream{ctx: t.Context()})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			err = route.CallRoute(pluginv3.CallRouteRequest_builder{Group: new("example.app"), Version: new("v1"), Resource: parent}.Build(), &authenticationTestStream{ctx: t.Context()})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			health := authenticatedDiagnosticsServer{server, a}
			_, err = health.CheckHealth(t.Context(), pluginv3.CheckHealthRequest_builder{Resource: parent}.Build())
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			data := authenticatedDataServer{server, a}
			err = data.QueryChunkedData(pluginv3.QueryChunkedDataRequest_builder{Resource: parent}.Build(), validationDataStream{ctx: t.Context()})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			err = data.QueryChunkedData(&pluginv3.QueryChunkedDataRequest{}, validationDataStream{ctx: t.Context()})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}

type validationDataStream struct {
	grpc.ServerStreamingServer[pluginv3.QueryChunkedDataResponse]
	ctx context.Context
}

func (s validationDataStream) Context() context.Context { return s.ctx }

func TestProcessDiagnosticsNeedNoGroupVersion(t *testing.T) {
	calls := 0
	server := &authenticationTestServer{check: func(context.Context) error { calls++; return nil }}
	diagnostics := authenticatedDiagnosticsServer{server, serverAuth{insecure: true}}
	_, err := diagnostics.CheckHealth(t.Context(), &pluginv3.CheckHealthRequest{})
	require.NoError(t, err)
	_, err = diagnostics.CollectMetrics(t.Context(), &pluginv3.CollectMetricsRequest{})
	require.NoError(t, err)
	require.Equal(t, 2, calls)
}

func TestClientRejectsMissingVersionBeforeExchange(t *testing.T) {
	client, err := WithAuthentication(&clientV3{}, ClientV3Options{
		PluginID: "example-plugin", Groups: []string{"example.app"},
		TokenExchanger: tokenExchangerFunc(func(context.Context, authn.TokenExchangeRequest) (*authn.TokenExchangeResponse, error) {
			t.Fatal("invalid request attempted token exchange")
			return nil, nil
		}),
	})
	require.NoError(t, err)
	kind := pluginv3.GroupVersionKind_builder{Group: new("example.app")}.Build()
	parent := pluginv3.ResourceObject_builder{Group: new("example.app")}.Build()
	_, err = client.AdmissionReview(t.Context(), pluginv3.AdmissionReviewRequest_builder{Kind: kind}.Build())
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = client.ConvertObjects(t.Context(), pluginv3.ConvertObjectsRequest_builder{Target: kind}.Build())
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = client.CallRoute(t.Context(), pluginv3.CallRouteRequest_builder{Group: new("example.app")}.Build())
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = client.CheckHealth(t.Context(), pluginv3.CheckHealthRequest_builder{Resource: parent}.Build())
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = client.QueryChunkedData(t.Context(), pluginv3.QueryChunkedDataRequest_builder{Resource: parent}.Build())
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
