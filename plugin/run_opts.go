package plugin

import (
	"context"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"

	"google.golang.org/grpc"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
)

// RunOpts declares the handlers and background work started by Run.
// Only configured services are registered.
// Metrics are always collected from prometheus.DefaultGatherer.
type RunOpts struct {
	// Manifest declares the plugin identity and its owned API groups. Load it
	// from plugin.api.json with LoadPluginManifest or ReadPluginManifest, or construct it in Go.
	// Group permissions must be covered by the CAP policy before server readiness.
	Manifest sdkapp.PluginManifest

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

	// Runnables implement Manifest.Runnables, with exactly one implementation per target.
	// They are selected by launch options or GF_APP_TARGET and are canceled and joined on shutdown.
	// TODO: Allow each runnable to declare required permissions. Without a
	// per-runnable declaration, it inherits the global CAP token.
	Runnables []Runnable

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

	// InstanceDefaults supplies code defaults for every subsequent ManageInstances
	// registration. Registration options can specialize them for one resource.
	// Process settings override both.
	InstanceDefaults []InstanceOption

	// managedResources tracks resource types registered with ManageInstances.
	managedResources map[schema.GroupResource]struct{}
}

// Runnable is a named background task. Run must return when its context is canceled.
// With gRPC, a returned error is logged without stopping the server. With named
// targets, an error cancels the other runners and is returned by Run.
type Runnable interface {
	// Target names this task in sdkapp.PluginManifest.Runnables and selects it at launch.
	// Use 1-15 lowercase letters, digits or hyphens, starting and ending with
	// a letter or digit. The launch targets "all" and "none" are reserved.
	Target() string

	// Run the background task until its context is canceled. A returned error is logged.
	Run(context.Context) error

	// HealthCheck reports whether the runner is healthy. Called by /healthz
	// concurrently with Run; implementations must honor context cancellation.
	HealthCheck(context.Context) error
}
