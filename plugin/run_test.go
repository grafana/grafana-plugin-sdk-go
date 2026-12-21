package plugin

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/buildinfo"
	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	internalserve "github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

type testRunner struct {
	name string
	run  func(context.Context) error
}

func (r testRunner) HealthCheck(context.Context) error { return nil }

func (r testRunner) Target() string                { return r.name }
func (r testRunner) Run(ctx context.Context) error { return r.run(ctx) }

func TestRunDirectHandlers(t *testing.T) {
	t.Setenv(string(env.InsecureSkipAuthentication), "true")
	t.Setenv(string(env.JWKS), "")
	t.Setenv(string(env.JWKSURL), "")
	old := manage
	t.Cleanup(func() { manage = old })
	started, stopped := make(chan struct{}), make(chan struct{})
	runner := testRunner{"worker", func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}}
	want := errors.New("server stopped")
	manage = func(opts internalserve.Options) error {
		require.Equal(t, "example-app", opts.PluginID)
		require.Equal(t, []string{"example-app", "example.ext.grafana.app"}, opts.Authentication.Audiences)
		require.True(t, opts.Authentication.InsecureSkipAuthentication)
		server := grpc.NewServer()
		defer server.Stop()
		names, err := internalserve.RegisterPlugins(server, opts.Plugins)
		require.NoError(t, err)
		require.Equal(t, []string{"v3-health", "v3-metrics"}, names)
		stop := opts.Start(t.Context())
		defer stop()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("runner did not start without an API client")
		}
		return want
	}
	err := RunOpts{
		Manifest:  sdkmanifest.PluginManifest{ID: "example-app", Server: true, Runnables: []sdkmanifest.Runnable{{Target: "worker"}}, APIs: []sdkmanifest.GroupDefinition{settingsAPI("example-app"), {Group: "example.ext.grafana.app"}}},
		Runnables: []Runnable{runner},
	}.Run()

	require.ErrorIs(t, err, want)
	select {
	case <-stopped:
	default:
		t.Fatal("runner was not joined")
	}
}

func TestRunRegisterServices(t *testing.T) {
	for _, tc := range []struct {
		name          string
		serverAddress string
		requireToken  bool
	}{
		{name: "subprocess"},
		{name: "server mode", serverAddress: "127.0.0.1:0", requireToken: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(string(env.InsecureSkipAuthentication), "true")
			t.Setenv(string(env.JWKS), "")
			t.Setenv(string(env.JWKSURL), "")
			t.Setenv(string(env.ServerAddress), tc.serverAddress)
			old := manage
			t.Cleanup(func() { manage = old })

			var got auth.Settings
			want := errors.New("server stopped")
			manage = func(opts internalserve.Options) error {
				require.False(t, opts.Authentication.RequireAccessToken, "Run leaves server mode's token requirement to serve")
				server := grpc.NewServer()
				defer server.Stop()
				names, err := internalserve.RegisterPlugins(server, opts.Plugins)
				require.NoError(t, err)
				require.Equal(t, []string{"services", "v3-health", "v3-metrics"}, names)
				require.Contains(t, server.GetServiceInfo(), healthpb.Health_ServiceDesc.ServiceName)
				return want
			}
			err := RunOpts{
				Manifest: sdkmanifest.PluginManifest{ID: "example-app", Server: true, APIs: []sdkmanifest.GroupDefinition{settingsAPI("example-app"), {Group: "example.ext.grafana.app"}}},
				RegisterGRPCServices: func(server *grpc.Server, authentication auth.Settings) error {
					got = authentication
					healthpb.RegisterHealthServer(server, health.NewServer())
					return nil
				},
			}.Run()

			require.ErrorIs(t, err, want)
			require.Equal(t, []string{"example-app", "example.ext.grafana.app"}, got.Audiences)
			require.True(t, got.InsecureSkipAuthentication)
			require.Equal(t, tc.requireToken, got.RequireAccessToken)
		})
	}
}

