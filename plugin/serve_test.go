package plugin

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	internalserve "github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
	"github.com/grafana/grafana-plugin-sdk-go/v3/service"
)

type testRunner struct {
	name string
	run  func(context.Context) error
}

func (r testRunner) Target() string                { return r.name }
func (r testRunner) Run(ctx context.Context) error { return r.run(ctx) }

func TestServeDirectHandlers(t *testing.T) {
	t.Setenv(string(env.JWKS), "")
	t.Setenv(string(env.JWKSURL), "")
	old := manage
	t.Cleanup(func() { manage = old })
	started, stopped := make(chan struct{}), make(chan struct{})
	runner := testRunner{"worker", func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}}
	want := errors.New("server stopped")
	manage = func(opts internalserve.Options) error {
		require.Equal(t, "example", opts.PluginID)
		require.Equal(t, []string{"example.grafana.app"}, opts.Authentication.Audiences)
		require.True(t, opts.Authentication.InsecureSkipAuthentication)
		server := grpc.NewServer()
		defer server.Stop()
		names, err := internalserve.RegisterPlugins(server, opts.Plugins)
		require.NoError(t, err)
		require.Len(t, names, 5)
		stop := opts.Start(t.Context())
		defer stop()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("runner did not start without an API client")
		}
		return want
	}
	err := Serve(ServeOpts{
		PluginID: "example", Authentication: &auth.Settings{Audiences: []string{"example.grafana.app"}, InsecureSkipAuthentication: true},
		Runners: []Runnable{runner},
	})
	require.ErrorIs(t, err, want)
	select {
	case <-stopped:
	default:
		t.Fatal("runner was not joined")
	}
}

func TestSelectRunners(t *testing.T) {
	runners := []Runnable{testRunner{name: "one"}, testRunner{name: "two"}}
	for _, tc := range []struct {
		targets []string
		names   []string
	}{
		{nil, []string{"one", "two"}}, {[]string{"all"}, []string{"one", "two"}},
		{[]string{"none"}, nil}, {[]string{"two", "two"}, []string{"two"}},
	} {
		got, err := selectRunners(runners, tc.targets)
		require.NoError(t, err)
		var names []string
		for _, r := range got {
			names = append(names, r.Target())
		}
		require.Equal(t, tc.names, names)
	}
	for _, targets := range [][]string{{"missing"}, {"all", "one"}, {"none", "one"}} {
		_, err := selectRunners(runners, targets)
		require.Error(t, err)
	}
	for _, runners := range [][]Runnable{{nil}, {testRunner{name: ""}}, {testRunner{name: "all"}}, {testRunner{name: "one"}, testRunner{name: "one"}}} {
		_, err := selectRunners(runners, nil)
		require.Error(t, err)
	}
	require.Equal(t, []string{"one", "two"}, parseTargets(" one, two,one,, "))
}

func TestDiagnostics(t *testing.T) {
	handler := NewDiagnosticsHandler(nil)
	_, err := handler.CheckHealth(t.Context(), &pluginv3.CheckHealthRequest{})
	require.Equal(t, codes.Unimplemented, status.Code(err))
	registry := prometheus.NewRegistry()
	counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "serve_test_total", Help: "test"})
	registry.MustRegister(counter)
	counter.Inc()
	previous := prometheus.DefaultGatherer
	prometheus.DefaultGatherer = registry
	t.Cleanup(func() { prometheus.DefaultGatherer = previous })
	res, err := handler.CollectMetrics(t.Context(), &pluginv3.CollectMetricsRequest{})
	require.NoError(t, err)
	require.Contains(t, string(res.GetMetrics()), "serve_test_total 1")
	request := pluginv3.CheckHealthRequest_builder{Resource: pluginv3.ResourceObject_builder{Name: new("settings")}.Build()}.Build()
	expected := pluginv3.CheckHealthResponse_builder{Message: new("checked")}.Build()
	handler = NewDiagnosticsHandler(service.HealthCheckFunc(func(ctx context.Context, req *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
		require.Same(t, request, req)
		require.Same(t, t.Context(), ctx)
		return expected, nil
	}))
	got, err := handler.CheckHealth(t.Context(), request)
	require.NoError(t, err)
	require.Same(t, expected, got)
}

func TestServeServerLifecycle(t *testing.T) {
	t.Setenv(string(env.JWKS), "")
	t.Setenv(string(env.JWKSURL), "")
	t.Setenv(string(env.InsecureSkipAuthentication), "true")
	previous := manage
	t.Cleanup(func() { manage = previous })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started, stopped := make(chan struct{}), make(chan struct{})
	serverDone := make(chan error, 1)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	admin, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close(); _ = admin.Close() })
	manage = func(opts internalserve.Options) error {
		return internalserve.ServeServer(ctx, opts, internalserve.ServerSettings{ShutdownTimeout: time.Second}, listener, admin)
	}
	go func() {
		serverDone <- Serve(ServeOpts{
			PluginID: "test",
			Handlers: Handlers{
				Health: service.HealthCheckFunc(func(context.Context, *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
					return pluginv3.CheckHealthResponse_builder{Status: pluginv3.CheckHealthResponse_HEALTH_STATUS_OK.Enum()}.Build(), nil
				}),
			},
			Healthy: func(context.Context) error { return nil },
			Ready:   func(context.Context) error { return errors.New("warming up") },
			Runners: []Runnable{testRunner{"worker", func(ctx context.Context) error { close(started); <-ctx.Done(); close(stopped); return nil }}},
		})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-serverDone:
		// Allow both the gRPC drain and the HTTP server's five-second shutdown.
		case <-time.After(10 * time.Second):
			t.Error("server did not stop")
		}
	})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not start")
	}
	httpClient := &http.Client{Timeout: 5 * time.Second}
	for path, code := range map[string]int{"/healthz": 200, "/readyz": 503} {
		res, err := httpClient.Get("http://" + admin.Addr().String() + path)
		require.NoError(t, err)
		require.Equal(t, code, res.StatusCode)
		require.NoError(t, res.Body.Close())
	}
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close() //nolint:errcheck
	callCtx, callCancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer callCancel()
	res, err := pluginv3.NewDiagnosticsServiceClient(conn).CheckHealth(callCtx, &pluginv3.CheckHealthRequest{})
	require.NoError(t, err)
	require.Equal(t, pluginv3.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus())
	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("runner was not canceled")
	}
}
