package pluginconfig

import (
	"bytes"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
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
		A  struct{ B string }
		AB string `config:"a_b"`
	}](inputs(t, "", nil))
	require.ErrorContains(t, err, "both map to GF_PLUGIN_APP_A_B")
}

func TestConfigNames(t *testing.T) {
	for _, name := range []string{"max-days", "MaxDays", "max.days", "1st"} {
		t.Run(name, func(t *testing.T) {
			field := reflect.StructField{Name: "F", Type: reflect.TypeFor[string](), Tag: reflect.StructTag(`config:"` + name + `"`)}
			dst := reflect.New(reflect.StructOf([]reflect.StructField{field}))
			l := loader{values: map[string]property{}, lookup: func(string) (string, bool) { return "", false }, names: map[string]string{}}
			l.decode(dst.Interface())
			require.ErrorContains(t, errors.Join(l.errs...), "app."+name+": a config name uses only lowercase letters, digits and underscores")
		})
	}
}

type embeddedRegion struct {
	Region string `default:"us"`
}

type Shared struct {
	Zone string
}

type embedding struct {
	embeddedRegion
	Shared
	Named Shared `config:"named"`
	Name  string
}

func TestEmbeddedStructs(t *testing.T) {
	cfg, _, err := Load[embedding](inputs(t, "[app]\nregion = eu\nzone = a\nname = x\n[app.named]\nzone = b\n", nil))
	require.NoError(t, err)
	require.Equal(t, "eu", cfg.Region)
	require.Equal(t, "a", cfg.Zone)
	require.Equal(t, "b", cfg.Named.Zone)
	require.Equal(t, "x", cfg.Name)

	vars := map[string]string{"GF_PLUGIN_APP_REGION": "ap"}
	cfg, _, err = Load[embedding](inputs(t, "", vars))
	require.NoError(t, err)
	require.Equal(t, "ap", cfg.Region)

	_, _, err = Load[embedding](inputs(t, "[app.shared]\nzone = a\n", nil))
	require.ErrorContains(t, err, "unknown setting app.shared.zone")

	var b bytes.Buffer
	require.NoError(t, Defaults[embedding](&b))
	require.Contains(t, b.String(), "region = us")
	require.NotContains(t, b.String(), "[app.shared]")

	_, _, err = Load[struct {
		Shared
		Zone string
	}](inputs(t, "", nil))
	require.ErrorContains(t, err, "app.zone and app.zone both map to GF_PLUGIN_APP_ZONE")
}

