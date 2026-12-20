# Plugin process configuration

Declare a Go struct for the settings your application needs. Pass a constructor
that takes that struct to `plugin.Run`. The SDK loads the values, calls an optional
`Validate() error` method and then calls your constructor once. It configures the
logger, server and SDK clients separately.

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

Tests, tools and in-process hosts can import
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

Pass a plugin-specific INI file with `--config=custom.ini`. The SDK reads a file
only when given a path. The file can contain both SDK and application sections.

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

When Grafana starts the plugin, use flat keys in Grafana's own INI file.
For a plugin with ID `example-app`, Grafana forwards the following keys as
`GF_PLUGIN_APP_ENDPOINT` and `GF_PLUGIN_APP_CACHE_TTL`.

```ini
[plugin.example-app]
app_endpoint = https://example.com
app_cache_ttl = 15m
```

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
- Unknown file keys and properties fail startup. The SDK reports the key and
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
| `secure_socks_datasource_proxy` | Server, proxy and certificate settings |

`plugin.WithTargets` takes priority over `plugin.target`. The host still supplies
plugin identity, development authentication bypass and feature flag configuration.
Use `featureflags.New` to evaluate flags.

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
