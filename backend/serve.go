package backend

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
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
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/backend/auth"
	"github.com/grafana/grafana-plugin-sdk-go/backend/grpcplugin"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
	"github.com/grafana/grafana-plugin-sdk-go/backend/tracing"
	"github.com/grafana/grafana-plugin-sdk-go/genproto/pluginv2"
	"github.com/grafana/grafana-plugin-sdk-go/internal/standalone"
	"github.com/grafana/grafana-plugin-sdk-go/internal/tracerprovider"
)

const defaultServerMaxReceiveMessageSize = 1024 * 1024 * 16

// GRPCSettings settings for gRPC.
type GRPCSettings struct {
	// MaxReceiveMsgSize the max gRPC message size in bytes the plugin can receive.
	// If this is <= 0, gRPC uses the default 16MB.
	MaxReceiveMsgSize int

	// MaxSendMsgSize the max gRPC message size in bytes the plugin can send.
	// If this is <= 0, gRPC uses the default `math.MaxInt32`.
	MaxSendMsgSize int
}

// ServeOpts options for serving plugins.
type ServeOpts struct {
	// CheckHealthHandler handler for health checks.
	CheckHealthHandler CheckHealthHandler

	// CallResourceHandler handler for resource calls.
	// Optional to implement.
	CallResourceHandler CallResourceHandler

	// QueryDataHandler handler for data queries.
	// Required to implement if data source.
	QueryDataHandler QueryDataHandler

	// QueryChunkedDataHandler handler for data streaming queries.
	// Required to implement if the data source and supports this feature.
	QueryChunkedDataHandler QueryChunkedDataHandler

	// StreamHandler handler for streaming queries.
	StreamHandler StreamHandler

	// GRPCSettings settings for gPRC.
	GRPCSettings GRPCSettings

	// HandlerMiddlewares list of handler middlewares to decorate handlers with.
	HandlerMiddlewares []HandlerMiddleware

	// Attach custom plugins plugins to the gRPC server.
	ExtraPlugins plugin.PluginSet

	// Authentication configures how access tokens are checked. Manage fills it
	// in from the environment (see auth.Settings.Resolve).
	Authentication auth.Settings

	// ReadinessCheck, if set, reports whether the plugin is ready to serve
	// calls. It runs every second, and while it returns an error, grpc.health.v1
	// reports the plugin, the service "", NOT_SERVING, and in server mode
	// /readyz fails. This holds in every mode: when Grafana starts the plugin,
	// the health service otherwise registered by go-plugin answers from it, and
	// go-plugin's own service, "plugin", stays SERVING while the process is up.
	//
	// This is EXPERIMENTAL and is subject to change.
	ReadinessCheck func(context.Context) error
}

// ServeOptsDecorator receives the ServeOpts a plugin is about to be served with and returns the
// ServeOpts to serve instead. pluginID is the plugin's own ID, as in its plugin.json.
//
// A decorator may return opts unchanged, or replace handlers, for example to serve only error
// responses when the plugin is not licensed. It should return an error only when the plugin
// cannot be served at all.
//
// This is EXPERIMENTAL and is subject to change. It exists for marketplace plugin licensing; see
// the experimental/marketplace package.
type ServeOptsDecorator func(pluginID string, opts ServeOpts) (ServeOpts, error)

func (opts ServeOpts) HandlerWithMiddlewares() (Handler, error) {
	checkHealthHandler := opts.CheckHealthHandler
	if checkHealthHandler == nil {
		// Supply a default because middleware may forward to a nil handler.
		checkHealthHandler = CheckHealthHandlerFunc(defaultCheckHealth)
	}

	handlers := Handlers{
		CheckHealthHandler:      checkHealthHandler,
		CallResourceHandler:     opts.CallResourceHandler,
		QueryDataHandler:        opts.QueryDataHandler,
		QueryChunkedDataHandler: opts.QueryChunkedDataHandler,
		StreamHandler:           opts.StreamHandler,
	}

	return HandlerFromMiddlewares(handlers, opts.HandlerMiddlewares...)
}

func defaultCheckHealth(context.Context, *CheckHealthRequest) (*CheckHealthResult, error) {
	return &CheckHealthResult{
		Status:  HealthStatusError,
		Message: "Health check not implemented by this plugin",
	}, nil
}

