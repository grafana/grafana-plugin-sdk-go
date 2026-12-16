package grpcplugin

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/grafana/authlib/authn"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v4/genproto/v3/plugin"
)

func TestNewClientV3(t *testing.T) {
	protocol := &testClientProtocol{plugins: map[string]any{
		pluginKeyAdmission:  pluginproto.NewAdmissionServiceClient(nil),
		pluginKeyConversion: pluginproto.NewConversionServiceClient(nil),
		pluginKeyRouter:     pluginproto.NewRouteServiceClient(nil),
	}}

	client, err := NewClientV3(protocol, ClientV3Options{})

	require.NoError(t, err)
	impl, ok := client.(*clientV3)
	require.True(t, ok)
	require.NotNil(t, impl.admission)
	require.NotNil(t, impl.conversion)
	require.NotNil(t, impl.route)
}

func TestNewClientV3ReturnsDispenseError(t *testing.T) {
	dispenseErr := errors.New("not available")
	protocol := &testClientProtocol{dispenseErr: dispenseErr}

	client, err := NewClientV3(protocol, ClientV3Options{})

	require.Nil(t, client)
	require.ErrorIs(t, err, dispenseErr)
	require.ErrorContains(t, err, pluginKeyAdmission)
}

func TestNewClientV3RejectsUnexpectedClientType(t *testing.T) {
	protocol := &testClientProtocol{plugins: map[string]any{
		pluginKeyAdmission: "not an admission client",
	}}

	client, err := NewClientV3(protocol, ClientV3Options{})

	require.Nil(t, client)
	require.ErrorContains(t, err, pluginKeyAdmission)
	require.ErrorContains(t, err, "unexpected client type string")
}

type testClientProtocol struct {
	plugins     map[string]any
	dispenseErr error
}

func (*testClientProtocol) Close() error { return nil }

func (c *testClientProtocol) Dispense(key string) (any, error) {
	if c.dispenseErr != nil {
		return nil, c.dispenseErr
	}
	value, ok := c.plugins[key]
	if !ok {
		return nil, fmt.Errorf("unknown plugin type: %s", key)
	}
	if err, ok := value.(error); ok {
		return nil, err
	}
	return value, nil
}

func (*testClientProtocol) Ping() error { return nil }

func TestNewClientV3FromConn(t *testing.T) {
	_, err := NewClientV3FromConn(nil, ClientV3Options{})
	require.ErrorContains(t, err, "a gRPC connection is required")

	conn, err := grpc.NewClient("passthrough:///unused", grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	client, err := NewClientV3FromConn(conn, ClientV3Options{})
	require.NoError(t, err)
	_, ok := client.(*clientV3)
	require.True(t, ok, "without a token exchanger, requests are not authenticated")

	client, err = NewClientV3FromConn(conn, ClientV3Options{TokenExchanger: authn.NewStaticTokenExchanger("token"), PluginID: "example-app"})
	require.NoError(t, err)
	_, ok = client.(*authenticatedClientV3)
	require.True(t, ok)

	_, err = NewClientV3FromConn(conn, ClientV3Options{TokenExchanger: authn.NewStaticTokenExchanger("token")})
	require.ErrorContains(t, err, "the plugin ID or the plugin's API groups are required")
}

func TestOptionalClientErrors(t *testing.T) {
	for _, key := range []string{pluginKeyData, pluginKeyHealth, pluginKeyMetrics} {
		for _, value := range []any{errors.New("connection closed"), "wrong client", nil} {
			t.Run(fmt.Sprintf("%s/%T", key, value), func(t *testing.T) {
				protocol := &testClientProtocol{plugins: map[string]any{
					pluginKeyAdmission:  pluginproto.NewAdmissionServiceClient(nil),
					pluginKeyConversion: pluginproto.NewConversionServiceClient(nil),
					pluginKeyRouter:     pluginproto.NewRouteServiceClient(nil),
					key:                 value,
				}}
				client, err := NewClientV3(protocol, ClientV3Options{})
				require.Nil(t, client)
				require.ErrorContains(t, err, key)
				if cause, ok := value.(error); ok {
					require.ErrorIs(t, err, cause)
				}
			})
		}
	}
}

func TestHealthAndMetricsClientsAreIndependent(t *testing.T) {
	for _, tt := range []struct {
		name            string
		health, metrics bool
	}{
		{"health only", true, false},
		{"metrics only", false, true},
		{"both", true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := &authenticationTestServer{check: func(context.Context) error { return nil }}
			opts := testServerOptions{InsecureSkipAuthentication: true}
			if tt.health {
				opts.HealthServer = server
			}
			if tt.metrics {
				opts.MetricsServer = server
			}
			client, err := NewClientV3(delegationProtocol(t, opts), ClientV3Options{})
			require.NoError(t, err)
			_, err = client.CheckHealth(t.Context(), &pluginproto.CheckHealthRequest{})
			require.Equal(t, map[bool]codes.Code{true: codes.OK, false: codes.Unimplemented}[tt.health], status.Code(err))
			_, err = client.CollectMetrics(t.Context(), &pluginproto.CollectMetricsRequest{})
			require.Equal(t, map[bool]codes.Code{true: codes.OK, false: codes.Unimplemented}[tt.metrics], status.Code(err))
		})
	}
}

type admissionClientFunc func() (*pluginproto.AdmissionReviewResponse, error)

func (f admissionClientFunc) AdmissionReview(context.Context, *pluginproto.AdmissionReviewRequest, ...grpc.CallOption) (*pluginproto.AdmissionReviewResponse, error) {
	return f()
}

func TestAdmissionWithoutHandlerIsAllowed(t *testing.T) {
	unregistered := &clientV3{admission: admissionClientFunc(func() (*pluginproto.AdmissionReviewResponse, error) {
		return nil, status.Error(codes.Unimplemented, "unknown service grafana.plugin.v3.AdmissionService")
	})}
	rsp, err := unregistered.AdmissionReview(t.Context(), pluginproto.AdmissionReviewRequest_builder{}.Build())
	require.NoError(t, err)
	require.True(t, rsp.GetAllowed())

	failing := &clientV3{admission: admissionClientFunc(func() (*pluginproto.AdmissionReviewResponse, error) {
		return nil, status.Error(codes.Unavailable, "plugin exited")
	})}
	_, err = failing.AdmissionReview(t.Context(), pluginproto.AdmissionReviewRequest_builder{}.Build())
	require.Equal(t, codes.Unavailable, status.Code(err), "other errors are returned")
}