func TestRunRegisterServicesError(t *testing.T) {
	t.Setenv(string(env.InsecureSkipAuthentication), "true")
	t.Setenv(string(env.JWKS), "")
	t.Setenv(string(env.JWKSURL), "")
	old := manage
	t.Cleanup(func() { manage = old })
	want := errors.New("register failed")
	manage = func(opts internalserve.Options) error {
		server := grpc.NewServer()
		defer server.Stop()
		_, err := internalserve.RegisterPlugins(server, opts.Plugins)
		return err
	}
	err := RunOpts{
		Manifest:             sdkmanifest.PluginManifest{ID: "example-app", APIs: []sdkmanifest.GroupDefinition{settingsAPI("example-app")}, Server: true},
		RegisterGRPCServices: func(*grpc.Server, auth.Settings) error { return want },
	}.Run()

	require.ErrorIs(t, err, want)
}

func TestSelectRunners(t *testing.T) {
	runners := []Runnable{testRunner{name: "one"}, testRunner{name: "two"}}
	for _, tc := range []struct {
		targets []string
		names   []string
	}{
		{nil, []string{"one", "two"}}, {[]string{"all"}, []string{"one", "two"}},
		{[]string{"none"}, nil}, {[]string{"two", "two"}, []string{"two"}},
	} {
		got, err := selectRunners(runners, tc.targets)
		require.NoError(t, err)
		var names []string
		for _, r := range got {
			names = append(names, r.Target())
		}
		require.Equal(t, tc.names, names)
	}
	for _, targets := range [][]string{{"missing"}, {"all", "one"}, {"none", "one"}} {
		_, err := selectRunners(runners, targets)
		require.Error(t, err)
	}
	for _, runners := range [][]Runnable{{nil}, {testRunner{name: ""}}, {testRunner{name: "all"}}, {testRunner{name: "one"}, testRunner{name: "one"}}} {
		_, err := selectRunners(runners, nil)
		require.Error(t, err)
	}
	require.Equal(t, []string{"one", "two"}, parseTargets(" one, two,one,, "))
}

func TestRunServerLifecycle(t *testing.T) {
	t.Setenv(string(env.JWKS), "")
	t.Setenv(string(env.JWKSURL), "")
	t.Setenv(string(env.InsecureSkipAuthentication), "true")
	previous := manage
	t.Cleanup(func() { manage = previous })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started, stopped := make(chan struct{}), make(chan struct{})
	serverDone := make(chan error, 1)
	var unhealthy atomic.Bool
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	admin, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close(); _ = admin.Close() })
	manage = func(opts internalserve.Options) error {
		return internalserve.ServeServer(ctx, opts, internalserve.ServerSettings{ShutdownTimeout: time.Second}, listener, admin)
	}
	go func() {
		serverDone <- RunOpts{
			Manifest: sdkmanifest.PluginManifest{ID: "test-app", APIs: []sdkmanifest.GroupDefinition{settingsAPI("test-app")}, Server: true, Runnables: []sdkmanifest.Runnable{{Target: "worker"}}},
			Handlers: Handlers{
				CheckHealth: CheckHealthHandlerFunc(func(context.Context, *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
					return pluginproto.CheckHealthResponse_builder{Status: pluginproto.CheckHealthResponse_HEALTH_STATUS_OK.Enum()}.Build(), nil
				}),
			},
			Healthy: func(context.Context) error { return nil },
			Ready:   func(context.Context) error { return errors.New("warming up") },
			Runnables: []Runnable{healthTestRunner{
				testRunner: testRunner{"worker", func(ctx context.Context) error { close(started); <-ctx.Done(); close(stopped); return nil }},
				check: func(context.Context) error {
					if unhealthy.Load() {
						return errors.New("stuck")
					}
					return nil
				},
			}},
		}.Run()

	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-serverDone:
		// Allow both the gRPC drain and the HTTP server's five-second shutdown.
		case <-time.After(10 * time.Second):
			t.Error("server did not stop")
		}
	})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not start")
	}
	httpClient := &http.Client{Timeout: 5 * time.Second}
	for path, code := range map[string]int{"/healthz": 200, "/readyz": 503} {
		res, err := httpClient.Get("http://" + admin.Addr().String() + path)
		require.NoError(t, err)
		require.Equal(t, code, res.StatusCode)
		require.NoError(t, res.Body.Close())
	}
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close() //nolint:errcheck
	callCtx, callCancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer callCancel()
	res, err := pluginproto.NewHealthServiceClient(conn).CheckHealth(callCtx, &pluginproto.CheckHealthRequest{})
	require.NoError(t, err)
	require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus())
	unhealthy.Store(true)
	httpRes, err := httpClient.Get("http://" + admin.Addr().String() + "/healthz")
	require.NoError(t, err)
	require.Equal(t, http.StatusServiceUnavailable, httpRes.StatusCode)
	require.NoError(t, httpRes.Body.Close())
	res, err = pluginproto.NewHealthServiceClient(conn).CheckHealth(callCtx, &pluginproto.CheckHealthRequest{})
	require.NoError(t, err)
	require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR, res.GetStatus())
	require.Contains(t, res.GetMessage(), "worker")
	require.Contains(t, res.GetMessage(), "stuck")
	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("runner was not canceled")
	}
}

