package plugin

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"k8s.io/apimachinery/pkg/util/validation"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/buildinfo"
	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/grpcplugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	appconfig "github.com/grafana/grafana-plugin-sdk-go/v3/pluginconfig"
)

// StandardConfig is the Configure argument for plugins that use only shared SDK
// settings. Run applies those settings automatically before calling Configure.
type StandardConfig struct{}

// ConfigureDefaults constructs a plugin for in-process use without starting it.
// It validates T using only field defaults and skips configure if validation fails.
// On success the caller owns RunOpts.Close. On failure ConfigureDefaults calls
// Close if configure returned one.
func ConfigureDefaults[T any](configure func(T) (RunOpts, error)) (RunOpts, error) {
	if configure == nil {
		return RunOpts{}, errors.New("plugin configuration function is required")
	}
	cfg, err := appconfig.Defaults[T]()
	if err != nil {
		return RunOpts{}, err
	}
	return construct(configure, cfg)
}

// Run loads and validates T, calls configure and starts the configured plugin.
// Pass the function directly, as in plugin.Run(Configure). Its parameter type
// selects the application fields. Generated configs also select plugin-specific
// overrides for [app] and its subsections using ConfigPluginID.
// T is a struct with exported fields, or StandardConfig. Field names use snake_case.
// Use tags config:"name", default:"value" and required:"true" to customize them.
// Run calls Validate() error on *T when implemented. Configuration errors and
// --config-check or --config-defaults skip construction.
// WithTargets overrides plugin.target and GF_APP_TARGET.
// Version and build-info requests return without calling configure. Otherwise,
// configure is called once, before tracing and serving are initialized.
// Run owns the returned RunOpts.Close, including when configure returns an error.
// On failure, configure may return Close to release partial resources, or clean
// them up itself and return an empty RunOpts.
func Run[T any](configure func(T) (RunOpts, error), options ...LaunchOption) error {
	if infoModeEnabled() {
		return runInfoMode()
	}
	if configure == nil {
		return errors.New("plugin configuration function is required")
	}
	if defaultsMode() {
		return pluginconfig.Defaults[T](os.Stdout)
	}
	// The manifest is constructed later. SDK builds also embed the ID for
	// plugins with hand-written settings or StandardConfig.
	info, _ := buildinfo.GetBuildInfo()
	app, common, err := pluginconfig.Load[T](pluginconfig.Sources{
		PluginID: info.PluginID, File: configFile(), Args: flag.Args(),
	})
	if err != nil || checkMode() {
		return err
	}
	release, err := settings.Install(common)
	if err != nil {
		return err
	}
	defer release()
	config, err := construct(configure, app)
	if err != nil {
		return err
	}
	return config.Run(options...)
}

func construct[T any](configure func(T) (RunOpts, error), app T) (RunOpts, error) {
	config, err := configure(app)
	if err != nil {
		if config.Close != nil {
			err = errors.Join(err, config.Close())
		}
		return RunOpts{}, err
	}
	return config, nil
}

