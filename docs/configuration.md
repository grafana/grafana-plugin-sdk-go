# Plugin process configuration

Declare settings in `plugin.config` in CUE or write a Go struct. Pass a constructor
that takes the struct to `plugin.Run`. The SDK loads the values, calls an optional
`Validate() error` method and then calls your constructor once. It configures the
logger, server and SDK clients separately.

## Generate the struct from CUE

Add `config` under the `plugin` root in `plugin.cue`. For example, the
[test app](../testapp/kinds/plugin.cue) declares a bounded integer and nested
runner settings.

```cue
plugin: config: {
    propertyX: int & >=0 & <=100 | *50
    watcher: intervalMinutes: int & >=1 & <=100 | *3
    reconciler: intervalMinutes: int & >=1 & <=100 | *10
}
```

Run the usual Go manifest generation step (`mage kinds` in this repository).
The generator writes `Config` in the same package as `LocalPluginManifest`.
Use it as the constructor argument.

```go
func Configure(cfg manifestdata.Config) (plugin.RunOpts, error) {
    interval := time.Duration(cfg.Watcher.IntervalMinutes) * time.Minute
    // Build the watcher with interval and return the plugin options.
}
```

`watcher.intervalMinutes` becomes `interval_minutes` in `[app.watcher]`.
Override it with `GF_PLUGIN_APP_WATCHER_INTERVAL_MINUTES=2` or
`cfg:app.watcher.interval_minutes=2`. The generated `Validate` method checks
the bounds after overrides. `--config-check` runs the same checks.

Use named fields, nested structs and `int`, `string` or `bool` leaves. Integer
bounds support `<`, `<=`, `>` and `>=`. Mark a scalar default with `*`. The
default must satisfy the remaining constraints. A field without a default is
required unless marked optional with `?`, which generates a pointer. Go
generation rejects unsupported constraints. Use a hand-written struct for
other types and custom validation.

`plugin.config` only affects generated Go code. It is omitted from
`plugin.api.json`. The top-level `config` in `config.cue` controls generation.

## Declare the struct in Go

```go
type Config struct {
    Endpoint string `required:"true"`
    Cache struct {
        TTL        time.Duration `default:"5m"`
        MaxEntries int           `default:"1000"`
    }
    Headers map[string]string
}

func New(cfg Config) (plugin.RunOpts, error) {
    // Use cfg.Endpoint, cfg.Cache.TTL and cfg.Headers to build your handlers.
    // Return the manifest, handlers and runners in plugin.RunOpts.
}

func main() {
    if err := plugin.Run(New); err != nil {
        logging.DefaultLogger.Error(err.Error())
        os.Exit(1)
    }
}
```

Use `func New(_ plugin.NoConfig) (plugin.RunOpts, error)` when the application
has no settings. See the [test app](../testapp/pkg/testapp/app.go) for a complete example.

Process settings apply to all tenants and change on restart. Continue to use the
request's resource for per-tenant app and datasource settings.

## Load settings outside plugin.Run

For in-process tests, pass the same constructor to `plugin.ConfigureDefaults`.
It infers the configuration type and validates field defaults without loading
application overrides. The test owns cleanup on success.

```go
opts, err := plugin.ConfigureDefaults(Configure)
require.NoError(t, err)
if opts.Close != nil {
    t.Cleanup(func() { require.NoError(t, opts.Close()) })
}
```

For required settings or explicit overrides, import
`github.com/grafana/grafana-plugin-sdk-go/v3/pluginconfig` and load the same struct
before calling the constructor directly.

```go
cfg, err := pluginconfig.Load[Config](pluginconfig.Sources{
    File: "custom.ini",
    Args: []string{"cfg:app.cache.ttl=20m"},
})
if err != nil {
    return plugin.RunOpts{}, err
}
return New(cfg)
```

Use `pluginconfig.Sources{}` for field defaults and environment overrides.
Set `Sources.Lookup` to supply your own environment. For tests that need only
field defaults, use `pluginconfig.Defaults[Config]()`. Both functions run validation,
so required fields still need values. Loading checks shared SDK settings without
installing them. Only `plugin.Run` applies them for the lifetime of the process.

## Set values

Pass `--config=custom.ini` to read an INI file. The file can contain Grafana,
SDK and application sections. The SDK reads a file only when given a path.

```ini
[plugin]
log_level = info

[app]
endpoint = https://example.com

[app.cache]
ttl = 10m

[app.headers]
X-Client-Name = example
```

From lowest to highest priority, values come from Go defaults, `cfg:default.*`
properties, the INI file, nonempty environment variables and `cfg:*` properties.
The last repeated property wins. Put flags before properties.

```sh
GF_PLUGIN_APP_CACHE_TTL=15m ./my-plugin --config=custom.ini \
  cfg:default.app.cache.max_entries=500 cfg:app.cache.ttl=20m
```

Here the TTL is 20 minutes. Environment names start with `GF_PLUGIN_APP_`.
Uppercase the path after `app.` and replace dots and hyphens with underscores.
The loader rejects two settings that map to the same variable.

## Share a Grafana custom.ini

When Grafana starts the plugin, use flat keys in Grafana's own INI file.
For a plugin with ID `example-app`, Grafana forwards the following keys as
`GF_PLUGIN_APP_ENDPOINT` and `GF_PLUGIN_APP_CACHE_TTL`.

