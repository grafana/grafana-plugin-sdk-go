package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/grafana/authlib/authn"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/tracing"
	"github.com/grafana/grafana-plugin-sdk-go/v3/build/buildinfo"
	internalbuildinfo "github.com/grafana/grafana-plugin-sdk-go/v3/internal/buildinfo"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/appadapter"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// Run serves an App to Grafana over the grafana.plugin.v3 services (admission,
// conversion, routes and diagnostics), and runs its background work. It blocks
// until the plugin is stopped. Health checks run the App's HealthChecks and, if
// the App implements it, appadapter.CheckHealthHandler; metrics come from the default
// Prometheus registry and the App's PrometheusCollectors.
//
// Run serves no plugin protocol v2 services. Grafana versions that only call
// diagnostics over protocol v2 report the health check as not implemented.
//
// Run serves the plugin as a process Grafana starts (go-plugin), in server mode
// when GF_PLUGIN_SERVER_ADDRESS is set, or standalone when debugging. It also
// sets up profiling and tracing from the environment.
//
// Requests are authenticated with the authenticator from WithAuthenticator or,
// without one, from GF_JWKS_URL or GF_JWKS. Tokens must have the plugin ID or the
// manifest's API group as an audience. If neither is available, every request is
// rejected, unless authentication is skipped for local development with
// WithInsecureSkipAuthentication or GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION=true,
// which Grafana sets from insecure_skip_authentication = true in the plugin's
// [plugin.<id>] settings. When the host sets any of them, no options are needed:
//
//	func main() {
//		if err := plugin.Run(myapp.Provider()); err != nil {
//			logging.DefaultLogger.Error(err.Error())
//			os.Exit(1)
//		}
//	}
//
// The App gets clients for Grafana's API server as app.Config.ClientGenerator. Run builds them
// from the environment with NewAPIClient and BuildClientGenerator, or uses the ones from
// WithClientGenerator. Without either, the App's runner is not started, since its runnables
// have no API server to talk to:
//
//	err = plugin.Run(myapp.Provider(), plugin.WithClientGenerator(clients))
//
// The clients have no watch: Run starts no informers, and serves no Kubernetes webhooks.
// Change events are meant to reach apps through a resourcebus client, which does not exist yet.
//
// An App that implements app.NamedRunnerProvider (simple.App does, see
// simple.App.AddNamedRunnable) can run just some of its named runnables, for
// example to split its background work across deployments. Select them with WithTarget or GF_APP_TARGET, as a
// comma-separated list of names. The default, "all", runs the whole App runner,
// and "none" runs no runnables. The plugin server always runs. For example, to
// split an App across two deployments:
//
//	GF_APP_TARGET=none ./my-plugin     # serves the API only
//	GF_APP_TARGET=my-task ./my-plugin  # also runs the "my-task" runnable
//
// The names are the ones the App registered, for example with
// AddNamedRunnable("my-task", runnable), and several names can be selected with
// GF_APP_TARGET=my-task,other-task.
func Run(provider app.Provider, opts ...RunOption) error {
	var cfg runConfig
	for _, o := range opts {
		o(&cfg)
	}

	if internalbuildinfo.InfoModeEnabled() {
		if err := internalbuildinfo.RunInfoMode(); err != nil {
			return err
		}
		os.Exit(0)
	}

	if provider == nil {
		return errors.New("provider cannot be nil")
	}
	manifestData := provider.Manifest().ManifestData
	if manifestData == nil {
		return errors.New("embedded manifest required")
	}

	// If the pluginID was not given, use the plugin.json ID that the plugin SDK
	// build compiles in, or else the manifest's app name. The authenticator
	// accepts it as a token audience, and Grafana sets that to the plugin.json ID.
	if cfg.pluginID == "" {
		if info, err := buildinfo.GetBuildInfo(); err == nil && info.PluginID != "" {
			cfg.pluginID = info.PluginID
		} else {
			cfg.pluginID = manifestData.AppName
		}
	}

	if len(cfg.targets) == 0 {
		cfg.targets = parseTargets(os.Getenv(EnvVarTarget))
	}
	runnerTargets, err := resolveTargets(cfg.targets)
	if err != nil {
		return err
	}

	if err := cfg.resolveAuthentication(manifestData); err != nil {
		return err
	}

	if cfg.clientGenerator == nil {
		apiClient, err := NewAPIClient(*manifestData, APIClientOptions{})
		if err != nil {
			logging.DefaultLogger.Warn("no api access", "error", err)
		} else {
			cfg.clientGenerator = BuildClientGenerator(apiClient)
		}
	}

	appConfig := app.Config{
		ClientGenerator: cfg.clientGenerator,
		ManifestData:    *manifestData,
		SpecificConfig:  provider.SpecificConfig(),
	}
	a, err := provider.NewApp(appConfig)
	if err != nil {
		return err
	}

	runner, err := selectRunner(a, runnerTargets)
	if err != nil {
		return err
	}

	stopRunner := startRunner(runner, &cfg)
	defer stopRunner()

	serve.SetupPluginEnvironment(cfg.pluginID)
	if err := serve.SetupTracer(cfg.pluginID, cfg.tracingOpts); err != nil {
		return fmt.Errorf("setup tracer: %w", err)
	}
	return manage(cfg.serveOptions(a))
}

