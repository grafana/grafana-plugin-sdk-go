// Package serve serves a plugin process's gRPC services: started by Grafana over go-plugin
// (subprocess mode), as its own service (server mode), or standalone for debugging.
//
// It serves any go-plugin PluginSet and knows nothing about the services in it, so serving
// grafana.plugin.v3 does not link the pluginv2 protobuf (backend.proto).
package serve

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	grpc_prometheus "github.com/grpc-ecosystem/go-grpc-middleware/providers/prometheus"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/recovery"
	"github.com/hashicorp/go-plugin"
	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/standalone"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/tracerprovider"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

// defaultMaxReceiveMsgSize is the receive limit outside server mode, as in backend.
const defaultMaxReceiveMsgSize = 16 * 1024 * 1024

// Options configure Manage.
type Options struct {
	// PluginID is the plugin's ID, as in its plugin.json.
	PluginID string

	// Plugins are served on the plugin's gRPC server. Each must implement plugin.GRPCPlugin.
	Plugins plugin.PluginSet

	// Authentication configures how access tokens are checked. Manage resolves it from
	// the environment (see auth.Settings.Resolve).
	Authentication auth.Settings

	// Start begins background work when the gRPC server is initialized. Its returned function
	// stops the work and waits for it to finish.
	Start   func(context.Context) func()
	Healthy func(context.Context) error
	Ready   func(context.Context) error

	// MaxReceiveMsgSize and MaxSendMsgSize limit gRPC message sizes. Zero means the default:
	// 16 MiB received and gRPC's default sent, or ServerMaxMessageSize both ways in server mode.
	MaxReceiveMsgSize int
	MaxSendMsgSize    int
}