// Run starts the configured handlers and runners. It uses
// go-plugin when Grafana starts the process, server mode when plugin.server_address
// (GF_PLUGIN_SERVER_ADDRESS) is set, and standalone mode for debugging. The manifest is validated before startup.
// It uses the settings installed by Run for tracing, profiling and authentication.
// Calling RunOpts.Run directly skips configuration loading and uses the environment.
// The default target, all, starts the declared server and runners. Named targets run only those
// runners, without a gRPC server. The none target serves handlers without runners.
// Run owns Close and calls it on every return, including info mode
// and startup failures, after serving and runners stop and before tracing shuts down.
func (config RunOpts) Run(options ...LaunchOption) (err error) {
	var shutdown func()
	defer func() {
		if shutdown != nil {
			defer shutdown()
		}
		if config.Close != nil {
			err = errors.Join(err, config.Close())
		}
	}()
	if infoModeEnabled() {
		return runInfoMode()
	}
	if err := config.Manifest.Validate(); err != nil {
		return fmt.Errorf("plugin manifest: %w", err)
	}
	warnRegistration(config.Manifest.APIs)

	launch := launchOptions{}
	for _, option := range options {
		if option == nil {
			return errors.New("launch option cannot be nil")
		}
		option(&launch)
	}
	targets := launch.targets
	if !launch.targetsSet {
		targets = parseTargets(settings.Get(settings.AppTarget))
	}
	runners, err := selectRunners(config.Runnables, targets)
	if err != nil {
		return err
	}
	if err := config.validateManifestImplementations(); err != nil {
		return err
	}
	if !config.Manifest.Server && len(targets) == 1 && targets[0] == TargetNone {
		return errors.New("target none requires manifest.server to be true")
	}
	serve.SetupPluginEnvironment(config.Manifest.ID)
	shutdown, err = setupTracer(config.Manifest.ID)
	if err != nil {
		return fmt.Errorf("setup tracer: %w", err)
	}
	if !config.Manifest.Server || (len(targets) > 0 && targets[0] != TargetAll && targets[0] != TargetNone) {
		return run(func(ctx context.Context) error { return runRunners(ctx, runners) })
	}
	authSettings := auth.Settings{Audiences: manifestGroups(config.Manifest.APIs)}
	authentication, err := authSettings.Resolve(config.Manifest.ID)
	if err != nil {
		return err
	}
	healthy := func(ctx context.Context) error {
		var err error
		if config.Healthy != nil {
			err = config.Healthy(ctx)
		}
		return errors.Join(err, checkRunners(ctx, runners))
	}
	var checkHealth func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error)
	if config.Handlers.CheckHealth != nil {
		checkHealth = config.Handlers.CheckHealth.CheckHealth
	}
	services := grpcplugin.NewPluginSet(
		config.Handlers.Admission, config.Handlers.Conversion, config.Handlers.CallRoute, config.Handlers.QueryChunkedData,
		grpcplugin.NewHealthHandler(checkHealth, healthy), grpcplugin.NewMetricsHandler(), authentication, config.Manifest.ID,
	)
	serverMode := settings.Get(settings.ServerAddress) != ""
	if config.RegisterGRPCServices != nil {
		extra := authentication
		extra.RequireAccessToken = extra.RequireAccessToken || serverMode
		services[servicesPluginKey] = &servicesPlugin{register: func(server *grpc.Server) error {
			return config.RegisterGRPCServices(server, extra)
		}}
	}
	ready := config.Ready
	if serverMode {
		ready = serverReadiness(config.Manifest, ready)
	}
	return manage(serve.Options{
		PluginID: config.Manifest.ID, Plugins: services, Authentication: authentication,
		Healthy: healthy, Ready: ready,
		Start: func(ctx context.Context) func() { return startRunners(ctx, runners) },
	})
}

// servicesPluginKey names RunOpts.RegisterGRPCServices among the services Run registers.
const servicesPluginKey = "services"

// servicesPlugin registers RunOpts.RegisterGRPCServices on the plugin's gRPC server.
type servicesPlugin struct {
	goplugin.NetRPCUnsupportedPlugin
	register func(*grpc.Server) error
}

func (p *servicesPlugin) GRPCServer(_ *goplugin.GRPCBroker, server *grpc.Server) error {
	return p.register(server)
}

func (*servicesPlugin) GRPCClient(context.Context, *goplugin.GRPCBroker, *grpc.ClientConn) (any, error) {
	return nil, errors.New("plugin services have no client")
}

var manage = serve.Manage
var run = serve.Run
var setupTracer = serve.SetupTracer

const (
	// TargetAll starts the declared gRPC server and every registered runner.
	TargetAll = "all"
	// TargetNone starts the gRPC server without runners.
	TargetNone = "none"
)

func selectRunners(runners []Runnable, targets []string) ([]Runnable, error) {
	named := make(map[string]Runnable, len(runners))
	for _, runner := range runners {
		if runner == nil {
			return nil, errors.New("runner cannot be nil")
		}
		name := runner.Target()
		if !validRunnerName(name) {
			return nil, fmt.Errorf("invalid runner name %q: use 1-15 lowercase letters, digits or hyphens, starting and ending with a letter or digit; all and none are reserved", name)
		}
		if _, exists := named[name]; exists {
			return nil, fmt.Errorf("duplicate runner name %q", name)
		}
		named[name] = runner
	}
	if len(targets) == 0 {
		return runners, nil
	}
	for _, target := range targets {
		if (target == TargetAll || target == TargetNone) && len(targets) != 1 {
			return nil, fmt.Errorf("target %q cannot be combined with other targets", target)
		}
	}
	if targets[0] == TargetAll {
		return runners, nil
	}
	if targets[0] == TargetNone {
		return nil, nil
	}
	var selected []Runnable
	var seen []string
	for _, target := range targets {
		runner, ok := named[target]
		if !ok {
			return nil, fmt.Errorf("unknown runner target %q", target)
		}
		if !slices.Contains(seen, target) {
			selected = append(selected, runner)
			seen = append(seen, target)
		}
	}
	return selected, nil
}

