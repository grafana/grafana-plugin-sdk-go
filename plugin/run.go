package plugin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/buildinfo"
	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/grpcplugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

// Run constructs the plugin configuration and starts it with RunOpts.Run.
// Version and build-info requests return without calling configure. Otherwise,
// configure is called once, before tracing and serving are initialized.
// Run owns the returned RunOpts.Close, including when configure returns an error.
// On failure, configure may return Close to release partial resources, or clean
// them up itself and return an empty RunOpts.
func Run(configure func() (RunOpts, error)) error {
	if infoModeEnabled() {
		return runInfoMode()
	}
	if configure == nil {
		return errors.New("plugin configuration function is required")
	}
	config, err := configure()
	if err != nil {
		if config.Close != nil {
			err = errors.Join(err, config.Close())
		}
		return err
	}
	return config.Run()
}

// Run starts the configured handlers and runners. It uses
// go-plugin when Grafana starts the process, server mode when GF_PLUGIN_SERVER_ADDRESS
// is set, and standalone mode for debugging. No manifest or application container is required.
// It configures tracing, profiling, authentication and request metrics from the environment.
// The default target, all, starts handlers and runners. Named targets run only those
// runners, without a gRPC server. The none target serves handlers without runners.
// Run owns Close and calls it on every return, including info mode
// and startup failures, after serving and runners stop and before tracing shuts down.
func (config RunOpts) Run() (err error) {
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
	if config.PluginID == "" {
		if info, err := buildinfo.GetBuildInfo(); err == nil {
			config.PluginID = info.PluginID
		}
	}
	targets := config.Targets
	if len(targets) == 0 {
		targets = parseTargets(env.Get(env.AppTarget))
	}
	runners, err := selectRunners(config.Runners, targets)
	if err != nil {
		return err
	}
	serve.SetupPluginEnvironment(config.PluginID)
	shutdown, err = setupTracer(config.PluginID)
	if err != nil {
		return fmt.Errorf("setup tracer: %w", err)
	}
	if len(targets) > 0 && targets[0] != TargetAll && targets[0] != TargetNone {
		return run(func(ctx context.Context) error { return runRunners(ctx, runners) })
	}
	settings := auth.Settings{Audiences: manifestGroups(config.Manifests)}
	authentication, err := settings.Resolve(config.PluginID)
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
		grpcplugin.NewHealthHandler(checkHealth, healthy), grpcplugin.NewMetricsHandler(), authentication, config.PluginID,
	)
	serverMode := env.Get(env.ServerAddress) != ""
	if config.RegisterGRPCServices != nil {
		extra := authentication
		extra.RequireAccessToken = extra.RequireAccessToken || serverMode
		services[servicesPluginKey] = &servicesPlugin{register: func(server *grpc.Server) error {
			return config.RegisterGRPCServices(server, extra)
		}}
	}
	ready := config.Ready
	if serverMode {
		ready = serverReadiness(config.Manifests, ready)
	}
	return manage(serve.Options{
		PluginID: config.PluginID, Plugins: services, Authentication: authentication,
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
	// TargetAll starts the gRPC server and every registered runner.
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
		if name == "" || strings.ContainsAny(name, ", \t\r\n") || name == TargetAll || name == TargetNone {
			return nil, fmt.Errorf("invalid runner name %q", name)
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
func manifestGroups(manifests []app.Manifest) []string {
	var groups []string
	for _, manifest := range manifests {
		if manifest.ManifestData == nil {
			continue
		}
		group := manifest.ManifestData.Group
		if group != "" && !slices.Contains(groups, group) {
			groups = append(groups, group)
		}
	}
	return groups
}