func GRPCServeOpts(opts ServeOpts) (grpcplugin.ServeOpts, error) {
	handler, err := opts.HandlerWithMiddlewares()
	if err != nil {
		return grpcplugin.ServeOpts{}, fmt.Errorf("failed to create handler with middlewares: %w", err)
	}

	pluginOpts := grpcplugin.ServeOpts{
		DiagnosticsServer: newDiagnosticsSDKAdapter(prometheus.DefaultGatherer, handler),
		ExtraPlugins:      opts.ExtraPlugins,
	}

	if opts.CallResourceHandler != nil {
		pluginOpts.ResourceServer = newResourceSDKAdapter(handler)
	}

	if opts.QueryDataHandler != nil {
		// The middleware handler always implements QueryChunkedData, so the adapter
		// must get nil when the plugin has no QueryChunkedDataHandler.
		var queryChunkedDataHandler QueryChunkedDataHandler
		if opts.QueryChunkedDataHandler != nil {
			queryChunkedDataHandler = handler
		}
		pluginOpts.DataServer = newDataSDKAdapter(handler, queryChunkedDataHandler)
	}

	if opts.StreamHandler != nil {
		pluginOpts.StreamServer = newStreamSDKAdapter(handler)
	}
	return pluginOpts, nil
}

// grpcServerOptions returns a new []grpc.ServerOption that can be passed to grpc.NewServer.
// The returned options are the default ones, and any customOpts are appended at the end.
// The default options are:
//   - default middlewares (see defaultGRPCMiddlewares)
//   - otel grpc stats handler (see otelgrpc.NewServerHandler)
func grpcServerOptions(serveOpts ServeOpts, customOpts ...grpc.ServerOption) []grpc.ServerOption {
	options := defaultGRPCMiddlewares(serveOpts)
	options = append(options, customOpts...)
	return options
}

func handlePanic(p any) (err error) {
	log.DefaultLogger.Error("panic triggered", "error", p, "stack", string(debug.Stack()))
	return status.Errorf(codes.Unknown, "panic triggered: %v", p)
}

func defaultGRPCMiddlewares(opts ServeOpts) []grpc.ServerOption {
	if opts.GRPCSettings.MaxReceiveMsgSize <= 0 {
		opts.GRPCSettings.MaxReceiveMsgSize = defaultServerMaxReceiveMessageSize
	}

	srvMetrics := grpc_prometheus.NewServerMetrics(grpc_prometheus.WithServerHandlingTimeHistogram())
	prometheus.MustRegister(srvMetrics)

	// Checks the access token on plugin protocol v3 requests, except ListManifests.
	reqAuth := auth.NewRequestAuthenticator(opts.Authentication)

	grpcMiddlewares := []grpc.ServerOption{
		grpc.MaxRecvMsgSize(opts.GRPCSettings.MaxReceiveMsgSize),
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(
			srvMetrics.UnaryServerInterceptor(),
			recovery.UnaryServerInterceptor(recovery.WithRecoveryHandler(handlePanic)),
			reqAuth.UnaryServerInterceptor(),
		),
		grpc.ChainStreamInterceptor(
			srvMetrics.StreamServerInterceptor(),
			recovery.StreamServerInterceptor(recovery.WithRecoveryHandler(handlePanic)),
			reqAuth.StreamServerInterceptor(),
		),
	}
	if opts.GRPCSettings.MaxSendMsgSize > 0 {
		grpcMiddlewares = append([]grpc.ServerOption{grpc.MaxSendMsgSize(opts.GRPCSettings.MaxSendMsgSize)}, grpcMiddlewares...)
	}
	return grpcMiddlewares
}

// Serve starts serving the plugin over gRPC.
//
// Deprecated: Serve exists for historical compatibility
// and might be removed in a future version. Please migrate to use [Manage] instead.
func Serve(opts ServeOpts) error {
	pluginOpts, err := GRPCServeOpts(opts)
	if err != nil {
		return err
	}

	var healthOpts []grpc.ServerOption
	if opts.ReadinessCheck != nil {
		h := newReadinessHealth()
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		go h.run(ctx, opts.ReadinessCheck)
		healthOpts = h.serverOptions()
	}
	pluginOpts.GRPCServer = func(customOptions []grpc.ServerOption) *grpc.Server {
		return grpc.NewServer(grpcServerOptions(opts, append(customOptions, healthOpts...)...)...)
	}
	return grpcplugin.Serve(pluginOpts)
}

