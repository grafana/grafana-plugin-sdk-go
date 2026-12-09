package app

import (
	"fmt"
	"log"
	"os"

	"github.com/hashicorp/go-plugin"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/tracing"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/automanagement"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/buildinfo"
)

// ManageOpts can modify Manage behavior.
type ManageOpts struct {
	// GRPCSettings settings for gPRC.
	GRPCSettings backend.GRPCSettings

	// TracingOpts contains settings for tracing setup.
	TracingOpts tracing.Opts

	// Attach custom plugins plugins to the gRPC server.
	ExtraPlugins plugin.PluginSet

	// Licensing, if set, is applied to the serve options before the plugin is served.
	// Use marketplace.Licensing from the experimental/marketplace package for marketplace plugins.
	// This is EXPERIMENTAL and is subject to change.
	Licensing backend.ServeOptsDecorator

	// HandlerMiddlewares wrap the app's handlers. They run after the SDK's
	// default middlewares and token check, so they see the caller's AuthInfo.
	HandlerMiddlewares []backend.HandlerMiddleware

	// Authentication configures how access tokens are checked. The zero value
	// uses the environment (see auth.Settings.Resolve).
	Authentication auth.Settings
}

// Manage starts serving the app over gPRC with automatic instance management.
// pluginID should match the one from plugin.json.
func Manage(pluginID string, instanceFactory InstanceFactoryFunc, opts ManageOpts) error {
	// If we are running in build info mode, run that and exit
	if buildinfo.InfoModeEnabled() {
		if err := buildinfo.RunInfoMode(); err != nil {
			log.Fatalln(err)
			return err
		}
		os.Exit(0)
		return nil
	}

	backend.SetupPluginEnvironment(pluginID)
	if err := backend.SetupTracer(pluginID, opts.TracingOpts); err != nil {
		return fmt.Errorf("setup tracer: %w", err)
	}
	handler := automanagement.NewManager(NewInstanceManager(instanceFactory))
	serveOpts := backend.ServeOpts{
		CheckHealthHandler:      handler,
		CallResourceHandler:     handler,
		QueryDataHandler:        handler,
		QueryChunkedDataHandler: handler,
		StreamHandler:           handler,
		GRPCSettings:            opts.GRPCSettings,
		ExtraPlugins:            opts.ExtraPlugins,
		HandlerMiddlewares:      opts.HandlerMiddlewares,
		Authentication:          opts.Authentication,
	}
	if opts.Licensing != nil {
		var err error
		if serveOpts, err = opts.Licensing(pluginID, serveOpts); err != nil {
			return fmt.Errorf("licensing: %w", err)
		}
	}
	return backend.Manage(pluginID, serveOpts)
}