type healthTestRunner struct {
	testRunner
	check func(context.Context) error
}

func (r healthTestRunner) HealthCheck(ctx context.Context) error { return r.check(ctx) }

func TestRunRunnerHealth(t *testing.T) {
	t.Setenv(string(env.JWKS), "")
	t.Setenv(string(env.JWKSURL), "")
	previous := manage
	t.Cleanup(func() { manage = previous })
	runnerErr := errors.New("worker stuck")
	processErr := errors.New("process unhealthy")
	for _, targets := range [][]string{nil, {TargetAll}, {TargetNone}} {
		for _, processHealthy := range []bool{true, false} {
			t.Run(fmt.Sprintf("targets=%v/processHealthy=%v", targets, processHealthy), func(t *testing.T) {
				var checked []string
				runners := []Runnable{}
				for _, name := range []string{"worker", "other-app"} {
					runners = append(runners, healthTestRunner{
						name: name,
						check: func(ctx context.Context) error {
							require.Same(t, t.Context(), ctx)
							checked = append(checked, name)
							return runnerErr
						},
					})
				}
				manage = func(opts internalserve.Options) error {
					err := opts.Healthy(t.Context())
					if len(targets) == 1 && targets[0] == TargetNone {
						require.Empty(t, checked)
						require.NotErrorIs(t, err, runnerErr)
					} else {
						require.ErrorIs(t, err, runnerErr)
						require.ErrorContains(t, err, "worker")
						want := []string{"worker"}
						if len(targets) == 0 || targets[0] == TargetAll {
							want = append(want, "other-app")
						}
						require.Equal(t, want, checked)
					}
					if processHealthy {
						require.NotErrorIs(t, err, processErr)
						if len(checked) == 0 {
							require.NoError(t, err)
						}
					} else {
						require.ErrorIs(t, err, processErr)
					}
					return nil
				}
				opts := RunOpts{Manifest: sdkmanifest.PluginManifest{ID: "test-app", APIs: []sdkmanifest.GroupDefinition{settingsAPI("test-app")}, Server: true, Runnables: []sdkmanifest.Runnable{{Target: "worker"}, {Target: "other-app"}}}, Runnables: runners}
				if !processHealthy {
					opts.Healthy = func(ctx context.Context) error {
						require.Same(t, t.Context(), ctx)
						return processErr
					}
				}
				require.NoError(t, opts.Run(WithTargets(targets...)))
			})
		}
	}
}

func TestRunnerHealthErrors(t *testing.T) {
	firstErr, secondErr := errors.New("first stalled"), errors.New("second stalled")
	runners := []Runnable{
		healthTestRunner{name: "first", check: func(ctx context.Context) error {
			require.Same(t, t.Context(), ctx)
			return firstErr
		}},
		healthTestRunner{name: "second", check: func(context.Context) error { return secondErr }},
	}
	err := checkRunners(t.Context(), runners)
	require.ErrorIs(t, err, firstErr)
	require.ErrorIs(t, err, secondErr)
	require.ErrorContains(t, err, "first")
	require.ErrorContains(t, err, "second")
}

