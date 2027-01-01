# From plugin SDK v0 to v3

For plugins built on `github.com/grafana/grafana-plugin-sdk-go` v0, which serves plugin protocol v2.
Start with [the steps every port follows](README.md): plan first, and report what is missing.

## Start with the migration check

The check changes nothing. It lists every use of plugin SDK v0, and of grafana-app-sdk if the plugin
also uses it, with where each goes in v3, what v3 does not have, and the modules that have to move
first. Run it outside the plugin's module graph, at the v3 version you will require. Moving a v0
plugin needs `v3.0.0-alpha.8` or a later version:

```sh
go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> \
  migrate --check ./...
```

Its verdict is `blocked` when a dependency such as `sqlds` still takes v0 types, or when the plugin
uses streams, which v3 does not serve yet, and otherwise `ready`. A plugin that also uses
grafana-app-sdk gets that SDK's verdicts too. The port moves it to v3 alone, and keeps app-sdk only
where the report names a fallback.

To start the port, run it without `--check`, on a clean working tree:

```sh
go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> \
  migrate ./...
```

It rewrites the plugin's own files:

- Import paths, such as `backend/log` to `logging` and `data` to v3's `data`. The names v3's
  `backend` keeps, such as `DataResponse`, move to it; the rest keep the v0 import.