// Manage serves opts.Plugins until the process is stopped: in server mode when
// env.ServerAddress is set, in standalone mode when debugging, or else over go-plugin,
// as a process Grafana starts.
func Manage(opts Options) error {
	defer shutdownTracer()

	if s, enabled, err := ServerSettingsFromEnv(); err != nil {
		return err
	} else if enabled {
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
		return ServeServer(ctx, opts, s, listener, adminListener)
	}

	opts, err := resolveAuthentication(opts)
	if err != nil {
		return err
	}

	if s, enabled := standalone.ServerModeEnabled(opts.PluginID); enabled {
		return serveStandalone(opts, s)
	}

	if s, enabled := standalone.ClientModeEnabled(opts.PluginID); enabled {
		// Grafana runs the dummy plugin locator to reach a standalone server in another process.
		logging.DefaultLogger.Debug("Running dummy plugin locator", "addr", s.TargetAddress, "pid", strconv.Itoa(s.TargetPID))
		standalone.RunDummyPluginLocator(s.TargetAddress)
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := func() {}
	defer func() { stop() }()
	logging.DefaultLogger.Debug("Serving plugin", "plugins", pluginNames(opts.Plugins))
	plugin.Serve(&plugin.ServeConfig{
		HandshakeConfig:  Handshake,
		VersionedPlugins: map[int]plugin.PluginSet{ProtocolVersion: opts.Plugins},
		GRPCServer: func(custom []grpc.ServerOption) *grpc.Server {
			server := grpc.NewServer(serverOptions(opts, custom...)...)
			if opts.Start != nil {
				stop = opts.Start(ctx)
			}
			return server
		},
	})
	logging.DefaultLogger.Debug("Plugin server exited")
	return nil
}

// ServeServer serves opts.Plugins on listener, and the admin endpoints (see AdminHandler) on
// adminListener, until ctx is done. It requires an access token on every call, and fails
// without signing keys to check them unless authentication is skipped for local development.
// On shutdown it reports NOT_SERVING, then gives calls in flight up to s.ShutdownTimeout.
func ServeServer(ctx context.Context, opts Options, s ServerSettings, listener, adminListener net.Listener) error {
	defer listener.Close()      //nolint:errcheck
	defer adminListener.Close() //nolint:errcheck

	opts.Authentication.RequireAccessToken = true
	opts, err := resolveAuthentication(opts)
	if err != nil {
		return err
	}
	if opts.Authentication.Authenticator == nil && !opts.Authentication.InsecureSkipAuthentication {
		return fmt.Errorf("server mode needs signing keys to check access tokens: set %s or %s; for local development, set %s=true",
			env.JWKSURL, env.JWKS, env.InsecureSkipAuthentication)
	}
	if opts.MaxReceiveMsgSize <= 0 {
		opts.MaxReceiveMsgSize = ServerMaxMessageSize
	}
	if opts.MaxSendMsgSize <= 0 {
		opts.MaxSendMsgSize = ServerMaxMessageSize
	}

	server := grpc.NewServer(serverOptions(opts,
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 5 * time.Second, PermitWithoutStream: true}),
		grpc.KeepaliveParams(keepalive.ServerParameters{MaxConnectionAge: 5 * time.Minute, MaxConnectionAgeGrace: 30 * time.Second}),
	)...)
	services, err := RegisterPlugins(server, opts.Plugins)
	if err != nil {
		return err
	}
	healthServer := health.NewServer()
	healthServer.SetServingStatus(plugin.GRPCServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(server, healthServer)

	var ready atomic.Bool
	ready.Store(true)
	admin := &http.Server{
		Handler:           AdminHandler(&ready, s.Pprof, opts.Healthy, opts.Ready),
		ReadHeaderTimeout: 10 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Serve(listener) }()
	adminErr := make(chan error, 1)
	go func() { adminErr <- admin.Serve(adminListener) }()

	logging.DefaultLogger.Info("Serving the plugin", "pluginId", opts.PluginID, "address", listener.Addr().String(),
		"adminAddress", adminListener.Addr().String(), "services", services)

	if opts.Start != nil {
		defer opts.Start(ctx)()
	}

	var runErr error
	select {
	case <-ctx.Done():
		logging.DefaultLogger.Info("Shutting down the plugin server")
	case runErr = <-serverErr:
	case runErr = <-adminErr:
	}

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
		logging.DefaultLogger.Warn("Calls still in flight at the shutdown timeout; stopping", "timeout", s.ShutdownTimeout.String())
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

// RegisterPlugins registers each plugin in plugins on server, and returns their names.
// There is no go-plugin broker outside subprocess mode, so a plugin that uses one fails.
func RegisterPlugins(server *grpc.Server, plugins plugin.PluginSet) ([]string, error) {
	var names []string
	for _, name := range pluginNames(plugins) {
		gp, ok := plugins[name].(plugin.GRPCPlugin)
		if !ok {
			logging.DefaultLogger.Warn("Skipping plugin that does not implement GRPCPlugin", "plugin", name)
			continue
		}
		if err := gp.GRPCServer(nil, server); err != nil {
			return nil, fmt.Errorf("register plugin %q: %w", name, err)
		}
		names = append(names, name)
	}
	return names, nil
}

// serveStandalone serves opts.Plugins on a gRPC server that go-plugin does not manage, for
// debugging a plugin with a local Grafana. It writes the address and PID files that Grafana's
// dummy plugin locator reads, and removes them when it stops.
func serveStandalone(opts Options, info standalone.ServerSettings) error {
	if info.Address == "" {
		return errors.New("standalone address must be specified")
	}
	if info.Dir == "" {
		return errors.New("directory must be specified")
	}

	logging.DefaultLogger.Info("Creating standalone address and pid files", "dir", info.Dir)
	if err := standalone.CreateStandaloneAddressFile(info.Address, info.Dir); err != nil {
		return fmt.Errorf("create standalone address file: %w", err)
	}
	if err := standalone.CreateStandalonePIDFile(os.Getpid(), info.Dir); err != nil {
		return fmt.Errorf("create standalone pid file: %w", err)
	}
	defer func() {
		logging.DefaultLogger.Info("Cleaning up standalone address and pid files")
		if err := standalone.CleanupStandaloneAddressFile(info); err != nil {
			logging.DefaultLogger.Error("Error while cleaning up standalone address file", "error", err)
		}
		if err := standalone.CleanupStandalonePIDFile(info); err != nil {
			logging.DefaultLogger.Error("Error while cleaning up standalone pid file", "error", err)
		}
		// Kill the dummy locator so Grafana reloads the plugin.
		standalone.FindAndKillCurrentPlugin(info.Dir)
	}()
	// When debugging, kill the running instances so that Grafana reconnects.
	standalone.FindAndKillCurrentPlugin(info.Dir)

	server := grpc.NewServer(serverOptions(opts)...)
	names, err := RegisterPlugins(server, opts.Plugins)
	if err != nil {
		return err
	}
	logging.DefaultLogger.Debug("Standalone plugin server", "capabilities", names)
	listener, err := net.Listen("tcp", info.Address)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Serve(listener) }()
	if opts.Start != nil {
		defer opts.Start(ctx)()
	}
	select {
	case <-ctx.Done():
		server.Stop()
		return <-serverErr
	case err := <-serverErr:
		return err
	}
}