func TestUnknownFlatKeys(t *testing.T) {
	load := func(t *testing.T, file string) error {
		t.Helper()
		s := inputs(t, file, map[string]string{env.AppConfigPrefix + "URL": "x"})
		s.PluginID = "example-app"
		_, _, err := Load[example](s)
		return err
	}
	for _, tc := range []struct{ file, err string }{
		{"app_urll = sensitive", "unknown setting plugin.example-app.app_urll"},
		{"app_max-days = 5", "unknown setting plugin.example-app.app_max-days"},
		{"instances_capacty = 3", "unknown setting plugin.example-app.instances_capacty"},
		{"instances_widgets_example_app_capacity = lots", "plugin.example-app.instances_widgets_example_app_capacity"},
		{"instances_widgets_example_app_ttl = -1s", "plugin.example-app.instances_widgets_example_app_ttl"},
		{"instances_widgets_example_app_idle_timeout = soon", "plugin.example-app.instances_widgets_example_app_idle_timeout"},
		{"instances_ttl_capacity_typo = 1", "unknown setting plugin.example-app.instances_ttl_capacity_typo"},
	} {
		key, _, _ := strings.Cut(tc.file, " =")
		t.Run(key, func(t *testing.T) {
			err := load(t, "[plugin.example-app]\n"+tc.file+"\n")
			require.ErrorContains(t, err, tc.err)
			require.NotContains(t, err.Error(), "sensitive")
		})
	}
	t.Run("resource keys are kept for ManageInstances", func(t *testing.T) {
		s := inputs(t, "[plugin.example-app]\ninstances_widgets_example_app_idle_timeout = 2m\ninstances_widgets_example_app_capacity = 3\n", map[string]string{env.AppConfigPrefix + "URL": "x"})
		s.PluginID = "example-app"
		_, shared, err := Load[example](s)
		require.NoError(t, err)
		require.Equal(t, "2m", value(t, shared, env.PluginPrefix+"INSTANCES_WIDGETS_EXAMPLE_APP_IDLE_TIMEOUT"))
		require.Equal(t, "3", value(t, shared, env.PluginPrefix+"INSTANCES_WIDGETS_EXAMPLE_APP_CAPACITY"))
	})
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

func TestGrafanaINI(t *testing.T) {
	const file = `instance_name = grafana
[server]
http_port = 3000
[database]
password = unrelated
[auth]
disable_login_form = true
[dataproxy]
timeout = 30
response_limit = 123
[secure_socks_datasource_proxy]
enabled = true
show_ui = false
[plugins]
preinstall = something
[plugin.other-app.app.cache]
ttl = invalid
[plugin.other-app.instances]
capacity = invalid
[plugin.example-app]
path = /tmp/plugin
id = other-app
app_url = https://example.com
app_cache_ttl = 10s
log_level = warn
instances_capacity = 10
instances_widgets_example_app_capacity = 11
insecure_skip_authentication = true
[plugin.example-app.app.cache]
max_entries = 19
[plugin.example-app.app.headers]
X-Test = header
[plugin.example-app.api_access]
router_url = https://router.example
[plugin.example-app.instances]
ttl = 1m
[plugin]
log_level = error
[app.cache]
ttl = 1h
[api_access]
router_url = https://shared.example
`
	s := inputs(t, file, nil)
	s.PluginID = "example-app"
	cfg, shared, err := Load[example](s)
	require.NoError(t, err)
	require.Equal(t, "https://example.com", cfg.Endpoint)
	require.Equal(t, 10*time.Second, cfg.Cache.TTL)
	require.Equal(t, uint16(19), cfg.Cache.MaxEntries)
	require.Equal(t, map[string]string{"X-Test": "header"}, cfg.Headers)
	require.Equal(t, "warn", *shared.Values[env.LogLevel])
	require.Equal(t, "https://router.example", *shared.Values[env.APIAccessRouterURL])
	require.Equal(t, "123", *shared.Values[env.DataProxyResponseLimit])
	require.Equal(t, "true", *shared.Values[env.SecureSocksProxyEnabled])
	require.NotContains(t, shared.Values, env.InsecureSkipAuthentication)
	require.Equal(t, 10, *shared.Instances["plugin.instances"].Capacity)
	require.Equal(t, time.Minute, *shared.Instances["plugin.example-app.instances"].TTL)
	release, err := settings.Install(shared)
	require.NoError(t, err)
	defer release()
	limits, err := Instances("plugin.instances.widgets.example.app")
	require.NoError(t, err)
	require.Equal(t, 11, *limits.Capacity)
}

func TestScopedPriority(t *testing.T) {
	const file = `[plugin.example-app.app.cache]
ttl = 4s
[plugin.example-app]
app_cache_ttl = 3s
app_url = example
[app.cache]
ttl = 2s`
	vars := map[string]string{}
	s := inputs(t, file, vars, "cfg:default.plugin.example-app.app.cache.ttl=1s")
	s.PluginID = "example-app"
	check := func(seconds time.Duration) {
		t.Helper()
		cfg, _, err := Load[example](s)
		require.NoError(t, err)
		require.Equal(t, seconds*time.Second, cfg.Cache.TTL)
	}
	check(4)
	vars["GF_PLUGIN_APP_CACHE_TTL"] = "5s"
	check(5)
	vars["GF_PLUGIN_EXAMPLE_APP_APP_CACHE_TTL"] = "6s"
	check(6)
	s.Args = append(s.Args, "cfg:app.cache.ttl=7s")
	check(7)
	s.Args = append(s.Args, "cfg:plugin.example-app.app.cache.ttl=8s")
	check(8)
}

func TestSharedFileIsolation(t *testing.T) {
	s := inputs(t, `[plugin.other-app]
app_url = secret
[plugin.example-app.app]
typo = secret
[auth]
unknown = secret
`, nil)
	s.PluginID = "example-app"
	_, _, err := Load[example](s)
	require.ErrorContains(t, err, "app.url is required")
	require.ErrorContains(t, err, "unknown setting app.typo")
	require.NotContains(t, err.Error(), "secret")
	require.NotContains(t, err.Error(), "auth.unknown")
}

func BenchmarkLoad(b *testing.B) {
	s := Sources{PluginID: "example-app", Lookup: func(name string) (string, bool) {
		return "example", name == "GF_PLUGIN_APP_URL"
	}}
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := Load[example](s); err != nil {
			b.Fatal(err)
		}
	}
}

