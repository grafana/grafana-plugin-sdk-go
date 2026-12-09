package backend

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv2"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
)

type serverModeAuthenticator func(ctx context.Context, provider authn.TokenProvider) (types.AuthInfo, error)

func (f serverModeAuthenticator) Authenticate(ctx context.Context, provider authn.TokenProvider) (types.AuthInfo, error) {
	return f(ctx, provider)
}

// freshRegistry gives the test its own default Prometheus registry, as the
// SDK registers its metrics there, once per server.
func freshRegistry(t *testing.T) {
	t.Helper()
	registerer, gatherer := prometheus.DefaultRegisterer, prometheus.DefaultGatherer
	registry := prometheus.NewRegistry()
	prometheus.DefaultRegisterer, prometheus.DefaultGatherer = registry, registry
	t.Cleanup(func() { prometheus.DefaultRegisterer, prometheus.DefaultGatherer = registerer, gatherer })
}

// testServer runs serveServer on local listeners until the test ends, and
// returns a client connection and the admin server's base URL.
func testServer(t *testing.T, opts ServeOpts) (*grpc.ClientConn, string) {
	t.Helper()
	freshRegistry(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	adminListener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serveServer(ctx, "test-app", opts, ServerSettings{ShutdownTimeout: time.Second}, listener, adminListener)
	}()
	t.Cleanup(func() {
		cancel()
		require.NoError(t, <-done)
	})

	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn, "http://" + adminListener.Addr().String()
}

// acceptAnyToken authenticates any token as a service in stacks-123.
var acceptAnyToken = serverModeAuthenticator(func(_ context.Context, _ authn.TokenProvider) (types.AuthInfo, error) {
	return authn.NewAccessTokenAuthInfo(authn.Claims[authn.AccessTokenClaims]{
		Subject: "access-policy:router",
		Rest:    authn.AccessTokenClaims{Namespace: "stacks-123"},
	}), nil
})

func TestServeServerCalls(t *testing.T) {
	conn, _ := testServer(t, ServeOpts{
		Authentication: auth.Settings{Authenticator: acceptAnyToken},
		CheckHealthHandler: CheckHealthHandlerFunc(func(context.Context, *CheckHealthRequest) (*CheckHealthResult, error) {
			return &CheckHealthResult{Status: HealthStatusOk, Message: "ok"}, nil
		}),
	})
	client := pluginv2.NewDiagnosticsClient(conn)
	pluginCtx := &pluginv2.PluginContext{PluginId: "test-app", Namespace: "stacks-123"}

	t.Run("a v2 call without a token fails", func(t *testing.T) {
		_, err := client.CheckHealth(context.Background(), &pluginv2.CheckHealthRequest{PluginContext: pluginCtx})
		require.Equal(t, codes.Unauthenticated, status.Code(err), err)
	})

	t.Run("a v2 call with a token is served", func(t *testing.T) {
		resp, err := client.CheckHealth(context.Background(), &pluginv2.CheckHealthRequest{
			PluginContext: pluginCtx,
			Headers:       map[string]string{"http_" + auth.AccessTokenHeader: "token"},
		})
		require.NoError(t, err)
		assert.Equal(t, pluginv2.CheckHealthResponse_OK, resp.Status)
	})
}

func TestServeServerReadiness(t *testing.T) {
	conn, admin := testServer(t, ServeOpts{
		Authentication: auth.Settings{Authenticator: acceptAnyToken},
	})
	health := healthpb.NewHealthClient(conn)

	servingStatus := func() healthpb.HealthCheckResponse_ServingStatus {
		resp, err := health.Check(context.Background(), &healthpb.HealthCheckRequest{})
		require.NoError(t, err)
		return resp.Status
	}
	get := func(path string) int {
		resp, err := http.Get(admin + path) //nolint:noctx
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	assert.Equal(t, healthpb.HealthCheckResponse_SERVING, servingStatus())
	assert.Equal(t, http.StatusOK, get("/readyz"))
	assert.Equal(t, http.StatusOK, get("/healthz"))
	assert.Equal(t, http.StatusOK, get("/metrics"))
	assert.Equal(t, http.StatusNotFound, get("/debug/pprof/"))
}

func TestServeServerNeedsSigningKeys(t *testing.T) {
	t.Setenv(auth.EnvVarGrafanaJWKSURL, "")
	t.Setenv(auth.EnvVarGrafanaJWKS, "")
	t.Setenv(auth.EnvVarInsecureSkipAuthentication, "")
	freshRegistry(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	adminListener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	err = serveServer(context.Background(), "test-app", ServeOpts{}, ServerSettings{}, listener, adminListener)
	require.ErrorContains(t, err, "server mode needs signing keys")
}

func TestServerSettingsFromEnv(t *testing.T) {
	t.Setenv(EnvVarServerAddress, "")
	_, enabled, err := ServerSettingsFromEnv()
	require.NoError(t, err)
	assert.False(t, enabled)

	t.Setenv(EnvVarServerAddress, ":50051")
	t.Setenv(EnvVarServerShutdownTimeout, "30s")
	s, enabled, err := ServerSettingsFromEnv()
	require.NoError(t, err)
	assert.True(t, enabled)
	assert.Equal(t, ServerSettings{Address: ":50051", AdminAddress: serve.DefaultAdminAddress, ShutdownTimeout: 30 * time.Second}, s)

	t.Setenv(EnvVarServerShutdownTimeout, "soon")
	_, _, err = ServerSettingsFromEnv()
	require.ErrorContains(t, err, EnvVarServerShutdownTimeout)
}
