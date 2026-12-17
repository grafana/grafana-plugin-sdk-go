# From plugin SDK v0 to v3

For plugins built on `github.com/grafana/grafana-plugin-sdk-go` v0, which serves plugin protocol v2.
Start with [the steps every port follows](README.md): plan first, and report what is missing.

## What changes

In v0, the `backend` package puts hand-written types and a middleware chain between the wire and the
plugin. In v3, handlers take and return the generated `grafana.plugin.v3` protobuf messages
(`genproto/v3/plugin`), and cross-cutting behaviour such as tracing, metrics, panic recovery and
authentication runs as gRPC interceptors in `plugin.Run`.

The other changes follow from that and from multi-tenant serving:

- **No `PluginContext`.** A request carries its settings object as its `resource`, whose namespace
  names the tenant. The caller's identity is in the `context.Context`. There is no `OrgID`.
- **Resource runtimes.** `plugin.Config.WithResourceRuntime` caches handlers by parent resource revision. Register a `schema.GroupResource` to manage data, routes and health together; see [Resource runtimes](../resource-runtime.md).
- **No `GrafanaConfig` or `UserAgent`.** Process configuration comes from environment variables.
- **`CallResource` becomes `CallRoute`**, and **`QueryData` becomes `QueryChunkedData`**.

## What you can port today

| Plugin | State |
| --- | --- |
| App with `CallResource` and `CheckHealth` handlers | Ready. Move the handlers to v3 routes and health checks (below). |
| App that also uses grafana-app-sdk | Ready. Follow [From grafana-app-sdk](from-app-sdk.md), and move the v2 handlers as below. |
| Datasource | Register DataQuery and CheckHealth handlers on the generated types. Stream has no v3 service yet; report any dependency on it. |