// GracefulStandaloneServe starts a gRPC server that is not managed by hashicorp.
// The provided standalone.Args must have an address set, or the function returns an error.
// The function handles creating/cleaning up the standalone address file, and graceful GRPC server termination.
// The function returns after the GRPC server has been terminated.
func GracefulStandaloneServe(dsopts ServeOpts, info standalone.ServerSettings) error {
	// We must have an address if we want to run the plugin in standalone mode
	if info.Address == "" {
		return errors.New("standalone address must be specified")
	}

	if info.Dir == "" {
		return errors.New("directory must be specified")
	}

	// Write the address and PID to local files
	log.DefaultLogger.Info("Creating standalone address and pid files", "dir", info.Dir)
	if err := standalone.CreateStandaloneAddressFile(info.Address, info.Dir); err != nil {
		return fmt.Errorf("create standalone address file: %w", err)
	}
	if err := standalone.CreateStandalonePIDFile(os.Getpid(), info.Dir); err != nil {
		return fmt.Errorf("create standalone pid file: %w", err)
	}

	// sadly vs-code can not listen to shutdown events
	// https://github.com/golang/vscode-go/issues/120

	// Cleanup function that deletes standalone.txt and pid.txt, if it exists. Fails silently.
	// This is so the address file is deleted when the plugin shuts down gracefully, if possible.
	defer func() {
		log.DefaultLogger.Info("Cleaning up standalone address and pid files")
		if err := standalone.CleanupStandaloneAddressFile(info); err != nil {
			log.DefaultLogger.Error("Error while cleaning up standalone address file", "error", err)
		}
		if err := standalone.CleanupStandalonePIDFile(info); err != nil {
			log.DefaultLogger.Error("Error while cleaning up standalone pid file", "error", err)
		}
		// Kill the dummy locator so Grafana reloads the plugin
		standalone.FindAndKillCurrentPlugin(info.Dir)
	}()

	// When debugging, be sure to kill the running instances, so that we can reconnect
	standalone.FindAndKillCurrentPlugin(info.Dir)

	// Start GRPC server
	pluginOpts, err := GRPCServeOpts(dsopts)
	if err != nil {
		return err
	}

	if pluginOpts.GRPCServer == nil {
		pluginOpts.GRPCServer = func(customOptions []grpc.ServerOption) *grpc.Server {
			return grpc.NewServer(grpcServerOptions(dsopts, customOptions...)...)
		}
	}

	server := pluginOpts.GRPCServer(nil)

	plugKeys, err := registerServers(server, pluginOpts)
	if err != nil {
		return err
	}
	if dsopts.ReadinessCheck != nil {
		h := newReadinessHealth()
		healthpb.RegisterHealthServer(server, h)
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		go h.run(ctx, dsopts.ReadinessCheck)
	}

	// Start the GRPC server and handle graceful shutdown to ensure we execute deferred functions correctly
	log.DefaultLogger.Debug("Standalone plugin server", "capabilities", plugKeys)
	listener, err := net.Listen("tcp", info.Address)
	if err != nil {
		return err
	}

	signalChan := make(chan os.Signal, 1)
	serverErrChan := make(chan error, 1)
	signal.Notify(signalChan, syscall.SIGINT, syscall.SIGTERM)

	// Unregister signal handlers before returning
	defer signal.Stop(signalChan)

	// Start GRPC server in a separate goroutine
	go func() {
		serverErrChan <- server.Serve(listener)
	}()

	// Block until signal or GRPC server termination
	select {
	case <-signalChan:
		// Signal received, stop the server
		server.Stop()
		if err := <-serverErrChan; err != nil {
			// Bubble up error
			return err
		}
	case err := <-serverErrChan:
		// Server stopped prematurely, bubble up the error
		return err
	}

	log.DefaultLogger.Debug("Plugin server exited")
	return nil
}

// Manage runs the plugin in either server mode (see ServeServer), standalone mode, dummy locator
// or normal (hashicorp) mode.
//
// Manage checks the access token on plugin protocol v2 calls that have one,
// and on every plugin protocol v3 request but DiscoveryService.ListManifests,
// which lists public manifests (see the auth package). Handlers get
// the caller with types.AuthInfoFrom. Invalid signing keys in the environment
// make Manage fail.
func Manage(pluginID string, serveOpts ServeOpts) error {
	defer func() {
		tp, ok := otel.GetTracerProvider().(tracerprovider.TracerProvider)
		if !ok {
			return
		}

		Logger.Debug("Closing tracing")
		ctx, canc := context.WithTimeout(context.Background(), time.Second*5)
		defer canc()
		if err := tp.Shutdown(ctx); err != nil {
			Logger.Error("error while shutting down tracer", "error", err)
		}
	}()

	if s, enabled, err := ServerSettingsFromEnv(); err != nil {
		return err
	} else if enabled {
		// Serve the plugin as its own service, dialed directly
		return ServeServer(pluginID, serveOpts, s)
	}

	serveOpts, err := withAuthentication(pluginID, serveOpts, defaultHandlerMiddlewares)
	if err != nil {
		return err
	}

	if s, enabled := standalone.ServerModeEnabled(pluginID); enabled {
		// Run the standalone GRPC server
		return GracefulStandaloneServe(serveOpts, s)
	}

	if s, enabled := standalone.ClientModeEnabled(pluginID); enabled {
		// Grafana is trying to run the dummy plugin locator to connect to the standalone GRPC server (separate process)
		Logger.Debug("Running dummy plugin locator", "addr", s.TargetAddress, "pid", strconv.Itoa(s.TargetPID))
		standalone.RunDummyPluginLocator(s.TargetAddress)
		return nil
	}

	// The default/normal hashicorp path.
	return Serve(serveOpts)
}

