# Plugin process configuration

Call `plugin.Run(Configure)` from `main`. Declare application settings in
`plugin.config` in CUE or write a Go struct. The SDK infers the type from
`Configure`, loads the settings and runs `Validate() error` if present. It then
calls `Configure` once to build the handlers and runners. SDK clients read shared
settings automatically.

```go
func main() {
    if err := plugin.Run(Configure); err != nil {
        logging.DefaultLogger.Error(err.Error())
        os.Exit(1)
    }
}
```

`Configure` is a convention. When it lives in another package, pass the function
directly, as in [`plugin.Run(testapp.Configure)`](../testapp/pkg/main.go).

## Generate the struct from CUE

Add `config` under the `plugin` root in `plugin.cue`. For example, the
[test app](../testapp/kinds/plugin.cue) declares a bounded integer and nested
runner settings.

```cue
import "time"

plugin: config: {
    propertyX: int & >=0 & <=100 | *50
    watcher: interval: time.Duration | *"5m"
    reconciler: interval: time.Duration | *"10m"
}
```

Run the usual Go manifest generation step (`mage kinds` in this repository).
The generator writes `Config` in the same package as `LocalPluginManifest`.
This excerpt uses the [test app’s ticker](../testapp/pkg/testapp/ticker.go).
See [Configure](../testapp/pkg/testapp/app.go) for the handlers and instance registration.

```go
func Configure(cfg manifestdata.Config) (plugin.RunOpts, error) {
    return plugin.RunOpts{
        Manifest: manifestdata.LocalPluginManifest(),
        Runnables: []plugin.Runnable{
            newTicker("watcher", cfg.Watcher.Interval),
            newTicker("reconciler", cfg.Reconciler.Interval),
        },
    }, nil
}
```

`watcher.interval` becomes a Go `time.Duration`. Set `interval = 90s` in
`[app.watcher]` or pass `cfg:app.watcher.interval=90s`. When Grafana launches the
test app, set `app_watcher_interval = 90s` under `[plugin.testapp-app]`.
Use Go duration syntax such as `250ms`, `5m` or `1h30m`. Generation checks
duration defaults. The loader parses overrides before calling `Configure`.

`--config-check` checks duration syntax and generated integer bounds. Duration
values can be zero or negative. The test app checks that its ticker intervals
are positive in `Configure`, which runs only during startup.

Use named fields, nested structs and `int`, `string`, `bool` or `time.Duration`
leaves. Integer
bounds support `<`, `<=`, `>` and `>=`. Mark a scalar default with `*`. The
default must satisfy the remaining constraints. A field without a default is
required unless marked optional with `?`, which generates a pointer. Go
generation rejects unsupported constraints. Use a hand-written struct for
other types and custom validation.

`plugin.config` only affects generated Go code. It is omitted from
`plugin.api.json`. The top-level `config` in `config.cue` controls generation.

## Declare the struct in Go

Suppose `weather-datasource` fetches a forecast from a weather service.
The plugin author defines how often to refresh the forecast and how many
days to request.

```go
type Config struct {
    Endpoint string `required:"true"`
    Forecast struct {
        RefreshInterval time.Duration `default:"5m"`
        MaxDays         int           `default:"7"`
    }
    Headers map[string]string
}

func (Config) ConfigPluginID() string { return "weather-datasource" }

func Configure(cfg Config) (plugin.RunOpts, error) {
    return plugin.RunOpts{
        Manifest: manifestdata.LocalPluginManifest(),
        Handlers: newHandlers(cfg.Endpoint, cfg.Forecast.RefreshInterval, cfg.Forecast.MaxDays, cfg.Headers),
    }, nil
}
```

The optional `ConfigPluginID` method selects settings for `weather-datasource`. Generated
config types already provide it. Here `newHandlers` is an application helper
that returns `plugin.Handlers`.
For a plugin that uses only shared SDK settings, use
`func Configure(_ plugin.StandardConfig) (plugin.RunOpts, error)`.
The struct is empty because the SDK applies shared settings automatically.