func TestManifestGroups(t *testing.T) {
	require.Empty(t, manifestGroups(nil))
	manifests := []sdkmanifest.GroupDefinition{
		{Group: "first.ext.grafana.app"},
		{Group: "second.ext.grafana.app"},
	}
	require.Equal(t, []string{"first.ext.grafana.app", "second.ext.grafana.app"}, manifestGroups(manifests))
}

func TestRunNamedTargets(t *testing.T) {
	for _, source := range []string{"options", "environment"} {
		t.Run(source, func(t *testing.T) {
			// Runner-only processes do not need valid incoming authentication or server addresses.
			t.Setenv(string(env.JWKS), "invalid JSON")
			t.Setenv(string(env.ServerAddress), "invalid address")
			t.Setenv(string(env.AppTarget), "worker")
			previous := manage
			t.Cleanup(func() { manage = previous })
			manage = func(internalserve.Options) error { t.Fatal("runner target started gRPC"); return nil }
			var options []LaunchOption
			if source == "options" {
				options = []LaunchOption{WithTargets("worker")}
				t.Setenv(string(env.AppTarget), TargetAll)
			}
			var called atomic.Int32
			err := RunOpts{Manifest: sdkmanifest.PluginManifest{ID: "test-app", APIs: []sdkmanifest.GroupDefinition{settingsAPI("test-app")}, Server: true, Runnables: []sdkmanifest.Runnable{{Target: "worker"}, {Target: "other-app"}}}, Runnables: []Runnable{
				testRunner{"worker", func(context.Context) error { called.Add(1); return nil }},
				testRunner{"other-app", func(context.Context) error { t.Error("unselected runner started"); return nil }},
			}}.Run(options...)

			require.NoError(t, err)
			require.Equal(t, int32(1), called.Load())
		})
	}
}

func TestRunRunners(t *testing.T) {
	t.Run("failure cancels and joins other runners", func(t *testing.T) {
		started, stopped := make(chan struct{}), make(chan struct{})
		failure := errors.New("failed")
		err := runRunners(t.Context(), []Runnable{
			testRunner{"worker", func(ctx context.Context) error { close(started); <-ctx.Done(); close(stopped); return ctx.Err() }},
			testRunner{"failing", func(context.Context) error { <-started; return failure }},
		})
		require.ErrorIs(t, err, failure)
		require.ErrorContains(t, err, "failing")
		select {
		case <-stopped:
		default:
			t.Fatal("runner was not joined")
		}
	})
	t.Run("shutdown cancels and joins", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		started, stopped := make(chan struct{}), make(chan struct{})
		done := make(chan error, 1)
		go func() {
			done <- runRunners(ctx, []Runnable{testRunner{"worker", func(ctx context.Context) error {
				close(started)
				<-ctx.Done()
				close(stopped)
				return ctx.Err()
			}}})
		}()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("runner did not start")
		}
		cancel()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Fatal("runners did not stop")
		}
		select {
		case <-stopped:
		default:
			t.Fatal("runner was not joined")
		}
	})
}

func TestRunCleansUpTracingOnAuthenticationFailure(t *testing.T) {
	t.Setenv(string(env.InsecureSkipAuthentication), "false")
	t.Setenv(string(env.JWKS), "invalid-json")
	t.Setenv(string(env.JWKSURL), "")
	t.Setenv(string(env.AppTarget), "all")
	old := setupTracer
	t.Cleanup(func() { setupTracer = old })
	cleaned := false
	setupTracer = func(string) (func(), error) {
		return func() { cleaned = true }, nil
	}
	require.Error(t, RunOpts{Manifest: sdkmanifest.PluginManifest{ID: "test-app", APIs: []sdkmanifest.GroupDefinition{settingsAPI("test-app")}, Server: true}}.Run())
	require.True(t, cleaned)
}

