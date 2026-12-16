package plugin

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/tracing"
	"github.com/grafana/grafana-plugin-sdk-go/v3/service"
)

// ServeOpts registers the capabilities of a plugin process. Omitted services return Unimplemented.
// Metrics are always collected from prometheus.DefaultGatherer.
type ServeOpts struct {
	// PluginID defaults to the ID compiled into the binary's build info.
	PluginID string

	// Authentication optionally overrides authentication settings.
	// Nil uses the environment and plugin ID. Set Audiences for additional API groups.
	Authentication *auth.Settings

	// Tracing configuration
	Tracing tracing.Opts

	// The backend hooks
	Handlers Handlers

	// Targets selects runner names, "all", or "none". Defaults to GF_APP_TARGET, then all.
	Targets []string

	// Runners start with the server and are canceled and joined on shutdown.
	Runners []Runnable

	// Healthy checks process liveness at /healthz in server mode. Nil means healthy.
	Healthy func(context.Context) error

	// Ready checks readiness at /readyz in server mode. Nil means ready while serving.
	Ready func(context.Context) error
}

// Handlers groups the services registered by a plugin.
type Handlers = service.Handlers

// Runnable is a named background task. Run must return when its context is canceled.
// A returned error is logged; it does not stop the plugin server.
type Runnable interface {
	// Allows selectively starting background tasks
	Target() string

	// Run the background task until its context is canceled. A returned error is logged.
	Run(context.Context) error
}
