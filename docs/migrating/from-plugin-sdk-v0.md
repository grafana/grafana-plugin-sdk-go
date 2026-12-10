# From plugin SDK v0 to v3

For plugins built on `github.com/grafana/grafana-plugin-sdk-go` v0, which serves plugin protocol v2.
Start with [the steps every port follows](README.md): plan first, and report what is missing.

## What changes

In v0, the `backend` package puts hand-written types and a middleware chain between the wire and the
plugin. In v3, handlers take and return the generated `grafana.plugin.v3` protobuf messages
(`genproto/pluginv3`), and cross-cutting behaviour such as tracing, metrics, panic recovery and
authentication runs as gRPC interceptors in `plugin.Run`.

The other changes follow from that and from multi-tenant serving:

- **No `PluginContext`.** A request carries its settings object as its `resource`, whose namespace
  names the tenant. The caller's identity is in the `context.Context`. There is no `OrgID`.
- **No instance management.** One handler serves every tenant, and gets the settings on each request.
- **No `GrafanaConfig` or `UserAgent`.** Process configuration comes from environment variables.
- **`CallResource` becomes `CallRoute`**, and **`QueryData` becomes `QueryChunkedData`**.

## What you can port today

| Plugin | State |
| --- | --- |
| App with `CallResource` and `CheckHealth` handlers | Ready. Serve the handlers through `backend/v0adapter` (below). |
| App that also uses grafana-app-sdk | Ready. Follow [From grafana-app-sdk](from-app-sdk.md), and use `v0adapter` for the v2 handlers. |
| Datasource | Not yet. v3 does not serve the Data, Stream and Diagnostics services to datasources, and the handler contracts on the generated types are not written. Write the plan and report the gaps; port the parts that do not depend on serving (frames, HTTP client, logging) only if the maintainers ask for it. |

