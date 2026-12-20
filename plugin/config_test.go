package plugin

import (
	"errors"
	"flag"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/buildinfo"
	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
)

func TestRunBuildID(t *testing.T) {
	previous := buildinfo.GetBuildInfo
	t.Cleanup(func() { buildinfo.GetBuildInfo = previous })
	buildinfo.GetBuildInfo = func() (buildinfo.Info, error) {
		return buildinfo.Info{PluginID: "example-app"}, nil
	}
	t.Setenv("GF_PLUGIN_EXAMPLE_APP_LOG_LEVEL", "warn")
	before := settings.DefaultLogLevel().Level()
	stop := errors.New("configured")
	err := Run(func(StandardConfig) (RunOpts, error) {
		require.Equal(t, "warn", settings.Get(settings.LogLevel))
		require.Equal(t, slog.LevelWarn, settings.DefaultLogLevel().Level())
		return RunOpts{}, stop
	})
	require.ErrorIs(t, err, stop)
	require.Equal(t, before, settings.DefaultLogLevel().Level())
}

func TestRunConfig(t *testing.T) {
	registerInfoFlags()
	file := filepath.Join(t.TempDir(), "custom.ini")
	require.NoError(t, os.WriteFile(file, []byte("[plugin]\nserver_address=:1234\nserver_shutdown_timeout=8s\n[api_access]\nrouter_url=https://router.example\n[app]\nperiod=1m"), 0600))
	old := flag.Lookup("config").Value.String()
	require.NoError(t, flag.Set("config", file))
	t.Cleanup(func() { require.NoError(t, flag.Set("config", old)) })
	t.Setenv(env.ServerAddress, "")
	t.Setenv(env.APIAccessRouterURL, "")
	t.Setenv("API_ACCESS_ROUTER_URL", "")
	t.Setenv("GF_PLUGIN_APP_PERIOD", "2m")
	type Config struct{ Period time.Duration }
	stop := errors.New("stop")
	check := func() {
		require.Equal(t, "https://router.example", settings.Get(settings.APIAccessRouterURL))
		settings, enabled, err := serve.ServerSettingsFromEnv()
		require.NoError(t, err)
		require.True(t, enabled)
		require.Equal(t, ":1234", settings.Address)
		require.Equal(t, 8*time.Second, settings.ShutdownTimeout)
		require.Empty(t, os.Getenv(env.ServerAddress))
	}
	closed := false
	err := Run(func(cfg Config) (RunOpts, error) {
		require.Equal(t, 2*time.Minute, cfg.Period)
		check()
		return RunOpts{Close: func() error { closed = true; check(); return nil }}, stop
	})
	require.ErrorIs(t, err, stop)
	require.True(t, closed)
	require.Empty(t, settings.Get(settings.APIAccessRouterURL))
	_, enabled, err := serve.ServerSettingsFromEnv()
	require.NoError(t, err)
	require.False(t, enabled)
	t.Setenv("GF_PLUGIN_APP_PERIOD", "invalid")
	err = Run(func(Config) (RunOpts, error) { t.Fatal("constructed with bad input"); return RunOpts{}, nil })
	require.ErrorContains(t, err, "app.period")
}

func TestConfigFlagKeepsProgramFlag(t *testing.T) {
	own := flag.NewFlagSet("own", flag.ContinueOnError)
	own.String("config", "", "the program's own config")
	file := configFlag(own)
	require.NoError(t, own.Parse([]string{"-config", "operator.yaml"}))
	require.Empty(t, file(), "the SDK must not read the program's -config value as its file")

	sdk := flag.NewFlagSet("sdk", flag.ContinueOnError)
	file = configFlag(sdk)
	require.NoError(t, sdk.Parse([]string{"-config", "custom.ini"}))
	require.Equal(t, "custom.ini", file())
}
