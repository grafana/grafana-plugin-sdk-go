package backend

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"

	"github.com/grafana/grafana-plugin-sdk-go/backend/auth"
)

const (
	// EnvVarServerAddress, when set, runs the plugin in server mode, serving
	// its gRPC on this address, such as ":50051". See ServeServer.
	//
	// This is EXPERIMENTAL and is subject to change.
	EnvVarServerAddress = "GF_PLUGIN_SERVER_ADDRESS"

	// EnvVarAdminAddress is the address of server mode's admin HTTP server.
	// It defaults to DefaultAdminAddress.
	EnvVarAdminAddress = "GF_PLUGIN_ADMIN_ADDRESS"

	// EnvVarAdminPprof, set to "true", adds /debug/pprof to the admin server.
	EnvVarAdminPprof = "GF_PLUGIN_ADMIN_PPROF"

	// EnvVarServerShutdownTimeout bounds how long server mode lets calls in
	// flight finish on shutdown, as a Go duration such as "30s". It defaults
	// to DefaultServerShutdownTimeout.
	EnvVarServerShutdownTimeout = "GF_PLUGIN_SERVER_SHUTDOWN_TIMEOUT"

	DefaultAdminAddress          = ":9090"
	DefaultServerShutdownTimeout = 10 * time.Second

	// serverMaxMessageSize is server mode's default limit on received and
	// sent messages, matching the clients that dial plugins directly.
	serverMaxMessageSize = 100 * 1024 * 1024
	// readinessInterval is how often server mode runs the readiness check.
	readinessInterval = time.Second
)

// ServerSettings configure server mode. See ServeServer.
//
// This is EXPERIMENTAL and is subject to change.
type ServerSettings struct {
	// Address is the address the plugin's gRPC is served on.
	Address string
	// AdminAddress is the address of the admin HTTP server.
	AdminAddress string
	// Pprof adds /debug/pprof to the admin server.
	Pprof bool
	// ShutdownTimeout bounds how long calls in flight get to finish on
	// shutdown.
	ShutdownTimeout time.Duration
}

// ServerSettingsFromEnv returns the server mode settings in the environment,
// and whether server mode is enabled: it is when EnvVarServerAddress is set.
func ServerSettingsFromEnv() (ServerSettings, bool, error) {
	s := ServerSettings{
		Address:         os.Getenv(EnvVarServerAddress),
		AdminAddress:    os.Getenv(EnvVarAdminAddress),
		Pprof:           os.Getenv(EnvVarAdminPprof) == "true",
		ShutdownTimeout: DefaultServerShutdownTimeout,
	}
	if s.Address == "" {
		return s, false, nil
	}
	if s.AdminAddress == "" {
		s.AdminAddress = DefaultAdminAddress
	}
	if v := os.Getenv(EnvVarServerShutdownTimeout); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return s, true, fmt.Errorf("%s: %w", EnvVarServerShutdownTimeout, err)
		}
		s.ShutdownTimeout = d
	}
	return s, true, nil
}