func TestForwardedPluginKeys(t *testing.T) {
	t.Run("flat keys in a file bind like the variables Grafana forwards", func(t *testing.T) {
		s := inputs(t, "[plugin.example-app]\napp_url = x\nprofiling_enabled = true\nprofiling_port = 7070\ntarget = worker\n", nil)
		s.PluginID = "example-app"
		_, shared, err := Load[example](s)
		require.NoError(t, err)
		require.Equal(t, "true", value(t, shared, env.ProfilingEnabled))
		require.Equal(t, "7070", value(t, shared, env.ProfilingPort))
		require.Equal(t, "worker", value(t, shared, env.AppTarget))
	})
	t.Run("flat keys in a file are checked", func(t *testing.T) {
		s := inputs(t, "[plugin.example-app]\napp_url = x\nprofiling_enabled = bogus\n", nil)
		s.PluginID = "example-app"
		_, _, err := Load[example](s)
		require.ErrorContains(t, err, "profiling.enabled")
	})
	t.Run("target forwarded by Grafana", func(t *testing.T) {
		vars := map[string]string{env.AppConfigPrefix + "URL": "x", env.PluginTarget: "worker"}
		s := inputs(t, "", vars)
		_, shared, err := Load[example](s)
		require.NoError(t, err)
		require.Equal(t, "worker", value(t, shared, env.AppTarget))
		vars[env.AppTarget] = "reconciler"
		_, shared, err = Load[example](s)
		require.NoError(t, err)
		require.Equal(t, "reconciler", value(t, shared, env.AppTarget))
	})
}

// value returns the shared setting name, failing the test if it is unset.
func value(t *testing.T, shared *settings.Snapshot, name string) string {
	t.Helper()
	v := shared.Values[name]
	require.NotNil(t, v, name)
	return *v
}

type legacyConfig struct {
	Gateway struct {
		URL     string        `legacyEnvVar:"AI_GATEWAY_URL, OLD_GATEWAY_URL"`
		Timeout time.Duration `default:"30s" legacyEnvVar:"AI_GATEWAY_TIMEOUT"`
	}
}

func TestLegacyEnv(t *testing.T) {
	load := func(t *testing.T, ini string, vars map[string]string, args ...string) legacyConfig {
		t.Helper()
		cfg, _, err := Load[legacyConfig](inputs(t, ini, vars, args...))
		require.NoError(t, err)
		return cfg
	}
	t.Run("reads the legacy names in order", func(t *testing.T) {
		cfg := load(t, "", map[string]string{"OLD_GATEWAY_URL": "old", "AI_GATEWAY_TIMEOUT": "5s"})
		require.Equal(t, "old", cfg.Gateway.URL)
		require.Equal(t, 5*time.Second, cfg.Gateway.Timeout)
		cfg = load(t, "", map[string]string{"OLD_GATEWAY_URL": "old", "AI_GATEWAY_URL": "ai"})
		require.Equal(t, "ai", cfg.Gateway.URL)
	})
	t.Run("ranks below the field's own variable and cfg properties, above the file", func(t *testing.T) {
		vars := map[string]string{"AI_GATEWAY_URL": "legacy"}
		require.Equal(t, "legacy", load(t, "[app.gateway]\nurl = file\n", vars).Gateway.URL)
		vars["GF_PLUGIN_APP_GATEWAY_URL"] = "current"
		require.Equal(t, "current", load(t, "", vars).Gateway.URL)
		delete(vars, "GF_PLUGIN_APP_GATEWAY_URL")
		require.Equal(t, "flag", load(t, "", vars, "cfg:app.gateway.url=flag").Gateway.URL)
		require.Equal(t, "legacy", load(t, "", vars, "cfg:default.app.gateway.url=low").Gateway.URL)
	})
	t.Run("rejects names that collide or are not variable names", func(t *testing.T) {
		type collide struct {
			A string `legacyEnvVar:"SAME"`
			B string `legacyEnvVar:"SAME"`
		}
		_, _, err := Load[collide](inputs(t, "", nil))
		require.ErrorContains(t, err, "both map to SAME")
		type sdk struct {
			A string `legacyEnvVar:"GF_PLUGIN_LOG_LEVEL"`
		}
		_, _, err = Load[sdk](inputs(t, "", nil))
		require.ErrorContains(t, err, "invalid legacy variable")
		type shared struct {
			A string `legacyEnvVar:"GF_API_ACCESS_ROUTER_URL"`
		}
		_, _, err = Load[shared](inputs(t, "", nil))
		require.ErrorContains(t, err, "both map to GF_API_ACCESS_ROUTER_URL")
		type bad struct {
			A string `legacyEnvVar:"not-a-name"`
		}
		_, _, err = Load[bad](inputs(t, "", nil))
		require.ErrorContains(t, err, "invalid legacy variable")
	})
	t.Run("the template names them", func(t *testing.T) {
		var out bytes.Buffer
		require.NoError(t, Defaults[legacyConfig](&out))
		require.Contains(t, out.String(), "Also read from AI_GATEWAY_URL, OLD_GATEWAY_URL")
	})
}
