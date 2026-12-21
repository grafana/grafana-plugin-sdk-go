package plugin

import (
	"context"
	"sync"
	"testing"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	internalserve "github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
	"github.com/stretchr/testify/require"
)

func TestLaunchTargets(t *testing.T) {
	oldManage, oldRun, oldTracer := manage, run, setupTracer
	t.Cleanup(func() { manage, run, setupTracer = oldManage, oldRun, oldTracer })
	manage = func(internalserve.Options) error { t.Fatal("runner-only launch started server"); return nil }
	run = func(work func(context.Context) error) error { return work(t.Context()) }
	setupTracer = func(string) (func(), error) { return func() {}, nil }
	for _, tc := range []struct {
		name        string
		environment string
		options     []LaunchOption
		want        []string
		error       string
	}{
		{name: "default all", want: []string{"one", "two"}},
		{name: "environment", environment: "two", want: []string{"two"}},
		{name: "explicit overrides environment", environment: "missing", options: []LaunchOption{WithTargets("one")}, want: []string{"one"}},
		{name: "explicit empty selects all", environment: "missing", options: []LaunchOption{WithTargets()}, want: []string{"one", "two"}},
		{name: "last selection wins", options: []LaunchOption{WithTargets("missing"), WithTargets("two")}, want: []string{"two"}},
		{name: "unknown", options: []LaunchOption{WithTargets("missing")}, error: "unknown runner target"},
		{name: "mixed special target", options: []LaunchOption{WithTargets(TargetAll, "one")}, error: "cannot be combined"},
		{name: "none requires server", options: []LaunchOption{WithTargets(TargetNone)}, error: "requires manifest.server"},
		{name: "nil option", options: []LaunchOption{nil}, error: "launch option cannot be nil"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(string(env.AppTarget), tc.environment)
			var mu sync.Mutex
			var called []string
			closed := false
			config := RunOpts{Manifest: appManifest("example-app"), Close: func() error { closed = true; return nil }}
			for _, name := range []string{"one", "two"} {
				config.Manifest.Runnables = append(config.Manifest.Runnables, sdkmanifest.Runnable{Target: name})
				config.Runnables = append(config.Runnables, testRunner{name, func(context.Context) error {
					mu.Lock()
					defer mu.Unlock()
					called = append(called, name)
					return nil
				}})
			}
			err := Run(func(StandardConfig) (RunOpts, error) { return config, nil }, tc.options...)
			if tc.error != "" {
				require.ErrorContains(t, err, tc.error)
			} else {
				require.NoError(t, err)
			}
			require.ElementsMatch(t, tc.want, called)
			require.True(t, closed)
		})
	}
}

func TestWithTargetsCopiesNames(t *testing.T) {
	names := []string{"worker"}
	option := WithTargets(names...)
	names[0] = "changed"
	launch := launchOptions{}
	option(&launch)
	require.Equal(t, []string{"worker"}, launch.targets)
}
