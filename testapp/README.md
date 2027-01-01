# Test app

A backend-only app plugin that uses each feature of the v3 SDK once, in the simplest way that
works. Use it to try the SDK, to try changes to it, and as a reference when porting an app.

## Run it

With the dev server, from this directory, as a plugin runs it from its own:

```sh
cd testapp
go -C ../tools run ./cmd/grafana-plugin-sdk dev --run ./pkg
```

Then open http://localhost:7700. To debug the app instead, run `dev` without `--run`, and start
`./pkg` from your editor with the environment `dev` prints. From the root of the repository, add
`--run ./testapp/pkg --requests ./testapp/testdata/requests --resources ./testapp/testdata/resources`.

Queries go to `QueryChunkedData` in the direct handlers in [app.go](pkg/testapp/app.go), for
any parent: widget instances serve only routes, so their queries reach the same handler.

Requests run on the objects in [testdata/resources](testdata/resources/), saved as Grafana would
store them:

| File | Object |
| --- | --- |
| `testapp-app/namespaces/default/app/instance.json` | The app's settings: `endpoint` and `retries`, directly in `spec`, and the `apiToken` secure value, decrypted from `$TESTAPP_API_KEY` (default `dev-key`) with `__decrypted`. Its health says it got the token. |
| `testapp-app/namespaces/default/app/instance~invalid.json` | The same settings object, `instance`, with `retries: -1`, which fails the check |
| `testapp-app/namespaces/default/widgets/w1.json` | A v1 widget |
| `testapp-app/namespaces/default/widgets/w2.json` | A v1alpha1 widget, converted to v1 when a v1 request reads it |
| `testapp-app.datasource.grafana.app/namespaces/default/datasources/ds1.json` | A data source, with amplitude 10 in `spec.jsonData`, and `ds1~invalid`, with an amplitude below 0 |

Each section of the page can load a request from [testdata/requests](testdata/requests/), one
folder for each kind of request. Each section starts with its folder's `default`:

| Folder | Files |
| --- | --- |
| `token/` | `default`, an admin; `you`, with your `$USER` as the username; `other-tenant`, in namespace `stacks-2` |
| `http/` | `default`, the settings' health; `invalid-settings`, the health of `instance~invalid`; `datasource-health`; `query`, one wave, scaled by the data source's settings; `slow-and-failing`, three queries whose chunks interleave, one failing and one invalid; `hello`, to `$USER`; `greet`, the go-restful route; `hello-v0alpha1`, through the rewrite version; `echo-secret`, which sends `$TESTAPP_API_KEY`; `describe-widget` and `describe-converted-widget`, routes on widgets; `settings-route`; `list-widgets`; `widget-v1alpha1`, a widget read at another version |
| `admission/` | `default`, a create that mutation changes; `invalid-widget`, which validation rejects; `update-widget` |
| `conversion/` | `default`, from v1alpha1 to v1, and `v1-to-v1alpha1` |

The same paths work on the dev server itself, which answers as Grafana would:

```sh
curl localhost:7700/apis/testapp-app/v1/namespaces/default/app/instance/health
```

`echo-secret` shows how a request takes a secret from the environment, so it is never written in a
file: run `TESTAPP_API_KEY=… go -C ../tools run …`, and the body has
``${{ env `TESTAPP_API_KEY` `not set` }}``, which the dev server fills in when it sends the request.
A test in `tools/devserver` sends each file to the app, so keep them working.

The watcher and reconciler run under the dev server too. Set `GF_APP_TARGET=none` to disable background work.

## What it has

Three API groups: `testapp-app` for Settings, Widget, WidgetPreset and WidgetLayout,
`testapp-app.datasource.grafana.app` for DataSource, and
`testapp.ext.grafana.app` for custom routes and imported OpenAPI schemas.

`Widget`, in group `testapp-app`, in two versions:

| Version | Spec |
| --- | --- |
| `v1alpha1` | `title`, and `size` in centimetres |
| `v1` | `title`, `size` (`small`, `medium` or `large`) and `tags` |

[WidgetPreset](kinds/widget.cue) is cluster-scoped in `testapp-app/v1`.
[plugin.cue](kinds/plugin.cue) sets `clusterScoped: {userReadable: true}`
so users can get and list shared presets. Try the [sample request](testdata/requests/http/widget-preset.json)
to fetch `/apis/testapp-app/v1/widgetpresets/compact` without a namespace.

[WidgetLayout](kinds/plugin.cue) declares no schema. Its version has the default schema, the
standard metadata and a spec that holds any JSON object, and its generated `WidgetLayoutSpec` is a
`map[string]any`. The [sample request](testdata/requests/http/widget-layout.json) reads the saved layout `main`.

[WidgetNote](pkg/apis/testappapp/v1alpha1/widgetnote.go) is declared in Go. `goTypes: true`
in [plugin.cue](kinds/plugin.cue) says so, and generate reads the schema from `WidgetNoteSpec`
and `WidgetNoteStatus` and writes the object, kind and client beside them. The
[sample request](testdata/requests/http/widget-note.json) reads the saved note `welcome`.

| Feature | Where | What it does |
| --- | --- | --- |
| Kinds and codegen | [kinds/](kinds/), [pkg/apis/](pkg/apis/) | The CUE kinds and manifest, and the Go types, clients and manifest generated from them. |
| Conversion | [conversion.go](pkg/testapp/conversion.go) | Converts widgets between `v1alpha1` and `v1`. |
| Mutation | [admission.go](pkg/testapp/admission.go) | Trims a `v1` widget's title, sorts and deduplicates its tags, and labels it with its size. |
| Validation | [admission.go](pkg/testapp/admission.go) | Rejects a `v1` widget without a title or with more than five tags. |
| Managed route on a kind | [app.go](pkg/testapp/app.go), [routes.go](pkg/testapp/routes.go) | `GET …/namespaces/{ns}/widgets/{name}/describe` uses a cached, decoded widget revision. |
| CUE route bindings | [config.cue](kinds/config.cue), [routes.go](pkg/testapp/routes.go) | `goServerEnabled` generates the server interfaces and mux registration for both API groups. The plugin implements the methods. |
| Namespaced route | [routes.go](pkg/testapp/routes.go) | `GET /apis/testapp.ext.grafana.app/v1alpha1/namespaces/{ns}/hello?name=` greets the name, or the caller from the access token. |
| Go-first route | [greeting/routes.go](pkg/greeting/routes.go) | `GET /apis/testapp.ext.grafana.app/v1alpha1/greet/Alice` binds the same go-restful handler during generation and at runtime. The plugin supplies `Handlers.Greet` at runtime. [plugin.cue](kinds/plugin.cue) selects the package with `goRestful`. |
| Route with Go types | [widgetnote.go](pkg/apis/testappapp/v1alpha1/widgetnote.go), [routes.go](pkg/testapp/routes.go) | `POST /apis/testapp-app/v1alpha1/namespaces/{ns}/summarizenotes?severity=` takes its parameters, body and response from the Go types named for its `operationId`. |
| Cluster route | [routes.go](pkg/testapp/routes.go) | `POST /apis/testapp.ext.grafana.app/v1alpha1/echo` returns the message in the body. |
| Settings | [settings.go](pkg/testapp/settings.go) | The app's settings object has its values directly in `spec`, as [settings.cue](kinds/settings.cue) declares: `endpoint`, which is required, and `retries`, 0 or more; a health check checks them. A data source's settings are its `spec.jsonData`, which a health check or query carries as its `resource`: `{"amplitude": 1, "unit": ""}`. Without an object, the defaults. |
| Outbound HTTP | [settings.go](pkg/testapp/settings.go) | Set a data source's `spec.jsonData.url` to GET an upstream during a health check. `httpsettings.Options` configures the client from the resource, including basic auth, TLS and custom headers from its decrypted secure values. The integration test uses a local HTTP server. |
| Health checks | [app.go](pkg/testapp/app.go) | A `CheckHealth` function that checks the settings, and reports the namespace, the caller and the settings object it checked. |
| Data queries | [query.go](pkg/testapp/query.go) | `QueryChunkedData` answers each query with a sine wave over its time range, sent as one frame in several chunks with a delay between them. The query model is `{"chunks": 5, "rows": 10, "delayMs": 500, "spectrum": 2048, "error": ""}`; every field is optional, and `error` is sent as the query's error after its chunks. `spectrum` is the size of a Fourier transform computed the slow way for each chunk, about 20 ms of CPU at 2048; 0 computes none. Queries run at the same time, so their chunks interleave. The settings' `amplitude` scales the wave and `unit` is the value field's unit; invalid settings are each query's error. |
| Tracing and CPU work | [work.go](pkg/testapp/work.go) | Spans from the global tracer provider, around work that spends CPU, so the dev server's trace and CPU profile of a request have something to show. A health check with valid settings has `read settings`, then `self test`, which runs `checksum` (a million SHA-256 rounds) and `spectrum` (a 4096-point transform) at the same time, about 140 ms of CPU. A query is `query <refId>`, with `chunk <n>` for each chunk, each with `make frame`, `spectrum` and `write`; queries run at the same time, and the delay shows between chunks. A failed step or query has an error status. |
| Metrics | [metrics.go](pkg/testapp/metrics.go) | Counters on the default Prometheus registry, served by `CollectMetrics`. |
| Runnable | [ticker.go](pkg/testapp/ticker.go) | By default, `watcher` logs every five minutes and `reconciler` every ten. See [Process configuration](#process-configuration). The default target, `all`, starts both with gRPC. `GF_APP_TARGET=watcher` or `GF_APP_TARGET=reconciler` runs just that task; `GF_APP_TARGET=none` runs only gRPC. |
| Process probes | [app.go](pkg/testapp/app.go) | `Healthy` and `Ready` callbacks for server mode’s `/healthz` and `/readyz`. |
| Entry point | [main.go](pkg/main.go) | `plugin.Run(testapp.Configure)`. |
| Handler tests | [handlers_test.go](pkg/testapp/handlers_test.go) | `plugin/plugintest` calls the admission, conversion and route handlers without a gRPC server, with a caller from `plugintest.User`. |

Not in it yet, because v3 does not have them yet: streams (v3 has no stream service), settings objects,
and resource events.

In the dev server, load the request files to try each feature: for example `http/slow-and-failing`
to watch chunks arrive, `admission/default` to see the mutation as a diff, and
`conversion/default`, then "Convert these back".

## Generate OpenAPI and RTK clients

The `rtkGenPath` in [config.cue](kinds/config.cue) enables RTK clients for
all four served group/version pairs. From the repository root, install the
pinned generator once and run the usual generation target.

```sh
npm ci --prefix testapp
mage kinds
```

Each `testapp/src/generated/<group>/<version>/` directory contains the
served `openapi.json`, `baseAPI.gen.ts` and `endpoints.gen.ts`.

To use a custom base API after generating the kinds, run the two steps separately.

```sh
go -C tools run ./cmd/grafana-plugin-sdk write-openapi \
  ../testapp/pkg/plugin.api.json --group testapp-app -o ../testapp/openapi/generated
(cd testapp && npx @rtk-query/codegen-openapi openapi/rtk-config.json)
```

The first command writes the full served document for each API version without
starting Grafana. The second uses RTK dependencies from your frontend project.
See [OpenAPI generation](../docs/openapi.md) for the contract and Grafana follow-up.

## Change it

Edit the CUE in [kinds/](kinds/), then regenerate from the root of the repository:

```sh
mage kinds
```

[app_test.go](pkg/testapp/app_test.go) and [query_test.go](pkg/testapp/query_test.go) call each feature over the `grafana.plugin.v3` services, as
Grafana and the dev server do. Keep them passing, and add to them with each new feature.

## Managed parent routes

`plugin.Run(testapp.Configure)` loads and validates `manifestdata.Config`.
Version, build-info, configuration checks and defaults requests skip construction.
`Configure` returns `plugin.RunOpts` and an error. The SDK calls `RunOpts.Close`
after serving and runners stop or if startup fails. `plugin.RunOpts.ManageInstances` supplies handlers and cleanup together for the widget
`schema.GroupResource`. Routes, data and resource health all use that registration;
settings health stays direct because settings are outside the widget scope. The instance manager caches each widget by namespace, group, API version,
resource, name and RV; the factory decodes the parent once. The saved widgets have a
`metadata.resourceVersion`, which the dev server passes through to the plugin.
App-level hello and echo routes use the direct handler. Widget instances drain previous requests when their revision changes. Set `idle_timeout` in
`[plugin.instances.widgets.testapp-app]` to override the five-minute default. See [Instances](../docs/instances.md).

The v1 manifest also declares [app Settings](kinds/settings.cue). `write-openapi`
uses Grafana's singleton `app/instance` contract with typed `endpoint` and `retries`
configuration fields, alongside the ordinary Widget API.

The settings `/resources/test` route uses the existing `Handlers.CallRoute` and reads
configuration from the request parent. Proxy paths are handled by Grafana Router;
the test app does not register a backend proxy handler.

The CUE `/proxy/something` declaration carries upstream URL, headers, query parameters
and a role requirement for Grafana Router. It has no plugin backend handler.

`settingsv1.secure` declares `apiToken`. Grafana Router uses its decrypted value
in the proxy Authorization header through `{{.SecureJsonData.apiToken}}`.
The token is not part of `spec` or the resource route response.

App Settings and [DataSource](kinds/datasource.cue) both declare
`health.details`. Their diagnostics handler marshals the generated details
with `application` and `features.rulerApiEnabled`; OpenAPI places these inside the
standard HealthCheckResult envelope at each resource's `/health` subresource.

`mage kinds` also writes `pkg/plugin.api.json`, containing the generated GroupDefinitions.
The test app uses the generated Go manifest at startup.

The plugin properties and runnable descriptions are declared in [kinds/plugin.cue](kinds/plugin.cue).
Its APIs are defined in [kinds/apis.cue](kinds/apis.cue), and generation settings live in
[kinds/config.cue](kinds/config.cue). Run `mage kinds` from the repository root
to regenerate `plugin.api.json`, the Go manifest, configuration and kind code.

The generated `manifestdata.PluginManifest()` constructs the declaration used by app setup from Go data.
The `v0alpha1` version declares a rewrite to `v1alpha1`, with no generated types;
runtime rewriting is not implemented yet.

## Process configuration

The [plugin declaration](kinds/plugin.cue) declares the runner intervals as `time.Duration`.
`mage kinds` generates `manifestdata.Config` with defaults of five minutes for
the watcher and ten for the reconciler. `Configure` requires positive intervals.
The example `propertyX` demonstrates a value that can be zero.

From the repository root, print the [application defaults](../docs/configuration.md)
or validate an override without starting the runners.

```sh
go run ./testapp/pkg --config-defaults
go run ./testapp/pkg --config-check cfg:app.watcher.interval=90s cfg:plugin.instances.capacity=64
```

A shared Grafana `custom.ini` can use the generated plugin ID. Grafana forwards
the flat keys. Passing the file directly with `--config` also reads nested sections.

```ini
[plugin.testapp-app]
app_property_x = 42

[plugin.testapp-app.app.watcher]
interval = 90s
```