// TestStandaloneServe starts a gRPC server that is not managed by hashicorp.
// The function returns the gRPC server which should be closed by the consumer.
func TestStandaloneServe(opts ServeOpts, address string) (*grpc.Server, error) {
	opts, err := withAuthentication("", opts, defaultHandlerMiddlewares)
	if err != nil {
		return nil, err
	}

	pluginOpts, err := GRPCServeOpts(opts)
	if err != nil {
		return nil, err
	}

	if pluginOpts.GRPCServer == nil {
		pluginOpts.GRPCServer = func(customOptions []grpc.ServerOption) *grpc.Server {
			return grpc.NewServer(grpcServerOptions(opts, customOptions...)...)
		}
	}

	server := pluginOpts.GRPCServer(nil)

	plugKeys, err := registerServers(server, pluginOpts)
	if err != nil {
		return nil, err
	}

	// Start the GRPC server and handle graceful shutdown to ensure we execute deferred functions correctly
	log.DefaultLogger.Info("Standalone plugin server", "capabilities", plugKeys)
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}

	serverErrChan := make(chan error, 1)
	// Start GRPC server in a separate goroutine
	go func() {
		serverErrChan <- server.Serve(listener)
	}()

	// Wait until signal or GRPC server termination in a separate goroutine
	go func() {
		err := <-serverErrChan
		if err != nil {
			log.DefaultLogger.Error("Server experienced an error", "error", err)
		}
	}()

	return server, nil
}

func defaultHandlerMiddlewares() []HandlerMiddleware {
	return []HandlerMiddleware{
		newTenantIDMiddleware(),
		newContextualLoggerMiddleware(),
		NewTracingMiddleware(tracing.DefaultTracer()),
		NewMetricsMiddleware(prometheus.DefaultRegisterer, "grafana", false),
		NewLoggerMiddleware(Logger, nil),
		newHeaderMiddleware(),
		NewAlertForwarderMiddleware(),
		newHARCaptureMiddleware(),
		NewErrorSourceMiddleware(),
	}
}

// registerServers registers the plugin's services on server, and returns
// their names.
func registerServers(server *grpc.Server, pluginOpts grpcplugin.ServeOpts) ([]string, error) {
	var plugKeys []string
	if pluginOpts.DiagnosticsServer != nil {
		pluginv2.RegisterDiagnosticsServer(server, pluginOpts.DiagnosticsServer)
		plugKeys = append(plugKeys, "diagnostics")
	}

	if pluginOpts.ResourceServer != nil {
		pluginv2.RegisterResourceServer(server, pluginOpts.ResourceServer)
		plugKeys = append(plugKeys, "resources")
	}

	if pluginOpts.DataServer != nil {
		pluginv2.RegisterDataServer(server, pluginOpts.DataServer)
		plugKeys = append(plugKeys, "data")
	}

	if pluginOpts.StreamServer != nil {
		pluginv2.RegisterStreamServer(server, pluginOpts.StreamServer)
		plugKeys = append(plugKeys, "stream")
	}

	extraKeys, err := registerExtraPlugins(server, pluginOpts.ExtraPlugins)
	if err != nil {
		return nil, err
	}
	return append(plugKeys, extraKeys...), nil
}

func registerExtraPlugins(server *grpc.Server, extraPlugins plugin.PluginSet) ([]string, error) {
	var names []string
	for name, p := range extraPlugins {
		gp, ok := p.(plugin.GRPCPlugin)
		if !ok {
			log.DefaultLogger.Warn("Skipping extra plugin that does not implement GRPCPlugin", "plugin", name)
			continue
		}
		// No broker in standalone mode; plugins relying on it (e.g. Accept/Dial) will panic.
		if err := gp.GRPCServer(nil, server); err != nil {
			return nil, fmt.Errorf("register extra plugin %q: %w", name, err)
		}
		names = append(names, name)
	}
	return names, nil
}