func TestRunOwnsCleanup(t *testing.T) {
	for _, mode := range []string{"server", "runner", "targets", "tracing", "authentication"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv(string(env.AppTarget), "all")
			t.Setenv(string(env.JWKS), "")
			t.Setenv(string(env.JWKSURL), "")
			t.Setenv(string(env.InsecureSkipAuthentication), "true")
			oldManage, oldRun, oldTracer := manage, run, setupTracer
			t.Cleanup(func() { manage, run, setupTracer = oldManage, oldRun, oldTracer })
			var events []string
			runErr, closeErr := errors.New("run failed"), errors.New("close failed")
			setupTracer = func(string) (func(), error) {
				if mode == "tracing" {
					return nil, runErr
				}
				return func() { events = append(events, "tracing") }, nil
			}
			manage = func(opts internalserve.Options) error {
				stop := opts.Start(t.Context())
				defer stop()
				return runErr
			}
			run = func(f func(context.Context) error) error { return f(t.Context()) }
			config := RunOpts{Manifest: sdkmanifest.PluginManifest{ID: "test-app", APIs: []sdkmanifest.GroupDefinition{settingsAPI("test-app")}, Server: true}, Close: func() error { events = append(events, "close"); return closeErr }}
			var options []LaunchOption
			switch mode {
			case "server":
				config.Manifest.Runnables = []sdkmanifest.Runnable{{Target: "worker"}}
				config.Runnables = []Runnable{testRunner{"worker", func(ctx context.Context) error { <-ctx.Done(); events = append(events, "runner"); return ctx.Err() }}}
			case "runner":
				options = []LaunchOption{WithTargets("worker")}
				config.Manifest.Runnables = []sdkmanifest.Runnable{{Target: "worker"}}
				config.Runnables = []Runnable{testRunner{"worker", func(context.Context) error { events = append(events, "runner"); return runErr }}}
			case "targets":
				options = []LaunchOption{WithTargets("missing")}
			case "authentication":
				t.Setenv(string(env.InsecureSkipAuthentication), "false")
				t.Setenv(string(env.JWKS), "invalid JSON")
			}
			err := config.Run(options...)
			require.ErrorIs(t, err, closeErr)
			switch mode {
			case "server", "runner":
				require.ErrorIs(t, err, runErr)
				require.Equal(t, []string{"runner", "close", "tracing"}, events)
			case "targets", "tracing":
				require.Equal(t, []string{"close"}, events)
			case "authentication":
				require.Equal(t, []string{"close", "tracing"}, events)
			}
		})
	}
}

func TestRunConfiguration(t *testing.T) {
	t.Run("nil constructor", func(t *testing.T) {
		require.ErrorContains(t, Run[StandardConfig](nil), "configuration function")
	})
	t.Run("construction failure cleans partial config", func(t *testing.T) {
		initErr, closeErr := errors.New("construction failed"), errors.New("cleanup failed")
		for _, partial := range []bool{false, true} {
			calls, closes := 0, 0
			err := Run(func(StandardConfig) (RunOpts, error) {
				calls++
				config := RunOpts{}
				if partial {
					config.Close = func() error { closes++; return closeErr }
				}
				return config, initErr
			})
			require.ErrorIs(t, err, initErr)
			require.Equal(t, 1, calls)
			if partial {
				require.ErrorIs(t, err, closeErr)
				require.Equal(t, 1, closes)
			} else {
				require.Zero(t, closes)
			}
		}
	})
	t.Run("construct once and transfer cleanup", func(t *testing.T) {
		oldRun, oldTracer := run, setupTracer
		t.Cleanup(func() { run, setupTracer = oldRun, oldTracer })
		run = func(f func(context.Context) error) error { return f(t.Context()) }
		setupTracer = func(string) (func(), error) { return func() {}, nil }
		for _, target := range []string{"worker", "missing"} {
			calls, closes, runs := 0, 0, 0
			err := Run(func(StandardConfig) (RunOpts, error) {
				calls++
				return RunOpts{
					Manifest:  sdkmanifest.PluginManifest{ID: "test-app", APIs: []sdkmanifest.GroupDefinition{settingsAPI("test-app")}, Server: true, Runnables: []sdkmanifest.Runnable{{Target: "worker"}}},
					Runnables: []Runnable{testRunner{"worker", func(context.Context) error { runs++; return nil }}},
					Close:     func() error { closes++; return nil },
				}, nil
			}, WithTargets(target))
			require.Equal(t, 1, calls)
			require.Equal(t, 1, closes)
			if target == "worker" {
				require.NoError(t, err)
				require.Equal(t, 1, runs)
			} else {
				require.ErrorContains(t, err, "unknown runner target")
				require.Zero(t, runs)
			}
		}
	})
}