```ini
[plugin.example-app]
app_endpoint = https://example.com
app_cache_ttl = 15m
```

The same flat keys work when the plugin reads this file directly. For example,
`instances_capacity` sets the default cache capacity and `log_level` sets the
plugin log level. Grafana forwards keys only from the exact plugin ID section.
For a file read directly with `--config`, you can also add nested sections.

```ini
[server]
http_port = 3000

[plugin.example-app.app.cache]
ttl = 20m

[plugin.example-app.api_access]
router_url = https://router.example.com

[plugin.example-app.instances]
capacity = 100
```

The SDK ignores the Grafana server section, unrelated keys in shared Grafana
sections and other plugins' application sections. It reads literal INI values.
Grafana's provider expressions such as `$__file{...}` require Grafana to resolve
them. A plugin with file access can read the whole file. Use Grafana's forwarding
when the file contains credentials the plugin should not receive.

Generated `manifestdata.Config` supplies the ID through `ConfigPluginID() string`.
For hand-written structs, implement that method or use the plugin ID embedded
by the SDK build. Direct callers of `pluginconfig.Load` can set `Sources.PluginID`.
The method takes precedence. With no ID, use the shared sections or the usual
environment variables. Instance managers also use the manifest ID at registration.

Within a source, a nested plugin setting wins over a flat plugin key, which wins
over a shared default. For example, `GF_PLUGIN_EXAMPLE_APP_APP_CACHE_TTL` wins
over `GF_PLUGIN_APP_CACHE_TTL`. Both override the INI file. A command-line
property such as `cfg:plugin.example-app.app.cache.ttl=30m` wins over both.
[Instance limits](instances.md#cache-settings) keep their own resource scopes.

Grafana also uses `GF_PLUGIN_APP_CLIENT_ID`, `GF_PLUGIN_APP_CLIENT_SECRET` and
`GF_PLUGIN_APP_PRIVATE_KEY` for external service credentials. Avoid these names
for unrelated fields. Use a nested section or a different `config` tag.

## Declare fields

- Exported fields use snake case. `MaxEntries` maps to `max_entries`. A nested
  struct defines a subsection. Use `config:"name"` to choose a stable key or
  section name and `config:"-"` to skip a field.
- Scalars support strings, booleans, integers, floats, Go durations, comma-separated
  `[]string` and types implementing `encoding.TextUnmarshaler`. A pointer to a
  scalar stays nil when absent.
- Use `default:"5m"` for a default and `required:"true"` or `config:"name,required"`
  for a required nonempty value. Use `Validate() error` for constraints across fields.
- A `map[string]string` holds arbitrary keys. Declare keys in the file or with
  properties. Environment overrides apply to those keys. The SDK never enumerates
  unrelated environment variables.
- Unknown application section keys and unknown command-line properties fail startup. The SDK reports the key and
  source for conversion errors. Keep values out of validation errors.

## Common settings

The SDK maps the following sections to [existing environment names](../env/env.go).
The [binding table](../internal/pluginconfig/common.go) lists each mapping.

| Section | Keys |
| --- | --- |
| `plugin` | `log_level`, `server_address`, `admin_address`, `admin_pprof`, `server_shutdown_timeout`, `target` |
| `plugin.instances`, `plugin.<id>.instances` | [Instance cache](instances.md#cache-settings) `capacity`, `ttl`, `idle_timeout`. Append `.<resource>.<group>` to either section to target one manager. |
| `api_access` | `router_url`, `ca_file`, `insecure_tls`, `cap_token`, `token_exchange_url`, `bearer_token` |
| `auth` | `jwks_url`, `jwks` |
| `profiling` | `enabled`, `port`, `block_rate`, `mutex_rate` |
| `tracing` | `address`, `propagation`, `sampler_type`, `sampler_param`, `sampler_remote_url` |
| `dataproxy` | `response_limit` |
| `secure_socks_datasource_proxy` | Grafana’s `enabled` or the SDK’s `server_enabled`, proxy and certificate settings |

`plugin.WithTargets` takes priority over `plugin.target`. The host still supplies
plugin identity, development authentication bypass and feature flag configuration.
Use `featureflags.New` to evaluate flags.

The remaining environment inputs are the legacy profiler switches, plugin version,
development authentication bypass, OpenFeature settings and the host toggle list.
The SDK also constructs names for standalone addresses, application settings
and instance limits. These prefixes do not cause an environment scan.

The default logger reads its initial level at package initialization. Each
`plugin.Run` applies the resolved level before construction and restores the
previous level after cleanup. Custom loggers keep their own level.

One `plugin.Run` owns the common settings for the process through cleanup.
The SDK leaves the OS environment unchanged. In-process hosts calling a constructor
directly supply their own values. Calling `opts.Run()` on built options skips
application loading and uses the environment for common settings.

## Inspect configuration

```sh
./my-plugin --config-defaults
./my-plugin --config-check --config=custom.ini
```

The first command prints an INI template with application defaults and commented
instance settings. Code defaults supplied during registration stay in effect. The second
checks loading and application validation. Neither constructs the plugin or
starts services. Client connections and serving checks happen at startup.