func parseTargets(value string) []string {
	var targets []string
	for name := range strings.SplitSeq(value, ",") {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(targets, name) {
			targets = append(targets, name)
		}
	}
	return targets
}

func startRunners(parent context.Context, runners []Runnable) func() {
	ctx, cancel := context.WithCancel(parent)
	var wait sync.WaitGroup
	for _, runner := range runners {
		wait.Go(func() {
			if err := runner.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				logging.DefaultLogger.Error("Runner stopped", "runner", runner.Target(), "error", err)
			}
		})
	}
	return func() { cancel(); wait.Wait() }
}

// runRunners waits for completion, canceling the remaining runners on failure.
func runRunners(parent context.Context, runners []Runnable) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var wait sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	for _, runner := range runners {
		wait.Go(func() {
			if err := runner.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				mu.Lock()
				errs = append(errs, fmt.Errorf("runner %q: %w", runner.Target(), err))
				mu.Unlock()
				cancel()
			}
		})
	}
	wait.Wait()
	return errors.Join(errs...)
}

// checkRunners checks every selected runner and preserves each failure's target.
func checkRunners(ctx context.Context, runners []Runnable) error {
	var errs []error
	for _, runner := range runners {
		if err := runner.HealthCheck(ctx); err != nil {
			errs = append(errs, fmt.Errorf("runner %q: %w", runner.Target(), err))
		}
	}
	return errors.Join(errs...)
}

// manifestGroups returns the API groups served by the supplied manifests.
// Dependencies and outgoing token audiences do not describe services this plugin serves.
func manifestGroups(manifests []sdkmanifest.GroupDefinition) []string {
	var groups []string
	for _, manifest := range manifests {
		group := manifest.Group
		if group != "" && !slices.Contains(groups, group) {
			groups = append(groups, group)
		}
	}
	return groups
}

// warnRegistration logs a warning for each API group that Grafana's API server cannot register.
// It does not stop the plugin from starting.
func warnRegistration(apis []sdkmanifest.GroupDefinition) {
	for i := range apis {
		if err := apis[i].CheckRegistration(); err != nil {
			logging.DefaultLogger.Warn("Grafana cannot register this API group", "group", apis[i].Group, "error", err)
		}
	}
}

// validateManifestImplementations checks the entire configuration, regardless of
// which targets this process selects, so the manifest describes the same plugin.
func (config RunOpts) validateManifestImplementations() error {
	h := config.Handlers
	if !config.Manifest.Server && (h.Admission != nil || h.Conversion != nil || h.CallRoute != nil || h.QueryChunkedData != nil || h.CheckHealth != nil || config.RegisterGRPCServices != nil) {
		return errors.New("manifest.server must be true when handlers or additional gRPC services are configured")
	}
	names := make(map[string]bool, len(config.Manifest.Runnables))
	for _, task := range config.Manifest.Runnables {
		names[task.Target] = false
	}
	for _, runner := range config.Runnables {
		// selectRunners has already checked nil, duplicate and invalid runners.
		name := runner.Target()
		if _, exists := names[name]; !exists {
			return fmt.Errorf("runner %q is not declared in manifest.runnable", name)
		}
		names[name] = true
	}
	for _, task := range config.Manifest.Runnables {
		if !names[task.Target] {
			return fmt.Errorf("manifest runnable %q has no implementation", task.Target)
		}
	}
	return nil
}

func validRunnerName(name string) bool {
	return len(name) < 16 && len(validation.IsDNS1123Label(name)) == 0 && name != TargetAll && name != TargetNone
}
