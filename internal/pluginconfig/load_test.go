package pluginconfig

import (
	"bytes"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
)

type example struct {
	Endpoint string `config:"url,required"`
	Cache    struct {
		TTL        time.Duration `default:"5m"`
		MaxEntries uint16        `default:"100"`
	}
	Headers   map[string]string
	IPAddress netip.Addr
	Enabled   *bool
	Tags      []string
	Ignore    string `config:"-"`
}

func (e *example) Validate() error {
	if e.Cache.TTL <= 0 {
		return errors.New("cache TTL must be positive")
	}
	return nil
}

func inputs(t *testing.T, ini string, vars map[string]string, args ...string) Sources {
	t.Helper()
	file := filepath.Join(t.TempDir(), "custom.ini")
	require.NoError(t, os.WriteFile(file, []byte(ini), 0600))
	return Sources{File: file, Args: args, Lookup: func(k string) (string, bool) { v, ok := vars[k]; return v, ok }}
}

func TestOverrides(t *testing.T) {
	s := inputs(t, `[plugin]
log_level = info
[app]
url = "https://example.com/?key=value"
enabled = false
tags = one, two
ip_address = 127.0.0.1
[app.cache]
ttl = 20s
max_entries = 300
[app.headers]
X-Test = file
`, map[string]string{
		env.LogLevel:                      "error",
		"GF_PLUGIN_APP_CACHE_TTL":         "30s",
		"GF_PLUGIN_APP_CACHE_MAX_ENTRIES": "400",
		"GF_PLUGIN_APP_HEADERS_X_TEST":    "env",
		"GF_PLUGIN_APP_URL":               "",
	}, "cfg:default.app.url=default", "cfg:app.cache.ttl=1m", "cfg:app.cache.ttl=2m", "cfg:app.headers.Other=x=y", "cfg:plugin.log_level=warn")
	c, common, err := Load[example](s)
	require.NoError(t, err)
	require.Equal(t, "https://example.com/?key=value", c.Endpoint)
	require.Equal(t, 2*time.Minute, c.Cache.TTL)
	require.Equal(t, uint16(400), c.Cache.MaxEntries)
	require.Equal(t, map[string]string{"X-Test": "env", "Other": "x=y"}, c.Headers)
	require.Equal(t, []string{"one", "two"}, c.Tags)
	require.Equal(t, netip.MustParseAddr("127.0.0.1"), c.IPAddress)
	require.Equal(t, new(false), c.Enabled)
	require.Equal(t, "warn", *common.Values[env.LogLevel])
}

func TestEnvironmentOnly(t *testing.T) {
	s := Sources{Lookup: func(name string) (string, bool) { return "example", name == "GF_PLUGIN_APP_URL" }, Args: []string{"cfg:default.app.cache.max_entries=10"}}
	c, _, err := Load[example](s)
	require.NoError(t, err)
	require.Nil(t, c.Enabled)
	require.Equal(t, "example", c.Endpoint)
	require.Equal(t, 5*time.Minute, c.Cache.TTL)
	require.Equal(t, uint16(10), c.Cache.MaxEntries)
}

func TestErrors(t *testing.T) {
	_, _, err := Load[example](inputs(t, "[app.cache]\nmax_entries = 65536", map[string]string{"GF_PLUGIN_APP_CACHE_TTL": "sensitive"}, "cfg:plugin.admin_pprof=bad", "cfg:app.typo=sensitive"))
	for _, part := range []string{"app.url is required", "app.cache.max_entries", "GF_PLUGIN_APP_CACHE_TTL", "plugin.admin_pprof", "app.typo"} {
		require.ErrorContains(t, err, part)
	}
	require.NotContains(t, err.Error(), "sensitive")
	_, _, err = Load[example](inputs(t, "[app]\nurl=x", nil, "cfg:app.cache.ttl=0s"))
	require.ErrorContains(t, err, "cache TTL must be positive")
	_, _, err = Load[example](inputs(t, "[malformed sensitive", nil))
	require.ErrorContains(t, err, "invalid INI")
	require.NotContains(t, err.Error(), "sensitive")
	_, _, err = Load[struct {
		A string `config:"a-b"`
		B string `config:"a_b"`
	}](inputs(t, "", nil))
	require.ErrorContains(t, err, "both map to GF_PLUGIN_APP_A_B")
}

func TestDefaults(t *testing.T) {
	t.Setenv("GF_PLUGIN_APP_URL", "sensitive")
	var b bytes.Buffer
	require.NoError(t, Defaults[example](&b))
	require.Contains(t, b.String(), "[app.cache]")
	require.Contains(t, b.String(), "[plugin.instances]")
	require.Contains(t, b.String(), "5m")
	require.Contains(t, b.String(), "Required")
	require.NotContains(t, b.String(), "sensitive")
	cfg, _, err := Load[example](inputs(t, b.String(), nil, "cfg:app.url=example"))
	require.NoError(t, err)
	require.Nil(t, cfg.Enabled)
	require.Equal(t, 5*time.Minute, cfg.Cache.TTL)
}

func TestInstanceSettingsValidation(t *testing.T) {
	for _, key := range []string{"plugin.instances.capacity", "plugin.instances.idle_timeout", "plugin.instances.widgets.example.app.ttl", "plugin.instances.widgets.capacity", "plugin.instances.widgets.example.app.typo"} {
		_, _, err := Load[struct{}](inputs(t, "", nil, "cfg:"+key+"=-1"))
		require.ErrorContains(t, err, key)
	}
	_, _, err := Load[struct{}](inputs(t, "[plugin.instances.widgets.example.app]\nidle_timeout = -1s", nil))
	require.ErrorContains(t, err, "plugin.instances.widgets.example.app.idle_timeout")
}
