package pluginconfig_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/pluginconfig"
)

type config struct {
	Interval time.Duration `default:"1m"`
}

func (c config) Validate() error {
	if c.Interval <= 0 {
		return errors.New("interval must be positive")
	}
	return nil
}

func TestLoad(t *testing.T) {
	t.Setenv("GF_PLUGIN_APP_INTERVAL", "2m")
	cfg, err := pluginconfig.Defaults[config]()
	require.NoError(t, err)
	require.Equal(t, time.Minute, cfg.Interval)

	file := filepath.Join(t.TempDir(), "custom.ini")
	require.NoError(t, os.WriteFile(file, []byte("[plugin]\nlog_level = warn\n[app]\ninterval = 3m"), 0o600))
	sources := pluginconfig.Sources{File: file}
	cfg, err = pluginconfig.Load[config](sources)
	require.NoError(t, err)
	require.Equal(t, 2*time.Minute, cfg.Interval)

	sources.Lookup = func(string) (string, bool) { return "", false }
	cfg, err = pluginconfig.Load[config](sources)
	require.NoError(t, err)
	require.Equal(t, 3*time.Minute, cfg.Interval)

	sources.Args = []string{"cfg:app.interval=0s"}
	_, err = pluginconfig.Load[config](sources)
	require.ErrorContains(t, err, "interval must be positive")
}