func TestRunInfoSkipsConstruction(t *testing.T) {
	registerInfoFlags()
	oldInfo, oldVersion := buildInfoMode, versionMode
	oldGetter := buildinfo.GetBuildInfo
	t.Cleanup(func() {
		buildInfoMode, versionMode = oldInfo, oldVersion
		buildinfo.GetBuildInfo = oldGetter
	})
	for _, mode := range []string{"version", "buildinfo"} {
		for _, fail := range []bool{false, true} {
			versionMode = func() bool { return mode == "version" }
			buildInfoMode = func() bool { return mode == "buildinfo" }
			infoErr := errors.New("build info unavailable")
			buildinfo.GetBuildInfo = func() (buildinfo.Info, error) {
				if fail {
					return buildinfo.Info{}, infoErr
				}
				return buildinfo.Info{Version: "test"}, nil
			}
			err := Run(func(StandardConfig) (RunOpts, error) {
				t.Fatal("info mode called the constructor")
				return RunOpts{}, nil
			})
			if fail {
				require.ErrorIs(t, err, infoErr)
			} else {
				require.NoError(t, err)
			}
			// An already-constructed config still needs cleanup in info mode.
			closed := 0
			closeErr := errors.New("cleanup failed")
			err = RunOpts{Close: func() error { closed++; return closeErr }}.Run()
			require.Equal(t, 1, closed)
			require.ErrorIs(t, err, closeErr)
			if fail {
				require.ErrorIs(t, err, infoErr)
			}
		}
	}
}

func TestRunManifestImplementationMismatch(t *testing.T) {
	previousManage, previousRun := manage, run
	t.Cleanup(func() { manage, run = previousManage, previousRun })
	manage = func(internalserve.Options) error { t.Fatal("started server with mismatched manifest"); return nil }
	run = func(func(context.Context) error) error {
		t.Fatal("started runners with mismatched manifest")
		return nil
	}
	for _, tc := range []struct {
		name   string
		config RunOpts
		want   string
	}{
		{"route", RunOpts{Handlers: Handlers{CallRoute: &pluginproto.UnimplementedRouteServiceServer{}}}, "manifest.server"},
		{"query", RunOpts{Handlers: Handlers{QueryChunkedData: &pluginproto.UnimplementedDataServiceServer{}}}, "manifest.server"},
		{"health", RunOpts{Handlers: Handlers{CheckHealth: &pluginproto.UnimplementedHealthServiceServer{}}}, "manifest.server"},
		{"admission", RunOpts{Handlers: Handlers{Admission: &pluginproto.UnimplementedAdmissionServiceServer{}}}, "manifest.server"},
		{"conversion", RunOpts{Handlers: Handlers{Conversion: &pluginproto.UnimplementedConversionServiceServer{}}}, "manifest.server"},
		{"extra services", RunOpts{RegisterGRPCServices: func(*grpc.Server, auth.Settings) error { return nil }}, "manifest.server"},
		{"undeclared runner", RunOpts{Runnables: []Runnable{testRunner{name: "worker"}}}, "not declared"},
		{"missing implementation", RunOpts{Manifest: sdkmanifest.PluginManifest{Runnables: []sdkmanifest.Runnable{{Target: "worker"}}}}, "no implementation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(string(env.AppTarget), "all")
			tc.config.Manifest.ID = "example-app"
			tc.config.Manifest.APIs = []sdkmanifest.GroupDefinition{settingsAPI("example-app")}
			closed := false
			tc.config.Close = func() error { closed = true; return nil }
			require.ErrorContains(t, tc.config.Run(), tc.want)
			require.True(t, closed)
		})
	}
}