const (
	// TargetAll is the target which runs all of the App's runnables. It is the default.
	TargetAll = "all"
	// TargetNone is the target which runs none of the App's runnables.
	TargetNone = "none"
)

// resolveTargets validates targets and returns the named runnable targets: nil for the App's
// whole Runner(), and empty for no runnables. TargetAll and TargetNone cannot be combined with other targets.
func resolveTargets(targets []string) ([]string, error) {
	for _, t := range targets {
		if (t == TargetAll || t == TargetNone) && len(targets) > 1 {
			return nil, fmt.Errorf("target %q cannot be combined with other targets", t)
		}
	}
	switch {
	case len(targets) == 0, targets[0] == TargetAll:
		return nil, nil
	case targets[0] == TargetNone:
		return []string{}, nil
	}
	return targets, nil
}

// selectRunner returns the Runnable for the named runnable targets from resolveTargets: the App's
// whole Runner() for nil, nil for none, or else the named runnables from app.NamedRunnerProvider.
func selectRunner(a app.App, targets []string) (app.Runnable, error) {
	if targets == nil {
		return a.Runner(), nil
	}
	if len(targets) == 0 {
		return nil, nil
	}
	provider, ok := a.(app.NamedRunnerProvider)
	if !ok {
		return nil, fmt.Errorf("targets %v requested, but the app does not provide named runners", targets)
	}
	named := provider.NamedRunners()
	multi := app.NewMultiRunner()
	for _, t := range targets {
		r, ok := named[t]
		if !ok {
			names := make([]string, 0, len(named))
			for n := range named {
				names = append(names, n)
			}
			slices.Sort(names)
			return nil, fmt.Errorf("unknown target %q: must be %q, %q, or one or more of [%s]", t, TargetAll, TargetNone, strings.Join(names, ", "))
		}
		multi.AddRunnable(r)
	}
	return multi, nil
}

