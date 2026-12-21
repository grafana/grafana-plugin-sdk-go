package grpcplugin

import (
	"context"
	"github.com/grafana/authlib/authn"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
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
			kind := pluginproto.GroupVersionKind_builder{Group: &group, Version: &version}.Build()
			parent := pluginproto.ResourceObject_builder{Group: &group, Version: &version}.Build()
			// These wrappers run even when authentication is disabled for local development.
			a := serverAuth{insecure: true}
			server := &authenticationTestServer{check: func(context.Context) error { t.Fatal("invalid request reached handler"); return nil }}
			admission := authenticatedAdmissionServer{server, a}
			_, err := admission.AdmissionReview(t.Context(), pluginproto.AdmissionReviewRequest_builder{Kind: kind}.Build())
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			conversion := authenticatedConversionServer{server, a}
			_, err = conversion.ConvertObjects(t.Context(), pluginproto.ConvertObjectsRequest_builder{Target: kind}.Build())
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			route := authenticatedRouteServer{server, a}
			err = route.CallRoute(pluginproto.CallRouteRequest_builder{Group: &group, Version: &version}.Build(), &authenticationTestStream{ctx: t.Context()})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			err = route.CallRoute(pluginproto.CallRouteRequest_builder{Group: new("example.app"), Version: new("v1"), Resource: parent}.Build(), &authenticationTestStream{ctx: t.Context()})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			health := authenticatedHealthServer{server, a}
			_, err = health.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			data := authenticatedDataServer{server, a}
			err = data.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build(), validationDataStream{ctx: t.Context()})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			err = data.QueryChunkedData(&pluginproto.QueryChunkedDataRequest{}, validationDataStream{ctx: t.Context()})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}

type validationDataStream struct {
	grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]
	ctx context.Context
}

func (s validationDataStream) Context() context.Context { return s.ctx }

func TestProcessDiagnosticsNeedNoGroupVersion(t *testing.T) {
	calls := 0
	server := &authenticationTestServer{check: func(context.Context) error { calls++; return nil }}
	diagnostics := authenticatedHealthServer{server, serverAuth{insecure: true}}
	_, err := diagnostics.CheckHealth(t.Context(), &pluginproto.CheckHealthRequest{})
	require.NoError(t, err)
	metrics := authenticatedMetricsServer{server, serverAuth{insecure: true}}
	_, err = metrics.CollectMetrics(t.Context(), &pluginproto.CollectMetricsRequest{})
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
	kind := pluginproto.GroupVersionKind_builder{Group: new("example.app")}.Build()
	parent := pluginproto.ResourceObject_builder{Group: new("example.app")}.Build()
	_, err = client.AdmissionReview(t.Context(), pluginproto.AdmissionReviewRequest_builder{Kind: kind}.Build())
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = client.ConvertObjects(t.Context(), pluginproto.ConvertObjectsRequest_builder{Target: kind}.Build())
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = client.CallRoute(t.Context(), pluginproto.CallRouteRequest_builder{Group: new("example.app")}.Build())
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = client.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = client.QueryChunkedData(t.Context(), pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build())
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestRouteParentMatchesRequestScope(t *testing.T) {
	for _, tc := range []struct {
		name, group string
		namespace   *string
		want        codes.Code
	}{
		{"same scope", "example.app", new("tenant-a"), codes.OK},
		{"namespace omitted", "example.app", nil, codes.OK},
		{"explicit cluster scope", "example.app", new(""), codes.InvalidArgument},
		{"other tenant", "example.app", new("tenant-b"), codes.InvalidArgument},
		{"other group", "other.app", new("tenant-a"), codes.InvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			handler := &authenticationTestServer{
				check: func(context.Context) error { calls++; return nil },
				checkRoute: func(req *pluginproto.CallRouteRequest) {
					require.Equal(t, "tenant-a", req.GetResource().GetNamespace())
				},
			}
			server := authenticatedRouteServer{handler, serverAuth{insecure: true}}
			req := pluginproto.CallRouteRequest_builder{Group: new("example.app"), Version: new("v1"), Namespace: new("tenant-a"), Resource: pluginproto.ResourceObject_builder{Group: new(tc.group), Version: new("v1"), Namespace: tc.namespace}.Build()}.Build()
			err := server.CallRoute(req, &authenticationTestStream{ctx: t.Context()})
			require.Equal(t, tc.want, status.Code(err))
			if tc.want == codes.OK {
				require.Equal(t, 1, calls)
				require.Equal(t, tc.namespace != nil, req.GetResource().HasNamespace())
			} else {
				require.Zero(t, calls)
			}
		})
	}
}