// resolveAuthentication resolves opts.Authentication from the environment, and logs how
// requests are checked.
func resolveAuthentication(opts Options) (Options, error) {
	settings, err := opts.Authentication.Resolve(opts.PluginID)
	if err != nil {
		return opts, fmt.Errorf("authentication: %w", err)
	}
	opts.Authentication = settings
	switch {
	case settings.Authenticator != nil:
	case settings.InsecureSkipAuthentication:
		logging.DefaultLogger.Warn("Access tokens are not checked: callers can claim any identity; use this only for local development", "pluginId", opts.PluginID)
	default:
		logging.DefaultLogger.Warn("No authenticator configured: plugin protocol v3 requests will be rejected; set "+env.JWKSURL+" or "+env.JWKS+"; for local development, set "+env.InsecureSkipAuthentication+"=true", "pluginId", opts.PluginID)
	}
	return opts, nil
}

// serverOptions returns the gRPC server options every mode uses, followed by custom: request
// metrics, panic recovery, access token checks, tracing and message size limits.
func serverOptions(opts Options, custom ...grpc.ServerOption) []grpc.ServerOption {
	if opts.MaxReceiveMsgSize <= 0 {
		opts.MaxReceiveMsgSize = defaultMaxReceiveMsgSize
	}
	metrics := serverMetrics()
	reqAuth := auth.NewRequestAuthenticator(opts.Authentication)
	options := []grpc.ServerOption{
		grpc.MaxRecvMsgSize(opts.MaxReceiveMsgSize),
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(
			metrics.UnaryServerInterceptor(),
			recovery.UnaryServerInterceptor(recovery.WithRecoveryHandler(handlePanic)),
			reqAuth.UnaryServerInterceptor(),
		),
		grpc.ChainStreamInterceptor(
			metrics.StreamServerInterceptor(),
			recovery.StreamServerInterceptor(recovery.WithRecoveryHandler(handlePanic)),
			reqAuth.StreamServerInterceptor(),
		),
	}
	if opts.MaxSendMsgSize > 0 {
		options = append(options, grpc.MaxSendMsgSize(opts.MaxSendMsgSize))
	}
	return append(options, custom...)
}

// serverMetrics registers the gRPC server metrics once per process.
func serverMetrics() *grpc_prometheus.ServerMetrics {
	m := grpc_prometheus.NewServerMetrics(grpc_prometheus.WithServerHandlingTimeHistogram())
	if err := prometheus.Register(m); err != nil {
		if registered, ok := errors.AsType[prometheus.AlreadyRegisteredError](err); ok {
			if existing, ok := registered.ExistingCollector.(*grpc_prometheus.ServerMetrics); ok {
				return existing
			}
		}
		logging.DefaultLogger.Warn("Could not register gRPC server metrics", "error", err)
	}
	return m
}

func handlePanic(p any) error {
	logging.DefaultLogger.Error("panic triggered", "error", p, "stack", string(debug.Stack()))
	return status.Errorf(codes.Unknown, "panic triggered: %v", p)
}

// shutdownTracer flushes the tracer provider that SetupTracer installed, if any.
func shutdownTracer() {
	tp, ok := otel.GetTracerProvider().(tracerprovider.TracerProvider)
	if !ok {
		return
	}
	logging.DefaultLogger.Debug("Closing tracing")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := tp.Shutdown(ctx); err != nil {
		logging.DefaultLogger.Error("error while shutting down tracer", "error", err)
	}
}

func pluginNames(plugins plugin.PluginSet) []string {
	names := make([]string, 0, len(plugins))
	for name := range plugins {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