// ServeServer serves the plugin's gRPC on s.Address until the process gets
// SIGINT or SIGTERM. It is for a plugin that runs as its own service, such as
// a container, and is dialed directly rather than started by Grafana.
//
// Unlike standalone mode, which is for debugging a plugin with a local Grafana,
// it reads and writes no files and leaves other processes alone. In addition to
// the plugin's services, it:
//
//   - requires an access token on every call, plugin protocol v2 included, and
//     fails to start without signing keys to check them (see auth.Settings),
//     unless auth.EnvVarInsecureSkipAuthentication is set;
//   - takes each v2 call's tenant from the stack its namespace names;
//   - serves grpc.health.v1, SERVING while the plugin is ready (see
//     ServeOpts.ReadinessCheck);
//   - accepts the keepalive pings and message sizes of clients that dial
//     plugins directly, and ages connections out so that clients spread over
//     new replicas;
//   - serves /metrics, /healthz and /readyz, and optionally /debug/pprof, on
//     an admin HTTP server at s.AdminAddress;
//   - on shutdown, reports NOT_SERVING, then gives calls in flight up to
//     s.ShutdownTimeout to finish.
//
// This is EXPERIMENTAL and is subject to change.
func ServeServer(pluginID string, opts ServeOpts, s ServerSettings) error {
	if s.Address == "" {
		return errors.New("server address must be specified")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	listener, err := net.Listen("tcp", s.Address)
	if err != nil {
		return err
	}
	adminListener, err := net.Listen("tcp", s.AdminAddress)
	if err != nil {
		_ = listener.Close()
		return err
	}
	return serveServer(ctx, pluginID, opts, s, listener, adminListener)
}

// serveServer is ServeServer on the given listeners, until ctx is done.
func serveServer(ctx context.Context, pluginID string, opts ServeOpts, s ServerSettings, listener, adminListener net.Listener) error {
	defer listener.Close()      //nolint:errcheck
	defer adminListener.Close() //nolint:errcheck

	opts.Authentication.RequireAccessToken = true
	opts, err := withAuthentication(pluginID, opts, serverHandlerMiddlewares)
	if err != nil {
		return err
	}
	if opts.Authentication.Authenticator == nil && !opts.Authentication.InsecureSkipAuthentication {
		return fmt.Errorf("server mode needs signing keys to check access tokens: set %s or %s; for local development, set %s=true",
			auth.EnvVarGrafanaJWKSURL, auth.EnvVarGrafanaJWKS, auth.EnvVarInsecureSkipAuthentication)
	}
	if opts.GRPCSettings.MaxReceiveMsgSize <= 0 {
		opts.GRPCSettings.MaxReceiveMsgSize = serverMaxMessageSize
	}
	if opts.GRPCSettings.MaxSendMsgSize <= 0 {
		opts.GRPCSettings.MaxSendMsgSize = serverMaxMessageSize
	}

	pluginOpts, err := GRPCServeOpts(opts)
	if err != nil {
		return err
	}
	server := grpc.NewServer(grpcServerOptions(opts,
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 5 * time.Second, PermitWithoutStream: true}),
		grpc.KeepaliveParams(keepalive.ServerParameters{MaxConnectionAge: 5 * time.Minute, MaxConnectionAgeGrace: 30 * time.Second}),
	)...)
	services, err := registerServers(server, pluginOpts)
	if err != nil {
		return err
	}
	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
	healthpb.RegisterHealthServer(server, healthServer)

	var ready atomic.Bool
	admin := &http.Server{
		Handler:           adminHandler(&ready, s.Pprof),
		ReadHeaderTimeout: 10 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Serve(listener) }()
	adminErr := make(chan error, 1)
	go func() { adminErr <- admin.Serve(adminListener) }()

	checkCtx, stopChecks := context.WithCancel(context.WithoutCancel(ctx))
	checksDone := make(chan struct{})
	go func() {
		defer close(checksDone)
		runReadinessChecks(checkCtx, opts.ReadinessCheck, func(ok bool) {
			ready.Store(ok)
			if ok {
				healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
			} else {
				healthServer.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
			}
		})
	}()

	Logger.Info("Serving the plugin", "pluginId", pluginID, "address", listener.Addr().String(),
		"adminAddress", adminListener.Addr().String(), "services", services)

	var runErr error
	select {
	case <-ctx.Done():
		Logger.Info("Shutting down the plugin server")
	case runErr = <-serverErr:
	case runErr = <-adminErr:
	}

	stopChecks()
	<-checksDone
	ready.Store(false)
	healthServer.Shutdown()

	stopped := make(chan struct{})
	go func() {
		server.GracefulStop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(s.ShutdownTimeout):
		Logger.Warn("Calls still in flight at the shutdown timeout; stopping", "timeout", s.ShutdownTimeout.String())
		server.Stop()
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = admin.Shutdown(shutdownCtx)

	if errors.Is(runErr, http.ErrServerClosed) || errors.Is(runErr, grpc.ErrServerStopped) {
		return nil
	}
	return runErr
}

// runReadinessChecks reports whether the plugin is ready now, and then every
// readinessInterval until ctx is done. With no check, it is ready.
func runReadinessChecks(ctx context.Context, check func(context.Context) error, report func(bool)) {
	run := func() {
		if check == nil {
			report(true)
			return
		}
		checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		err := check(checkCtx)
		if err != nil && ctx.Err() == nil {
			Logger.Debug("Plugin not ready", "error", err)
		}
		report(err == nil)
	}
	run()
	ticker := time.NewTicker(readinessInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

// adminHandler serves server mode's admin endpoints. They are unauthenticated:
// expose the admin address only to the kubelet and the metrics scraper.
func adminHandler(ready *atomic.Bool, withPprof bool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(prometheus.DefaultGatherer, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !ready.Load() {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	if withPprof {
		mux.HandleFunc("/debug/pprof/", pprof.Index)
		mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
		mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
		mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
		mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	}
	return mux
}

// serverHandlerMiddlewares are the default handler middlewares, with the
// tenant taken from each call's namespace rather than from gRPC metadata.
func serverHandlerMiddlewares() []HandlerMiddleware {
	return handlerMiddlewares(newNamespaceTenantMiddleware())
}