Process settings apply to all tenants and change on restart. Continue to use the
request's resource for per-tenant app and datasource settings.

## Load settings outside plugin.Run

For in-process tests where defaults suffice, pass `Configure` to
`plugin.ConfigureDefaults`. It infers the type and validates defaults without loading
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
before calling `Configure` directly. For the Go example, supply the required
endpoint in the file or through `GF_PLUGIN_WEATHER_DATASOURCE_APP_ENDPOINT`.

```go
cfg, err := pluginconfig.Load[Config](pluginconfig.Sources{
    File: "custom.ini",
    Args: []string{"cfg:plugin.weather-datasource.app.forecast.refresh_interval=20m"},
})
if err != nil {
    return plugin.RunOpts{}, err
}
return Configure(cfg)
```

When calling `Configure` directly, the caller owns any returned `Close` function,
including on error. With `plugin.Run`, return partially built options alongside
the error so the SDK can run cleanup.

Use `pluginconfig.Sources{}` for field defaults and environment overrides.
Set `Sources.Lookup` to supply your own environment. For tests that need only
field defaults, use `pluginconfig.Defaults[Config]()`. Both functions run validation,
so required fields still need values. Loading checks shared SDK settings without
installing them. Only `plugin.Run` applies them for the lifetime of the process.

## Set values

Pass `--config=custom.ini` to read an INI file. The file can contain Grafana,
SDK and application sections. The SDK reads a file only when given a path. A program
that defines its own `-config` flag keeps it, and the SDK then reads no file.

```ini
[plugin]
log_level = info

[app]
endpoint = https://weather.example.com

[app.forecast]
refresh_interval = 10m

[app.headers]
X-Client-Name = weather-datasource
```

From lowest to highest priority, values come from Go defaults, `cfg:default.*`
properties, the INI file, nonempty environment variables and `cfg:*` properties.
The last repeated property wins. Put flags before properties.

The following inputs all set `Config.Forecast.RefreshInterval`, a field
declared by `weather-datasource`. The unscoped forms apply only to plugins
that declare the same field path.

| Input | Example |
| --- | --- |
| Plugin-specific INI | `refresh_interval = 15m` under `[plugin.weather-datasource.app.forecast]` |
| Plugin-specific environment | `GF_PLUGIN_WEATHER_DATASOURCE_APP_FORECAST_REFRESH_INTERVAL=15m` |
| Plugin-specific command line | `cfg:plugin.weather-datasource.app.forecast.refresh_interval=15m` |
| Unscoped INI | `refresh_interval = 15m` under `[app.forecast]` |
| Unscoped environment | `GF_PLUGIN_APP_FORECAST_REFRESH_INTERVAL=15m` |
| Unscoped command line | `cfg:app.forecast.refresh_interval=15m` |

The scoped name uses `GF_PLUGIN_`, the normalized plugin ID (`WEATHER_DATASOURCE`),
then the application path (`APP_FORECAST_REFRESH_INTERVAL`). Uppercase the path and replace
dots and hyphens with underscores. The loader rejects fields that map to
the same environment name.

```sh
GF_PLUGIN_WEATHER_DATASOURCE_APP_FORECAST_REFRESH_INTERVAL=15m ./my-plugin --config=custom.ini \
  cfg:default.app.forecast.max_days=3 cfg:plugin.weather-datasource.app.forecast.refresh_interval=20m
```

The final property sets the forecast refresh interval to 20 minutes.

## Share a Grafana custom.ini

When Grafana starts the plugin, use flat keys in Grafana's own INI file.
Grafana selects the section for `weather-datasource` before launching it, then forwards
the following keys as `GF_PLUGIN_APP_ENDPOINT` and `GF_PLUGIN_APP_FORECAST_REFRESH_INTERVAL`
to that process. The forwarded names omit the plugin ID.

```ini
[plugin.weather-datasource]
app_endpoint = https://weather.example.com
app_forecast_refresh_interval = 15m
```