- A plugin with a `plugin.json` and no CUE sources gets a `kinds` package to generate from: the
  app's `Settings` kind, or the data source's `DataSource` kind, with the routes `plugin.json`
  declares, in `kinds/plugin.cue` (see [Plugin kinds](#plugin-kinds)).
- `app.Manage(id, factory, app.ManageOpts{})` and `datasource.Manage` become `plugin.Run(configure)`.
  `configure` registers the factory for the settings resource with `opts.ManageInstances`: the app's
  `app` resource in the group named by its ID, or a data source's `datasources` in
  `<id>.datasource.grafana.app`. A factory held in a variable moves into `configure`, which
  sets `Manifest` to the generated `manifestdata.PluginManifest()`.
- Each function that returns `(instancemgmt.Instance, error)` returns `(plugin.Instance, error)`. Its
  settings parameter becomes the settings object, `*pluginproto.ResourceObject`. A read of
  `JSONData` becomes `backend.SettingsJSONData(settings)`, and `DecryptedSecureJSONData` becomes
  `GetDecryptedSecureValues()`. `return x, nil` returns a
  `plugin.Instance` with `CallRoute`, `CheckHealth` and `QueryChunkedData` set to `x` for the v0
  methods `x` has, and `Close` calling `x.Dispose()` (see [Startup and instance
  cleanup](#startup-and-instance-cleanup)). `return newX(settings)`, where `newX` returns
  `(*X, error)`, returns the error first, and then a `plugin.Instance` with the handlers of `*X`.
- A parameter, result, field or variable with a factory's type, such as `app.InstanceFactoryFunc`,
  becomes a `plugin.InstanceFactoryFunc`.
- A function of the plugin with a settings parameter, such as one that parses the settings, takes
  the settings object too. A call that passes `&settings` passes the object as it is.
  `settings.HTTPClientOptions(ctx)` becomes `httpsettings.Options(settings)`, and `ProxyClient(ctx)`
  and `ProxyOptionsFromContext(ctx)` become `httpsettings.ProxyClient` and `httpsettings.ProxyOptions`.
- `httpadapter.New(mux)` becomes `routes.NewHandler(mux)`, `log.DefaultLogger.FromContext(ctx)`
  becomes `WithContext(ctx)`, and calls of `backend.SetupPluginEnvironment` go. A
  `backend.CallResourceHandler` field that is only set to `httpadapter.New(…)` becomes a
  `pluginproto.RouteServiceServer`: embedded, it gives the type `CallRoute`.
- A `CheckHealth` method that does not read its request, and returns `backend.CheckHealthResult`
  literals, takes and returns v3's `CheckHealthRequest` and `CheckHealthResponse`. The assertions
  `var _ backend.CallResourceHandler = …` and `var _ backend.CheckHealthHandler = …` then name the
  v3 interfaces.

Above each declaration with uses to change by hand, it writes a `// TODO(v3):` comment that says what
to do: the handlers that still take v0 types, `PluginContext`, writes of `JSONData`, and the settings schema in `kinds/plugin.cue`. Review the diff, work through the comments, then run the check again.

## What changes

In v0, the `backend` package puts hand-written types and a middleware chain between the wire and the
plugin. In v3, handlers take and return the generated `grafana.plugin.v3` protobuf messages
(`genproto/v3/plugin`), and cross-cutting behaviour such as tracing, metrics, panic recovery and
authentication runs as gRPC interceptors in `plugin.Run`.

The other changes follow from that and from multi-tenant serving:

- **No `PluginContext`.** A request carries its settings object as its `resource`, whose namespace
  names the tenant. The caller's identity is in the `context.Context`. There is no `OrgID`.
- **Instances.** `plugin.RunOpts.ManageInstances` caches handlers by parent resource revision. Register a `schema.GroupResource` to manage data, routes and health together; see [Instances](../instances.md).
- **No `GrafanaConfig` or `UserAgent`.** Declare [process settings](../configuration.md) in CUE or Go. The SDK loads INI files, environment variables and command-line properties.
- **`CallResource` becomes `CallRoute`**, and **`QueryData` becomes `QueryChunkedData`**.

## What you can port today

| Plugin | State |
| --- | --- |
| App with `CallResource` and `CheckHealth` handlers | Ready. Move the handlers to v3 routes and health checks (below). |
| App that also uses grafana-app-sdk | Ready. Follow [From grafana-app-sdk](from-app-sdk.md), and move the v2 handlers as below. |
| Datasource | Set `Handlers.QueryChunkedData` and `Handlers.CheckHealth` to handlers on the generated types. Streams have no v3 service yet, so a data source that uses them is blocked: report the dependency. |

Grafana must also call the v3 services. A Grafana version that supports them forwards an app's
`resources` calls to `CallRoute` and its health check to `CheckHealth` when the plugin is published
with a `plugin.api.json`. It calls the v2 services instead when the plugin does not serve the v3
one, and it validates the settings `spec` against the schema the plugin declares. Earlier versions
call only the v2 services, so a ported app's health check reports "not implemented". Grafana does not call
`QueryChunkedData` for data sources yet (see [the plan](../specs/v3-plan.md#datasource-queries)).

## Apps: move the v2 handlers

v3 has no adapter for v2-style handlers. Each one moves to the v3 call that replaces it.

- **`CallResource` becomes a route.** Grafana sends the settings' `resources` subresource to
  `CallRoute`. An app that already has an `http.Handler` (for example the mux it passed to
  `httpadapter.New`) registers `routes.NewHandler(handler)` as `RunOpts.Handlers.CallRoute`. The handler sees the full URL, including
  `/apis/{group}/{version}`. `routes.RequestFromContext(ctx)` returns the original `CallRouteRequest`, including the namespace and parent settings
  object (`GetResource()`) and its decrypted secure values; `types.AuthInfoFrom(ctx)` has the caller.
  To describe the routes in `plugin.api.json`, declare them on the Settings kind in CUE, or build
  them as go-restful services and name their package in the version's `goRestful` (see
  [Generate routes from go-restful](../plugin-manifest.md#generate-routes-from-go-restful)).
  For CUE routes, `config.codegen.goServerEnabled: true` generates an interface to implement and
  its HTTP bindings (see [Generate Go route servers](../plugin-manifest.md#generate-go-route-servers)).
- **`CheckHealth` takes the generated types.** Set `RunOpts.Handlers.CheckHealth` to your handler, or wrap a function with `plugin.CheckHealthHandlerFunc`. The request's `resource` is the settings object, with
  its decrypted secure values.
- **There is no `PluginContext`.** Read the namespace and settings from the request. There is no
  `OrgID` and no `GrafanaConfig`; code that reads them has to change.
- Move per-instance construction to a `plugin.InstanceFactoryFunc`. Return shared handlers and one cleanup function, and call `opts.ManageInstances(groupResource, factory)`, which wires `RunOpts.Close`. Set optional cache defaults on `opts.InstanceDefaults` with `plugin.InstanceConfig` before registration.

Move every v2 handler: a ported plugin serves only v3 calls. The deprecated
`RunOpts.RegisterGRPCServices` exists only for grafana-app-sdk's `plugin.WithAppFunc`, which serves
plugin SDK v0's services next to the v3 ones while app-sdk plugins move, and will be removed.

## Startup and instance cleanup

For both apps and datasources, call `plugin.Run(Configure)`, where `Configure`
takes a [generated or hand-written config](../configuration.md) struct or `plugin.StandardConfig` and
returns `(plugin.RunOpts, error)`. The SDK handles version, build info, config
checks and defaults before construction. It owns `RunOpts.Close`, including
when `Configure` returns an error.
Return the partially built options with that error so their registered cleanup runs.
Use `opts.Run()` when the configuration is already constructed.
Set `RunOpts.Manifest` to `manifestdata.PluginManifest()` or load `plugin.api.json`
with `manifestio.Load` or `manifestio.Read`. See the
[manifest guide](../plugin-manifest.md) for plugin ID and group requirements. For an existing app or data source plugin that does not yet ship `plugin.api.json`,
`manifestio.FromPluginJSON(pluginReader)`
converts its legacy definition. Append any additional AppManifest data to
`manifest.APIs` manually, then validate the result.
This is a temporary migration helper; callers must ensure that no
`plugin.api.json` is available. Never fall back after a modern manifest fails to load.
See [Plugin manifests](../plugin-manifest.md).

v0 discovers an instance's `Dispose()` method. v3 calls the `Instance.Close` callback
returned by the factory; it does not discover `Dispose()` on a handler. Wire existing
cleanup explicitly:

```go
return plugin.Instance{
    QueryChunkedData: ds,
    CheckHealth:      ds,
    Close: func() error {
        ds.Dispose()
        return nil
    },
}, nil
```

Here `ds` implements the generated data and health service interfaces. If it already has
`Close() error`, use `Close: ds.Close`. Cleanup runs after active requests finish.
`plugin.QueryChunkedDataHandlerFunc`, `plugin.CallRouteHandlerFunc` and
`plugin.CheckHealthHandlerFunc` adapt functions using the generated request and response types.
The query adapter requires the streaming `QueryChunkedData` signature; a v0 unary
`QueryData` function must be rewritten to send chunks.

### Plugin kinds

v3 generates the plugin's types, `plugin.api.json` and `manifestdata.PluginManifest()` from CUE.
For a plugin without CUE sources, `migrate` writes the `kinds` package from `plugin.json`. The
plugin the Go code serves is the one whose type matches its `Manage` call: in a project with an
app that includes a data source, the backend may be the data source's.

- `kinds/plugin.cue` declares the plugin's `id`, `title`, `description`, `version` and `server`,
  and its settings kind: for an app, a `Settings` kind with the resource `app` in the group named
  by its ID; for a data source, a `DataSource` kind in `<id>.datasource.grafana.app`. The schema
  is open, with a `TODO(v3)` comment: describe the settings that the plugin keeps in `jsonData`.
- Each proxy route in `plugin.json` becomes a route under `/proxy/<path>`, with its role, URL and
  headers in the `x-grafana-proxy` extension, and a variant with a trailing slash. A route with no
  method answers every method (`"*"`). A plugin with `"backend": true` also gets `/resources` and
  `/resources/{path:*}` for every method, as Grafana serves them today. Declare the routes the
  backend serves in their place once they are known.
- Templates in a route's URL, headers and URL parameters stay as written. Grafana runs them as it
  runs those of `plugin.json` routes: `.JsonData` is an app's Settings `spec` or a data source's
  `spec.jsonData`, and `.SecureJsonData` its decrypted secure values. A route's `reqAction` also
  stays in `x-grafana-proxy`, and Grafana checks it.
- Keep the routes in `plugin.json`. Grafana serves an app's proxy routes from `plugin.api.json`
  only with the `appplugins.handleProxyRequests` feature toggle, and a data source's proxy forwards
  with the routes of its `plugin.json`.
- Some routes get a `TODO(v3)` comment in place of a route:
  - a route with no `url`, which Grafana forwards nowhere and whose role and action it checks for
    no other call, such as the plugin's resources;
  - a method a CUE route cannot declare (HEAD, OPTIONS or TRACE). A path declares `"*"` only when
    one route forwards all its methods and no narrower route lies below it, since `"*"` would also
    take their HEAD requests. Otherwise it declares each method, and its OPTIONS is marked;
  - when Grafana would send a request to another route than the converted ones, as when
    `api/v1/special/*` comes before `api/*` and Grafana sends `api/v1/special` to `api/*`. Each
    route is then converted on its own: check the ones that match the request.
- `plugin.json`'s `iam.permissions`, the grants of the plugin's service account in v0, become
  `access.permissions` in `kinds/plugin.cue`: legacy IAM grants of the plugin's identity, with a
  `TODO(v3)` comment. Replace each with a grant in `access.kinds`, for an API the plugin calls as
  itself with `grafanaclient`, or in `access.delegated`, for one it calls for its caller, such as
  `{group: "folder.grafana.app", resource: "folders", actions: ["get", "list"]}`.
- `kinds/config.cue` writes Go code to `pkg/apis/` and `plugin.api.json` beside `plugin.json`.
- `Manage` takes the plugin ID. When it differs from the ID in `plugin.json`, `configure` registers
  the settings under the `plugin.json` ID, which Grafana uses, with a `TODO(v3)` comment.

Each other app or data source, such as a data source that the app includes, gets a CUE module of
its own in `kinds/<id>/`, which writes Go code to `pkg/apis/<id>/` and its `plugin.api.json`
beside its `plugin.json`. A project without a Go module generates `plugin.api.json` alone
(`codegen: goEnabled: false`).

Then generate each package:

```sh
go tool grafana-plugin-sdk generate --source kinds
go tool grafana-plugin-sdk generate --source kinds/<id>
```

### Datasource settings

The SDK supplies the shared `DataSource` spec, including the required `title` and optional
`url`. Declare plugin settings under `schema.spec.jsonData` only. Omit `schema` if you have
no custom settings. For example, the [test app](../../testapp/kinds/datasource.cue) adds a region.

```cue
datasourcev1: {
    kind: "DataSource"
    schema: spec: jsonData: {region?: string, [string]: _}
    query: {}
    health: {}
}
```

The spec requires a `jsonData` object, which can be empty. Declare secure keys separately with `secure`.

## Where things moved

| v0 | v3 |
| --- | --- |
| `backend.Serve`, `app.Manage`, `datasource.Manage` | `plugin.Run(Configure)`, where `Configure` takes a [generated or hand-written config](../configuration.md) struct or `plugin.StandardConfig` and returns `(plugin.RunOpts, error)` with explicit handlers. |
| `instancemgmt.InstanceDisposer.Dispose()` | Set `plugin.Instance.Close` explicitly in the factory. |
| `backend/instancemgmt` | `plugin.RunOpts.ManageInstances`, keyed by parent identity and revision. |
| `backend.PluginContext` | Removed. The request carries the namespace and the settings object. |
| `backend.CallResourceHandler` | `RunOpts.Handlers.CallRoute`, optionally using `routes.NewHandler(http.Handler)` |
| `backend.CheckHealthHandler` | `RunOpts.Handlers.CheckHealth` |
| `backend.QueryDataHandler` | `RunOpts.Handlers.QueryChunkedData`, implementing `pluginproto.DataServiceServer`. |
| `backend.StreamHandler` | No v3 service yet: the plugin is blocked until v3 has one. Report it. |
| `NewTracingMiddleware`, the metrics middleware | Removed. `plugin.Run` traces and measures each call. |
| `backend.HandlerMiddleware`, `backend.Handler`, `BaseHandler` | Removed. Cross-cutting work is a gRPC interceptor in `plugin.Run`. Report any middleware the plugin adds. |
| `backend/log` | `logging` |
| `backend/tracing.DefaultTracer()` | `otel.Tracer("<your package path>")` |
| Prometheus collectors on a custom registry | `metrics.Register` on `prometheus.DefaultRegisterer` |
| `backend/httpclient` | `backend/httpclient` |
| `settings.JSONData` | `backend.SettingsJSONData(resource)`: the spec of an app's Settings, which holds what v0 called `jsonData`, or the `spec.jsonData` of a DataSource. Decode it into the plugin's settings type, or decode `GetRaw()` into the type generated for the settings kind. |
| `settings.HTTPClientOptions(ctx)`, `ProxyOptions` | `backend/httpsettings`: `Options(req.GetResource())`, `ProxyOptions(resource)`, `ProxyClient(resource)`. HTTP settings, including `basicAuth` and `basicAuthUser`, are an app's Settings `spec` or a data source's `spec.jsonData`; passwords, TLS material and custom header values come from `ResourceObject.decrypted_secure_values`. Shared proxy settings come from `[secure_socks_datasource_proxy]` or `GF_SECURE_SOCKS_DATASOURCE_PROXY_*`. |
| `backend/auth` | `auth` |
| `backend.GrafanaConfig`, `backend.UserAgent`, `backend/useragent` | The SDK loads [shared settings](../configuration.md#common-settings), including `dataproxy.response_limit` and proxy settings. Outbound requests send `Grafana <plugin>/<version>` as their user agent. |
| `GrafanaCfg.PluginAppClientSecret`, the app's service-account token | `grafanaclient.New()`, made once in `Configure`. Pass each call the context of its request: in a handler the call acts as the caller, `auth.AsApp(ctx)` acts as the plugin in the request's namespace, and background work sets `auth.WithRequestNamespace` or uses `grafanaclient.WithAllNamespaces()`. The plugin holds no token. |
| `GrafanaCfg.AppURL()` | Nothing: v3 gives a backend no Grafana URL. Calls to Grafana's APIs go through `grafanaclient`, which needs none; move each legacy `/api/` call to its `/apis/` equivalent. A plugin that needs the URL for anything else, such as links it builds or a service of its own, is blocked until there is a multi-tenant way to get it. `migrate --check` reports each call as a blocker. |
| `GrafanaCfg.OpenFeature()`, `GrafanaCfg.FeatureToggles()`, `experimental/featuretoggles` | `featureflags.New()`, an OpenFeature client configured from the environment. It evaluates over OFREP at `GF_INSTANCE_OPENFEATURE_PROVIDER_URL`, else from an explicit `GF_INSTANCE_FEATURE_TOGGLES_ENABLE` list, else over OFREP at Grafana's `/ofrep/v1` under the API server URL. Call it at startup: it fails when the variables name more than one source, or an incomplete one. It is the only way to read feature toggles. The variable names are in `env` (`env.OpenFeatureProviderURL`, …, `env.FeatureTogglesEnable`). |
| Environment variable names (`backend/proxy`, `logging.PluginLogLevelEnv`, …) | `env`, which lists the SDK’s launch settings. Pass `Configure` to `plugin.Run` to receive the application settings. SDK clients load shared settings automatically. |
| `httpsettings` forcing TLS 1.3 when Grafana enables `pluginsForceTls13` | Removed. Report it if the plugin needs TLS 1.3 only; it would come back as an environment variable. |
| `data` | `data`. Arrow is opt-in: import `data/arrow` only if the plugin needs it. |
| `build/buildinfo` | `buildinfo` |
| `github.com/grafana/grafana-plugin-sdk-go/build` (mage) | `github.com/grafana/grafana-plugin-sdk-go/tools/v3/build` |
| `backend.StatusResult` | Use `pluginproto.StatusResult` for admission and conversion. Use `resource.StatusResult(err)` and `resource.StatusError(result)` to convert API errors. |
| `experimental/status`, `backend/status` | `backend` error-source helpers (`InitErrorSource`, `ErrorSourceFromContext`, `WithErrorSource`) |
| `experimental/grafanaclient` | `grafanaclient` |
| `experimental/pluginschema`, `schemabuilder` | Removed. Declare the plugin's APIs in CUE under a `plugin` root, and generate plugin.api.json with the v3 CLI. |
| Any other `experimental/...` package | Removed. Report it if the plugin needs it. |
| json-iterator, `GF_PLUGIN_JSON_V2` | `encoding/json/v2`. Output matches json-iterator except exponents -7 to -9 (`1e-7`) and the `\b`/`\f` escapes. |

### Calls to Grafana

A v3 plugin calls Grafana with `grafanaclient`, made once in `Configure`. Each call takes the context
of the request it is made for: in a handler it acts as the caller, `auth.AsApp(ctx)` makes it act as
the plugin in the request's namespace, and background work sets a namespace with
`auth.WithRequestNamespace`. The plugin holds no token and needs no Grafana URL. The manifest's
`access` declares what those calls may do: `kinds` for calls as the plugin, `delegated` for calls as
the caller.

- Move calls to Grafana's legacy `/api/` paths to their `/apis/` equivalents, which take the tenant
  from the path: `/api/folders` to `folder.grafana.app`, `/api/dashboards` and `/api/search` to
  `dashboard.grafana.app`, `/api/datasources` to the data source's `<type>.datasource.grafana.app`,
  and `/api/teams`, `/api/users` and `/api/serviceaccounts` to `iam.grafana.app`. Legacy paths work
  only on a server that serves them. Report a call that has no `/apis/` equivalent yet.
- Run data source queries with `queryclient` in place of `/api/ds/query`. Make it from the plugin's
  `grafanaclient` in `Configure` (`queryclient.New(api)`). `Query` takes the request `/api/ds/query`
  took, sends it to `datasource.grafana.app`, and returns a `backend.QueryDataResponse`. When Grafana
  streams the answer, `Query` collects it into the same response. A query that fails has its error
  in its result, and the other results still come back.
- Remove the code that reads, verifies or forwards `X-Grafana-Id`, `X-Grafana-User` or
  `X-Grafana-Org-Id`. The SDK verifies each request's caller before the handler runs, and the
  handler reads it with `types.AuthInfoFrom(ctx)`. To call a service for the caller, use delegation:
  `grafanaclient`, or an HTTP client wrapped with `auth.NewTransportWrapper`, exchanges the caller's
  token for the API it calls.
- Remove the code that fetches `/api/signing-keys/keys` and checks tokens with the keys. Call Grafana
  with `grafanaclient` instead: it gets the caller's or the plugin's token for each call, so the
  plugin manages no keys.

`migrate --check` lists these string literals in the plugin's Go code, and `migrate` marks each with
a `TODO(v3)` comment.

### Handler errors

Return a gRPC status for a failed call. For example, `backend.DownstreamError(status.Error(codes.Unavailable, "service unavailable"))` retains the code and marks the source.
Clients can read `status.Code(err)` and `backend.ErrorSourceFromError(err)`. Keep individual
query errors in the response stream.

## Things to watch for

- **Two SDKs in one binary.** v0 and v3 link in one binary, but only one serves the plugin. Shared
  libraries on v0 (`sqlds`, `grafana-aws-sdk`, `grafana-azure-sdk-go`, …) take and return v0 types,
  which v3 handlers cannot use, so they need v3 versions first. List them in the plan.
- **Tests.** Tests that build v0 request types, `PluginContext` or use `backend/handlertest` need
  rewriting on the generated types. `plugin/plugintest` calls v3 handlers as a host does.
- **Do not port the middleware.** If the plugin wraps handlers with its own middleware, write down what
  it does and report it. v3 does that work in interceptors, or not at all.

### Server and runnable declarations

Set `RunOpts.Manifest.Server` (`spec.server` in plugin.api.json) to true when registering
handlers, including managed instances or legacy gRPC services. Declare each background task in
`Manifest.Runnables` (`spec.runnable`), with its target and description. Every target must match
one `Runnable.Target()` implementation in `RunOpts.Runnables`. Names use 1–15 lowercase letters,
digits or hyphens, starting and ending with a letter or digit; `all` and `none` are reserved.
When `server` is false, `all` runs background tasks only. Legacy derivation maps `backend` to
`server`; add runnable declarations explicitly.
