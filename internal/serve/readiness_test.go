package serve

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/hashicorp/go-plugin"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func TestServerReadinessTransitions(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	admin, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	var passing atomic.Bool
	firstCheck := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		first := true
		done <- ServeServer(ctx, Options{
			Authentication: auth.Settings{InsecureSkipAuthentication: true},
			Ready: func(ctx context.Context) error {
				if first {
					first = false
					close(firstCheck)
					select {
					case <-release:
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				if !passing.Load() {
					return errors.New("api-access: policy missing folders:get")
				}
				return nil
			},
		}, ServerSettings{ShutdownTimeout: time.Second}, listener, admin)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(10 * time.Second):
			t.Error("server did not stop")
		}
	})
	select {
	case <-firstCheck:
	case <-time.After(5 * time.Second):
		t.Fatal("readiness did not start")
	}
	client := &http.Client{Timeout: time.Second}
	probe := func(path string) (int, string) {
		res, err := client.Get("http://" + admin.Addr().String() + path)
		if err != nil {
			return 0, err.Error()
		}
		defer res.Body.Close() //nolint:errcheck
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	code, _ := probe("/readyz")
	require.Equal(t, http.StatusServiceUnavailable, code, "startup must not be ready while the first check is pending")
	code, _ = probe("/healthz")
	require.Equal(t, http.StatusOK, code)
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close() //nolint:errcheck
	health := healthpb.NewHealthClient(conn)
	callCtx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	for _, service := range []string{"", plugin.GRPCServiceName} {
		res, err := health.Check(callCtx, &healthpb.HealthCheckRequest{Service: service})
		require.NoError(t, err)
		require.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, res.Status)
	}
	watch, err := health.Watch(callCtx, &healthpb.HealthCheckRequest{Service: plugin.GRPCServiceName})
	require.NoError(t, err)
	initial, err := watch.Recv()
	require.NoError(t, err)
	require.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, initial.Status)
	close(release)
	require.Eventually(t, func() bool {
		code, body := probe("/readyz")
		return code == http.StatusServiceUnavailable && strings.Contains(body, "folders:get")
	}, 5*time.Second, 10*time.Millisecond)
	passing.Store(true)
	ready, err := watch.Recv()
	require.NoError(t, err)
	require.Equal(t, healthpb.HealthCheckResponse_SERVING, ready.Status)
	require.Eventually(t, func() bool { code, _ := probe("/readyz"); return code == http.StatusOK }, 5*time.Second, 10*time.Millisecond)
	passing.Store(false)
	failed, err := watch.Recv()
	require.NoError(t, err)
	require.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, failed.Status)
	code, body := probe("/readyz")
	require.Equal(t, http.StatusServiceUnavailable, code)
	require.Contains(t, body, "folders:get")
	stop() // End the watch before graceful shutdown.
}