The same flat keys work when the plugin reads this file directly. For example,
`instances_capacity` sets the default cache capacity and `log_level` sets the
plugin log level. Grafana forwards each key as `GF_PLUGIN_<KEY>`: `target` arrives as
`GF_PLUGIN_TARGET`, which `GF_APP_TARGET` overrides, and `profiling_enabled` as
`GF_PLUGIN_PROFILING_ENABLED`. Grafana forwards keys only from the exact plugin ID section.
When reading the file directly with `--config`, the plugin can also use nested
sections. Add these to the previous example to override the refresh interval.

```ini
[server]
http_port = 3000

[plugin.weather-datasource.app.forecast]
refresh_interval = 20m

[plugin.weather-datasource.api_access]
router_url = https://router.example.com

[plugin.weather-datasource.instances]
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
over a shared default. For example, `GF_PLUGIN_WEATHER_DATASOURCE_APP_FORECAST_REFRESH_INTERVAL` wins
over `GF_PLUGIN_APP_FORECAST_REFRESH_INTERVAL`. Both override the INI file. A command-line
property such as `cfg:plugin.weather-datasource.app.forecast.refresh_interval=30m` wins over both.
[Instance limits](instances.md#cache-settings) keep their own resource scopes.

Grafana also uses `GF_PLUGIN_APP_CLIENT_ID`, `GF_PLUGIN_APP_CLIENT_SECRET` and
`GF_PLUGIN_APP_PRIVATE_KEY` for external service credentials. Avoid these names
for unrelated fields. Use a nested section or a different `config` tag.

## Declare fields

- Exported fields use snake case. `MaxDays` maps to `max_days`. A nested
  struct defines a subsection. Use `config:"name"` to choose a stable key or
  section name and `config:"-"` to skip a field. A name uses only lowercase letters,
  digits and underscores, so the INI key and the variable name agree.
- An embedded struct's fields belong to the parent section, as in `encoding/json`:
  embedding `Gateway` in `Config` reads `[app] url`, not `[app.gateway] url`. Name the
  field, as in `Gateway Gateway`, or tag it `config:"gateway"` to keep a subsection.
  Two fields with the same key fail startup.
- Scalars support strings, booleans, integers, floats, Go durations, comma-separated
  `[]string` and types implementing `encoding.TextUnmarshaler`. A pointer to a
  scalar stays nil when absent.
- Use `default:"5m"` for a default and `required:"true"` or `config:"name,required"`
  for a required nonempty value. Use `Validate() error` for constraints across fields.
- A `map[string]string` holds arbitrary keys. Declare keys in the file or with
  properties. Environment overrides apply to those keys. The SDK never enumerates
  unrelated environment variables.
- Use `legacyEnvVar:"AI_GATEWAY_URL"` for a field the plugin read from another variable
  before, such as an app-sdk app's `os.Getenv("AI_GATEWAY_URL")`. List several names
  with commas; the first one set wins. They rank below the field's own variables and
  `cfg:` properties, and above the INI file. Each use logs a warning that names the
  field's own variable. In CUE, `url: string @legacyEnvVar("AI_GATEWAY_URL")` generates the
  tag. A legacy name must not be one the SDK or another field reads.
- Unknown application section keys, unknown `app_` and `instances_` keys under
  `[plugin.<id>]` and unknown command-line properties fail startup. The SDK reports the key and source for conversion errors. Keep values out of validation errors.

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

`logging.DefaultLogger` and `logging.New()` write to stderr. At startup, the
SDK checks for Grafana's go-plugin handshake cookie. With the cookie, logs
use the JSON format Grafana reads and default to debug level. Direct launches,
including the dev server, use standard slog text and default to info level.

Set `GF_PLUGIN_LOG_LEVEL` to override the initial level. Each `plugin.Run`
applies the resolved `plugin.log_level` to the default logger and its children
before construction and restores the previous level after cleanup.
`logging.New()` captures the level when called. Custom loggers keep their own level.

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