Grafana must also call the v3 services. Today it forwards app `resources` calls to `CallRoute` only
with [grafana#140081](https://github.com/grafana/grafana/pull/140081), and does not call v3
`CheckHealth` yet, so a ported app's health check reports "not implemented".

## Apps: move the v2 handlers

v3 has no adapter for v2-style handlers. Each one moves to the v3 call that replaces it.

- **`CallResource` becomes a route.** Grafana sends the settings' `resources` subresource to
  `CallRoute`. An app that already has an `http.Handler` (for example the mux it passed to
  `httpadapter.New`) registers `routes.NewRouteHandler(handler)` as `Config.Handlers.RouteHandler`. The handler sees the full URL, including
  `/apis/{group}/{version}`. `routes.RequestFromContext(ctx)` returns the original `CallRouteRequest`, including the namespace and parent settings
  object (`GetResource()`) and its decrypted secure values; `types.AuthInfoFrom(ctx)` has the caller.
- **`CheckHealth` takes the generated types.** Set `Config.Handlers.Health` to your handler, or wrap a function with `plugin.HealthCheckFunc`. The request's `resource` is the settings object; it carries
  no decrypted secure values.
- **There is no `PluginContext`.** Read the namespace and settings from the request. There is no
  `OrgID` and no `GrafanaConfig`; code that reads them has to change.
- Move per-instance construction to a `plugin.ResourceRuntimeFactory`. Return shared handlers and one cleanup function, and pass the factory to `plugin.Config.WithResourceRuntime`, which wires `Config.Close`.

Until every caller uses the v3 calls, an app can serve its v2 handlers too: `Config.Services`
registers plugin SDK v0's services on the plugin's gRPC server. The server traces and recovers
those calls but checks tokens only on v3 calls, so the v2 handlers check their own (v0's
`X-Access-Token` header, with `auth.NewRequestAuthenticator(authentication).AuthenticateHeader`).
grafana-app-sdk's `plugin.WithAppFunc` does this.

## Where things moved

| v0 | v3 |
| --- | --- |
| `backend.Serve`, `app.Manage`, `datasource.Manage` | `plugin.RunConfig(plugin.Config{...})` with explicit handlers. |
| `backend/instancemgmt` | `plugin.Config.WithResourceRuntime`, keyed by parent identity and revision. |
| `backend.PluginContext` | Removed. The request carries the namespace and the settings object. |
| `backend.CallResourceHandler` | `Config.Handlers.RouteHandler`, optionally using `routes.NewRouteHandler(http.Handler)` |
| `backend.CheckHealthHandler` | `Config.Handlers.Health` |
| `backend.QueryDataHandler` | `Config.Handlers.DataQuery`, implementing `pluginproto.DataServiceServer`. |
| `backend.StreamHandler` | No v3 service yet: report it. |
| `NewTracingMiddleware`, the metrics middleware | Removed. `plugin.Run` traces and measures each call. |
| `backend.HandlerMiddleware`, `backend.Handler`, `BaseHandler` | Removed. Cross-cutting work is a gRPC interceptor in `plugin.Run`. Report any middleware the plugin adds. |
| `backend/log` | `logging` |
| `backend/tracing.DefaultTracer()` | `otel.Tracer("<your package path>")` |
| Prometheus collectors on a custom registry | `metrics.Register` on `prometheus.DefaultRegisterer` |
| `backend/httpclient` | `backend/httpclient` |
| `settings.HTTPClientOptions(ctx)`, `ProxyOptions` | `backend/httpsettings`: `Options(req.GetResource())`, `ProxyOptions(resource)`, `ProxyClient(resource)`. HTTP settings, including `basicAuth` and `basicAuthUser`, live in `spec.jsonData`; passwords, TLS material and custom header values come from `ResourceObject.decrypted_secure_values`. The secure socks proxy client configuration comes from the `GF_SECURE_SOCKS_DATASOURCE_PROXY_*` variables, including the `_VAL` ones that hold the certificates themselves. |
| `backend/auth` | `auth` |
| `backend.GrafanaConfig`, `backend.UserAgent`, `backend/useragent` | Removed. The response limit is `GF_DATAPROXY_RESPONSE_LIMIT`, the proxy settings are `GF_SECURE_SOCKS_DATASOURCE_PROXY_*`, and outbound requests send `Grafana <plugin>/<version>` as their user agent. Report any other value the plugin reads (such as the SQL row limit), so it gets an environment variable. |
| `GrafanaCfg.OpenFeature()`, `GrafanaCfg.FeatureToggles()`, `experimental/featuretoggles` | `featureflags.New()`, an OpenFeature client configured from the environment. It evaluates over OFREP at `GF_INSTANCE_OPENFEATURE_PROVIDER_URL`, else from an explicit `GF_INSTANCE_FEATURE_TOGGLES_ENABLE` list, else over OFREP at Grafana's `/ofrep/v1` under the API server URL. Call it at startup: it fails when the variables name more than one source, or an incomplete one. It is the only way to read feature toggles. The variable names are in `env` (`env.OpenFeatureProviderURL`, …, `env.FeatureTogglesEnable`). |
| Environment variable names (`backend/proxy`, `logging.PluginLogLevelEnv`, …) | `env`, which lists every variable the SDK reads. Read them with `env.Get` and `env.Lookup`. |
| `httpsettings` forcing TLS 1.3 when Grafana enables `pluginsForceTls13` | Removed. Report it if the plugin needs TLS 1.3 only; it would come back as an environment variable. |
| `data` | `data`. Arrow is opt-in: import `data/arrow` only if the plugin needs it. |
| `build/buildinfo` | `buildinfo` |
| `github.com/grafana/grafana-plugin-sdk-go/build` (mage) | `github.com/grafana/grafana-plugin-sdk-go/tools/v3/build` |
| `experimental/status`, `backend/status` | `backend` error-source helpers (`InitErrorSource`, `ErrorSourceFromContext`, `WithErrorSource`) |
| `experimental/grafanaclient` | `grafanaclient` |
| `experimental/pluginschema`, `schemabuilder` | Removed. Describe the plugin's APIs in an AppManifest, written in CUE and generated with the v3 CLI. |
| Any other `experimental/...` package | Removed. Report it if the plugin needs it. |
| json-iterator, `GF_PLUGIN_JSON_V2` | `encoding/json/v2`. Output matches json-iterator except exponents -7 to -9 (`1e-7`) and the `\b`/`\f` escapes. |

## Things to watch for

- **Two SDKs in one binary.** v0 and v3 conflict at init, through any dependency. Shared libraries on
  v0 (`sqlds`, `grafana-aws-sdk`, `grafana-azure-sdk-go`, …) need v3 versions first. List them in the
  plan.
- **Tests.** Tests that build v0 request types, `PluginContext` or use `backend/handlertest` need
  rewriting on the generated types. `plugin/plugintest` calls v3 handlers as a host does.
- **Do not port the middleware.** If the plugin wraps handlers with its own middleware, write down what
  it does and report it. v3 does that work in interceptors, or not at all.
