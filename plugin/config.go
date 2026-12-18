package plugin

import (
	"context"

	"google.golang.org/grpc"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
)

// RunOpts declares the handlers and background work started by Run.
// Only configured services are registered.
// Metrics are always collected from prometheus.DefaultGatherer.
type RunOpts struct {
	// PluginID defaults to the ID compiled into the binary's build info.
	PluginID string

	// Manifests adds API-group audiences to the plugin ID for authentication.
	// In server mode, its extra permissions must be covered by the CAP policy before readiness.
	// Signing keys and local-development authentication settings come from the environment.
	Manifests []app.Manifest

	// The backend hooks
	Handlers Handlers

	// RegisterGRPCServices registers more gRPC services on the plugin's server, next to the
	// grafana.plugin.v3 services, in every serve mode. authentication is the setting
	// Run resolved from the environment; in server mode it requires an access token.
	// The server traces, measures and recovers every call, but checks access tokens only on
	// grafana.plugin.v3 calls, so these services check their own. Named targets serve no
	// gRPC and do not call RegisterGRPCServices.
	//
	// Deprecated: RegisterGRPCServices exists only so grafana-app-sdk's plugin.WithAppFunc can
	// serve plugin SDK v0's services while app-sdk plugins move to v3. It will be removed.
	// Serve v3 handlers in Handlers instead.
	RegisterGRPCServices func(server *grpc.Server, authentication auth.Settings) error

	// Targets defaults to GF_APP_TARGET, then "all" (gRPC and all runners).
	// Named targets run only those runners. "none" runs only gRPC.
	Targets []string

	// Runners are selected by Targets and are canceled and joined on shutdown.
	Runners []Runnable

	// Healthy adds a process liveness check for /healthz and resource-less CheckHealth calls.
	// Selected runners are also checked, even when Healthy is nil.
	Healthy func(context.Context) error

	// Ready adds a readiness check in server mode, alongside manifest CAP permissions.
	// The result is reported by /readyz and grpc.health.v1. Nil adds no extra check.
	// Checks are polled and must honor their context's cancellation and deadline.
	Ready func(context.Context) error

	// Close releases shared dependencies after handlers and runners stop.
	// Set custom cleanup before calling ManageInstances so it is preserved.
	// Run calls it once on every exit, including startup failures, and joins its
	// error with the run error. Nil means no cleanup is needed.
	Close func() error

	// managedResources tracks resource types registered with ManageInstances.
	managedResources map[schema.GroupResource]struct{}
}

// Runnable is a named background task. Run must return when its context is canceled.
// With gRPC, a returned error is logged without stopping the server. With named
// targets, an error cancels the other runners and is returned by Run.
type Runnable interface {
	// Allows selectively starting background tasks
	Target() string

	// Run the background task until its context is canceled. A returned error is logged.
	Run(context.Context) error

	// HealthCheck reports whether the runner is healthy. Called by /healthz
	// concurrently with Run; implementations must honor context cancellation.
	HealthCheck(context.Context) error
}
