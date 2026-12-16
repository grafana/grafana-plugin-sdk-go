package plugin

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/tracing"
)

// ServeOpts registers the capabilities of a plugin process. Only configured services are registered.
// Metrics are always collected from prometheus.DefaultGatherer.
type ServeOpts struct {
	// PluginID defaults to the ID compiled into the binary's build info.
	PluginID string

	// Manifest optionally adds API-group audiences to the plugin ID for authentication.
	// Signing keys and local-development authentication settings come from the environment.
	Manifest []app.Manifest

	// Tracing configuration
	Tracing tracing.Opts

	// The backend hooks
	Handlers Handlers

	// Targets selects runner names, "all", or "none". Defaults to GF_APP_TARGET, then all.
	Targets []string

	// Runners start with the server and are canceled and joined on shutdown.
	Runners []Runnable

	// Healthy adds a process liveness check for /healthz and resource-less CheckHealth calls.
	// Selected runners are also checked, even when Healthy is nil.
	Healthy func(context.Context) error

	// Ready checks readiness at /readyz in server mode. Nil means ready while serving.
	Ready func(context.Context) error
}

// Runnable is a named background task. Run must return when its context is canceled.
// A returned error is logged; it does not stop the plugin server.
type Runnable interface {
	// Allows selectively starting background tasks
	Target() string

	// Run the background task until its context is canceled. A returned error is logged.
	Run(context.Context) error

	// HealthCheck reports whether the runner is healthy. Called by /healthz
	// concurrently with Run; implementations must honor context cancellation.
	HealthCheck(context.Context) error
}
