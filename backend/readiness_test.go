package backend

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	plugin "github.com/hashicorp/go-plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/test/bufconn"
)

// goPluginHealthClient serves h's options on a server with the health service
// go-plugin registers, and returns a health client for it.
func goPluginHealthClient(t *testing.T, h *readinessHealth) healthpb.HealthClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(h.serverOptions()...)
	// As go-plugin's GRPCServer.Init does.
	goPluginHealth := health.NewServer()
	goPluginHealth.SetServingStatus(plugin.GRPCServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(server, goPluginHealth)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return healthpb.NewHealthClient(conn)
}

func TestReadinessHealthReplacesGoPluginHealth(t *testing.T) {
	h := newReadinessHealth()
	client := goPluginHealthClient(t, h)
	check := func(service string) healthpb.HealthCheckResponse_ServingStatus {
		t.Helper()
		resp, err := client.Check(context.Background(), &healthpb.HealthCheckRequest{Service: service})
		require.NoError(t, err)
		return resp.GetStatus()
	}

	// Not ready until the first check passes; the process is alive throughout.
	assert.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, check(""))
	assert.Equal(t, healthpb.HealthCheckResponse_SERVING, check(plugin.GRPCServiceName))

	watch, err := client.Watch(context.Background(), &healthpb.HealthCheckRequest{})
	require.NoError(t, err)
	first, err := watch.Recv()
	require.NoError(t, err)
	assert.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, first.GetStatus())

	h.setReady(true)
	assert.Equal(t, healthpb.HealthCheckResponse_SERVING, check(""))
	next, err := watch.Recv()
	require.NoError(t, err)
	assert.Equal(t, healthpb.HealthCheckResponse_SERVING, next.GetStatus())

	list, err := client.List(context.Background(), &healthpb.HealthListRequest{})
	require.NoError(t, err)
	assert.Equal(t, healthpb.HealthCheckResponse_SERVING, list.GetStatuses()[""].GetStatus())
	assert.Equal(t, healthpb.HealthCheckResponse_SERVING, list.GetStatuses()[plugin.GRPCServiceName].GetStatus())

	h.setReady(false)
	assert.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, check(""))
	assert.Equal(t, healthpb.HealthCheckResponse_SERVING, check(plugin.GRPCServiceName))
}

func TestReadinessHealthRun(t *testing.T) {
	h := newReadinessHealth()
	var failing atomic.Bool
	failing.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.run(ctx, func(context.Context) error {
			if failing.Load() {
				return errors.New("not yet")
			}
			return nil
		})
	}()
	t.Cleanup(func() { cancel(); <-done })

	client := goPluginHealthClient(t, h)
	status := func() healthpb.HealthCheckResponse_ServingStatus {
		resp, err := client.Check(context.Background(), &healthpb.HealthCheckRequest{})
		require.NoError(t, err)
		return resp.GetStatus()
	}
	assert.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, status())
	failing.Store(false)
	assert.Eventually(t, func() bool { return status() == healthpb.HealthCheckResponse_SERVING }, 5*time.Second, 50*time.Millisecond)
	assert.True(t, h.ready.Load())
}