// parseTargets splits a comma-separated target list, dropping blanks and duplicates.
func parseTargets(v string) []string {
	var out []string
	seen := map[string]bool{}
	for t := range strings.SplitSeq(v, ",") {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

// startRunner starts any background operations that the App requires in the background, if it can
// reach the API server. Without API access, they would only fail repeatedly.
// The returned func stops the runner and waits for it to exit.
func startRunner(runner app.Runnable, cfg *runConfig) (stop func()) {
	if runner == nil {
		return func() {}
	}
	if cfg.clientGenerator == nil {
		logging.DefaultLogger.Info("not starting the app runner: no api access", "pluginId", cfg.pluginID)
		return func() {}
	}
	var wait sync.WaitGroup
	ctx, cancel := context.WithCancel(context.Background())
	wait.Go(func() {
		err := runner.Run(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			logging.DefaultLogger.Error(err.Error())
		}
	})
	return func() {
		cancel()
		wait.Wait()
	}
}

// ErrNoSigningKeys is returned when neither auth.EnvVarGrafanaJWKSURL nor
// auth.EnvVarGrafanaJWKS is set; Run then starts without an authenticator.
var ErrNoSigningKeys = auth.ErrNoSigningKeys

// resolveAuthentication resolves how requests are authenticated: with the
// authenticator from WithAuthenticator or, without one, from GF_JWKS_URL or
// GF_JWKS, accepting the plugin ID and the manifest's API group as audiences.
// The plugin SDK serves the plugin with it, and logs a warning when requests
// cannot be verified.
func (cfg *runConfig) resolveAuthentication(manifestData *app.ManifestData) error {
	settings, err := auth.Settings{
		Authenticator:              cfg.authenticator,
		Audiences:                  []string{manifestData.Group},
		InsecureSkipAuthentication: cfg.insecureSkipAuthentication,
	}.Resolve(cfg.pluginID)
	if err != nil {
		return err
	}
	cfg.authentication = settings
	return nil
}

// manage is serve.Manage, indirected so that tests can run Run without a plugin host.
var manage = serve.Manage

// WithClientGenerator sets the clients the App uses to call the API server, passed to it as
// app.Config.ClientGenerator. If not provided, Run builds them with NewAPIClient and
// BuildClientGenerator, and without either, the App's runner is not started.
func WithClientGenerator(clients resource.ClientGenerator) RunOption {
	return func(cfg *runConfig) {
		cfg.clientGenerator = clients
	}
}

// WithTarget selects which of the App's named runnables (see app.NamedRunnerProvider) Run starts,
// instead of the whole App runner. "all" (the default) selects everything and "none" selects nothing,
// and neither can be combined with other names. The plugin server, including the API, always runs.
// Without WithTarget, the targets are read from the comma-separated GF_APP_TARGET.
// Run returns an error if a target does not exist.
func WithTarget(targets ...string) RunOption {
	return func(cfg *runConfig) {
		cfg.targets = targets
	}
}

// WithPluginID overrides the plugin ID, which otherwise defaults to the App's manifest AppName.
func WithPluginID(pluginID string) RunOption {
	return func(cfg *runConfig) {
		cfg.pluginID = pluginID
	}
}

// WithTracingOpts sets the options for the tracer that Run sets up from the environment.
func WithTracingOpts(opts tracing.Opts) RunOption {
	return func(cfg *runConfig) {
		cfg.tracingOpts = opts
	}
}

// WithAuthenticator sets the authenticator that verifies the access token of
// each plugin protocol v3 request (see auth.Settings.Authenticator in
// the plugin SDK), instead of building one from GF_JWKS_URL or GF_JWKS.
func WithAuthenticator(authenticator authn.Authenticator) RunOption {
	return func(cfg *runConfig) {
		cfg.authenticator = authenticator
	}
}

// WithInsecureSkipAuthentication serves plugin protocol v3 requests without
// verifying them when no authenticator is set or configured by
// GF_JWKS_URL or GF_JWKS. A request's access token is parsed without
// checking its signature, so handlers get the identity it claims; requests
// without one have no identity, and their outbound requests act as the plugin
// (see grpcplugin.ServeOpts.InsecureSkipAuthentication). Use it only for local development.
func WithInsecureSkipAuthentication() RunOption {
	return func(cfg *runConfig) {
		cfg.insecureSkipAuthentication = true
	}
}

type RunOption func(cfg *runConfig)

type runConfig struct {
	clientGenerator            resource.ClientGenerator
	pluginID                   string
	tracingOpts                tracing.Opts
	authenticator              authn.Authenticator
	insecureSkipAuthentication bool
	// authentication is resolved from authenticator, insecureSkipAuthentication
	// and the environment (see resolveAuthentication).
	authentication auth.Settings
	targets        []string
}

// serveOptions returns the options that serve a's grafana.plugin.v3 services, with
// the resolved authentication.
func (cfg *runConfig) serveOptions(a app.App) serve.Options {
	opts := appadapter.ServeOpts(a)
	opts.Authenticator = cfg.authentication.Authenticator
	opts.PluginID = cfg.pluginID
	opts.InsecureSkipAuthentication = cfg.authentication.InsecureSkipAuthentication
	return serve.Options{
		PluginID:       cfg.pluginID,
		Plugins:        opts.PluginSet(),
		Authentication: cfg.authentication,
	}
}