Grafana must also call the v3 services. Today it forwards app `resources` calls to `CallRoute` only
with [grafana#140081](https://github.com/grafana/grafana/pull/140081), and does not call v3
`CheckHealth` yet, so a ported app's health check reports "not implemented".

## Apps: keep the v2 handlers with v0adapter

`v0adapter` serves v2-style handlers through v3. Its request and response types mirror v0's `backend`
types, so handler code usually changes only its imports.

```go
import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/v0adapter"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

func main() {
	if err := plugin.Run(provider); err != nil {
		os.Exit(1)
	}
}

// In the app.Provider's NewApp:
return v0adapter.Wrap(a, v0adapter.Options{
	CallResourceHandler: h, // or v0adapter.HTTPResources(mux) in place of httpadapter.New
	CheckHealthHandler:  h,
}), nil
```

- `CallResource` handlers keep their paths. Grafana sends the settings' `resources` subresource to
  `CallRoute`, and the adapter serves it with the handler.
- The adapter rebuilds a `PluginContext` from the request: the namespace, and `AppInstanceSettings`
  from the settings object (`JSONData` from `spec.jsonData`, and for routes `DecryptedSecureJSONData`
  from the decrypted secure values; a health check's resource carries none). It has no `OrgID` and
  no `GrafanaConfig`; code that reads them has to change.
- `instancemgmt` is gone. If the plugin keeps per-instance state, key it by namespace.

[example-appsdktest-app](https://github.com/grafana/app-examples/pull/154) is a ported app that
keeps its v2 handlers this way.

## Where things moved

| v0 | v3 |
| --- | --- |
| `backend.Serve`, `app.Manage`, `datasource.Manage` | `plugin.Run(provider)`, where `provider` is an `app.Provider`. Datasources: not yet. |
| `backend/instancemgmt` | Removed. Get the settings from each request. |
| `backend.PluginContext` | Removed. `v0adapter` rebuilds one for app handlers. |
| `backend.CallResourceHandler` | `v0adapter.CallResourceHandler`, or routes in the app (`simple.AppConfig` custom routes) |
| `backend.CheckHealthHandler` | `v0adapter.CheckHealthHandler`, or `health.Check` in `App.HealthChecks` |
| `backend.QueryDataHandler` | `QueryChunkedData` on `pluginv3` types. Not served yet: report it. |
| `backend.StreamHandler` | `pluginv3.StreamServiceServer`. Not served yet: report it. |
| `NewTracingMiddleware`, the metrics middleware | Removed. `plugin.Run` traces and measures each call. |
| `backend.HandlerMiddleware` | Being replaced by gRPC interceptors. Report any middleware the plugin adds. |
| `backend/log` | `logging` |
| `backend/tracing.DefaultTracer()` | `otel.Tracer("<your package path>")` |
| Prometheus collectors on a custom registry | `metrics.Register` on `prometheus.DefaultRegisterer` |
| `backend/httpclient` | `backend/httpclient` |
| `settings.HTTPClientOptions(ctx)`, `ProxyOptions` | `backend/httpsettings`: `DataSourceOptions(ctx, s)`, `AppOptions(ctx, s)`, `ProxyOptions(ctx, s)`, `ProxyClient(ctx, s)` |
| `backend/auth` | `auth` |
| `backend.GrafanaConfig`, `backend.UserAgent` | Being removed. Report each value the plugin reads, so it gets an environment variable. |
| `GrafanaCfg.OpenFeature()`, `GrafanaCfg.FeatureToggles()`, `experimental/featuretoggles` | `featureflags.New()`, an OpenFeature client configured from the environment. It evaluates over OFREP at `GF_INSTANCE_OPENFEATURE_PROVIDER_URL`, else from an explicit `GF_INSTANCE_FEATURE_TOGGLES_ENABLE` list, else over OFREP at Grafana's `/ofrep/v1` under the API server URL. Call it at startup: it fails when the variables name more than one source, or an incomplete one. It is the only way to read feature toggles. The variable names are in `env` (`env.OpenFeatureProviderURL`, …, `env.FeatureTogglesEnable`). |
| Environment variable names (`backend/proxy`, `logging.PluginLogLevelEnv`, …) | `env`, which lists every variable the SDK reads. Read them with `env.Get` and `env.Lookup`. |
| `backend.GrafanaCfg`, `config.GrafanaCfg` | `backend.GrafanaCfg`, until it is removed with `PluginContext`. It has no `AppURL`, `PluginAppClientSecret` or `FeatureToggles`. |
| `httpsettings` forcing TLS 1.3 when Grafana enables `pluginsForceTls13` | Removed. Report it if the plugin needs TLS 1.3 only; it would come back as an environment variable. |
| `data` | `data`. Arrow is opt-in: import `data/arrow` only if the plugin needs it. |
| `build/buildinfo` | `buildinfo` |
| `github.com/grafana/grafana-plugin-sdk-go/build` (mage) | `github.com/grafana/grafana-plugin-sdk-go/tools/v3/build` |
| `experimental/status` | `backend/status` |
| `experimental/grafanaclient` | `grafanaclient` |
| `experimental/pluginschema`, `schemabuilder` | Removed. Describe the plugin's APIs in an AppManifest, written in CUE and generated with the v3 CLI. |
| Any other `experimental/...` package | Removed. Report it if the plugin needs it. |
| json-iterator, `GF_PLUGIN_JSON_V2` | `encoding/json/v2`. Output matches json-iterator except exponents -7 to -9 (`1e-7`) and the `\b`/`\f` escapes. |

## Things to watch for

- **Two SDKs in one binary.** v0 and v3 conflict at init, through any dependency. Shared libraries on
  v0 (`sqlds`, `grafana-aws-sdk`, `grafana-azure-sdk-go`, …) need v3 versions first. List them in the
  plan.
- **Tests.** `backend/handlertest` exists, but tests that build v0 request types or `PluginContext`
  need rewriting.
- **Do not port the middleware.** If the plugin wraps handlers with its own middleware, write down what
  it does and report it. v3 does that work in interceptors, or not at all.
