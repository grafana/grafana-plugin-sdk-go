package backend

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync/atomic"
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
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/backend/auth"
	"github.com/grafana/grafana-plugin-sdk-go/genproto/pluginv2"
	"github.com/grafana/grafana-plugin-sdk-go/internal/tenant"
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
	var gotTenant atomic.Value
	conn, _ := testServer(t, ServeOpts{
		Authentication: auth.Settings{Authenticator: acceptAnyToken},
		CheckHealthHandler: CheckHealthHandlerFunc(func(ctx context.Context, _ *CheckHealthRequest) (*CheckHealthResult, error) {
			gotTenant.Store(tenant.IDFromContext(ctx))
			return &CheckHealthResult{Status: HealthStatusOk, Message: "ok"}, nil
		}),
	})
	client := pluginv2.NewDiagnosticsClient(conn)
	pluginCtx := &pluginv2.PluginContext{PluginId: "test-app", Namespace: "stacks-123"}

	t.Run("a v2 call without a token fails", func(t *testing.T) {
		_, err := client.CheckHealth(context.Background(), &pluginv2.CheckHealthRequest{PluginContext: pluginCtx})
		require.Equal(t, codes.Unauthenticated, status.Code(err), err)
	})

	t.Run("a v2 call with a token is served, with the tenant of its namespace", func(t *testing.T) {
		// The tenant the caller claims in metadata is replaced by the namespace's.
		ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs(tenant.CtxKey, "999"))
		resp, err := client.CheckHealth(ctx, &pluginv2.CheckHealthRequest{
			PluginContext: pluginCtx,
			Headers:       map[string]string{"http_" + auth.AccessTokenHeader: "token"},
		})
		require.NoError(t, err)
		assert.Equal(t, pluginv2.CheckHealthResponse_OK, resp.Status)
		assert.Equal(t, "123", gotTenant.Load())
	})
}

func TestServeServerReadiness(t *testing.T) {
	var ready atomic.Bool
	conn, admin := testServer(t, ServeOpts{
		Authentication: auth.Settings{Authenticator: acceptAnyToken},
		ReadinessCheck: func(context.Context) error {
			if !ready.Load() {
				return errors.New("informers not synced")
			}
			return nil
		},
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

	assert.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, servingStatus())
	assert.Equal(t, http.StatusServiceUnavailable, get("/readyz"))
	assert.Equal(t, http.StatusOK, get("/healthz"))
	assert.Equal(t, http.StatusOK, get("/metrics"))
	assert.Equal(t, http.StatusNotFound, get("/debug/pprof/"))

	ready.Store(true)
	require.Eventually(t, func() bool {
		return servingStatus() == healthpb.HealthCheckResponse_SERVING && get("/readyz") == http.StatusOK
	}, 5*time.Second, 50*time.Millisecond)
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
	assert.Equal(t, ServerSettings{Address: ":50051", AdminAddress: DefaultAdminAddress, ShutdownTimeout: 30 * time.Second}, s)

	t.Setenv(EnvVarServerShutdownTimeout, "soon")
	_, _, err = ServerSettingsFromEnv()
	require.ErrorContains(t, err, EnvVarServerShutdownTimeout)
}