func TestRunWithoutServer(t *testing.T) {
	oldManage, oldRun, oldTracer := manage, run, setupTracer
	t.Cleanup(func() { manage, run, setupTracer = oldManage, oldRun, oldTracer })
	manage = func(internalserve.Options) error { t.Fatal("server:false started gRPC"); return nil }
	run = func(f func(context.Context) error) error { return f(t.Context()) }
	setupTracer = func(string) (func(), error) { return func() {}, nil }
	t.Setenv(string(env.JWKS), "invalid authentication is ignored")
	t.Setenv(string(env.AppTarget), "all")
	for _, withTask := range []bool{true, false} {
		calls := 0
		config := RunOpts{Manifest: appManifest("example-app")}
		if withTask {
			config.Manifest.Runnables = []sdkmanifest.Runnable{{Target: "worker", Description: "Do background work."}}
			config.Runnables = []Runnable{testRunner{"worker", func(context.Context) error { calls++; return nil }}}
		}
		require.NoError(t, config.Run())
		if withTask {
			require.Equal(t, 1, calls)
		} else {
			require.Zero(t, calls)
		}
	}
}

func TestRunChecksUnselectedRunnableTargets(t *testing.T) {
	oldManage, oldRun := manage, run
	t.Cleanup(func() { manage, run = oldManage, oldRun })
	manage = func(internalserve.Options) error { t.Fatal("invalid configuration started server"); return nil }
	run = func(func(context.Context) error) error { t.Fatal("invalid configuration started runnable"); return nil }
	for _, declaredOnly := range []bool{true, false} {
		config := RunOpts{
			Manifest:  sdkmanifest.PluginManifest{ID: "example-app", APIs: []sdkmanifest.GroupDefinition{settingsAPI("example-app")}, Runnables: []sdkmanifest.Runnable{{Target: "worker"}}},
			Runnables: []Runnable{testRunner{name: "worker"}},
		}
		if declaredOnly {
			config.Manifest.Runnables = append(config.Manifest.Runnables, sdkmanifest.Runnable{Target: "other-app"})
		} else {
			config.Runnables = append(config.Runnables, testRunner{name: "other-app"})
		}
		err := config.Run(WithTargets("worker"))
		if declaredOnly {
			require.ErrorContains(t, err, `manifest runnable "other-app" has no implementation`)
		} else {
			require.ErrorContains(t, err, `runner "other-app" is not declared`)
		}
	}
}

func TestConfigureDefaults(t *testing.T) {
	type config struct {
		Count int `default:"3"`
	}
	t.Setenv("GF_PLUGIN_APP_COUNT", "7")
	closed := false
	opts, err := ConfigureDefaults(func(cfg config) (RunOpts, error) {
		require.Equal(t, 3, cfg.Count)
		return RunOpts{Close: func() error { closed = true; return nil }}, nil
	})
	require.NoError(t, err)
	require.False(t, closed)
	require.NoError(t, opts.Close())
	require.True(t, closed)

	type required struct {
		Name string `required:"true"`
	}
	_, err = ConfigureDefaults(func(required) (RunOpts, error) {
		t.Fatal("called constructor without a required setting")
		return RunOpts{}, nil
	})
	require.Error(t, err)

	setupErr, closeErr := errors.New("setup"), errors.New("close")
	opts, err = ConfigureDefaults(func(StandardConfig) (RunOpts, error) {
		return RunOpts{Close: func() error { return closeErr }}, setupErr
	})
	require.ErrorIs(t, err, setupErr)
	require.ErrorIs(t, err, closeErr)
	require.Nil(t, opts.Close)
}
