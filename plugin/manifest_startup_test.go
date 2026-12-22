package plugin

import (
	"errors"
	"strings"
	"testing"

	internalserve "github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/stretchr/testify/require"
)

func TestPartialManifestStartsValidServer(t *testing.T) {
	m, err := manifestio.Read(strings.NewReader(`{"apiVersion":"apps.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-app","server":true,"apis":[{"group":"example-app","kinds":{`+settingsKindJSON+`},"versions":[{"name":"v1","served":true,"openapi":{"paths":{"/good":{"get":{}},"/bad/{":{"get":{}}}}}]}]}}`), manifestio.WithPartialRoutes(func(manifestio.RouteProblem) {}))
	require.NoError(t, err)
	old := manage
	t.Cleanup(func() { manage = old })
	started := false
	manage = func(internalserve.Options) error { started = true; return nil }
	t.Setenv("GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION", "true")
	t.Setenv("GF_JWKS", "")
	t.Setenv("GF_JWKS_URL", "")
	t.Setenv("GF_APP_TARGET", "all")
	require.NoError(t, (RunOpts{Manifest: m}).Run())
	require.True(t, started)
}

func TestRunRejectsManifestBeforeStartup(t *testing.T) {
	oldTracer := setupTracer
	t.Cleanup(func() { setupTracer = oldTracer })
	setupTracer = func(string) (func(), error) { t.Fatal("invalid manifest reached startup"); return nil, nil }
	closeErr := errors.New("cleanup")
	err := (RunOpts{
		Manifest: sdkmanifest.PluginManifest{ID: "example-app", APIs: []sdkmanifest.GroupDefinition{{Group: "foreign.grafana.app"}}},
		Close:    func() error { return closeErr },
	}).Run()
	require.ErrorContains(t, err, "must match plugin ID")
	require.ErrorIs(t, err, closeErr)
}

func TestRunnableNames(t *testing.T) {
	for _, name := range []string{"a", "0", "sync", "sync-data", "abcdefghijklmno"} {
		t.Run(name, func(t *testing.T) {
			m := appManifest("example-app")
			m.Runnables = []sdkmanifest.Runnable{{Target: name}}
			require.NoError(t, m.Validate())
			_, err := selectRunners([]Runnable{testRunner{name: name}}, nil)
			require.NoError(t, err)
		})
	}
	for _, name := range []string{"", "abcdefghijklmnop", "all", "none", ".", "..", "../sync", "sync/job", `sync\job`, "Sync", "sync_job", "sync.job", "sync job", "sync,job", "-sync", "sync-", "同步", "sync\x00"} {
		t.Run(name, func(t *testing.T) {
			require.ErrorContains(t, (sdkmanifest.PluginManifest{ID: "example-app", Runnables: []sdkmanifest.Runnable{{Target: name}}}).Validate(), "invalid runnable target")
			_, err := selectRunners([]Runnable{testRunner{name: name}}, nil)
			require.ErrorContains(t, err, "invalid runner name")
		})
	}
	require.ErrorContains(t, (sdkmanifest.PluginManifest{ID: "example-app", Runnables: []sdkmanifest.Runnable{{Target: "sync"}, {Target: "sync"}}}).Validate(), "duplicate runnable")
}
