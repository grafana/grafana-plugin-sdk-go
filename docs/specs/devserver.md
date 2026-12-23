# Dev server

Run a plugin from your editor, under a debugger, and send it requests without a Grafana.

Status: in progress (saved resources and HTTP requests, health check, metrics, queries, routes, admission, conversion, request files) · Last updated: 2026-12-20

## Goal

A plugin developer opens their plugin in an editor, presses "debug", and gets:

- a breakpoint hit on the first request, in their own process, with no attach step;
- a page in the browser that lists what the plugin serves (kinds, routes, health, metrics, queries)
  and sends it the HTTP requests Grafana would turn into calls to the plugin, against objects saved
  as files;
- an access token they write themselves, as JSON, to call the plugin as any identity in any
  namespace;
- later, a log of every call, with the request, the response, the status and the time it took.

The dev server is a command in the tools module:

```sh
go tool grafana-plugin-sdk dev          # with the CLI as a tool in the plugin's go.mod
```

It replaces the standalone mode (see [Replacing standalone mode](#replacing-standalone-mode)).

## Decisions

| Area | Decision |
| --- | --- |
| Shape | A separate process, `grafana-plugin-sdk dev`, in the tools module. The plugin runs on its own, in server mode. Nothing dev-only is linked into the plugin. |
| Network | Localhost only. The dev server listens only on loopback addresses, and connects only to a plugin on one (`devserver.CheckLoopback`). |
| Authentication | Insecure. The plugin runs with `GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION=true`, so it reads a token's claims without checking its signature, audience or namespace. The UI edits the token's claims as JSON, and the dev server signs them as given with an ES256 key it creates at startup (the plugin still checks the JWT type and expiry). Sending no token is an option. |
| Manifest discovery | Deferred. `DiscoveryService.ListManifests` comes later; until then the dev server needs no manifest. |
| First features | The health check (`HealthService.CheckHealth`), then metrics (`CollectMetrics`), then queries (`DataService.QueryChunkedData`) and routes (`RouteService.CallRoute`), then admission (`AdmissionService.AdmissionReview`) and conversion (`ConversionService.ConvertObjects`). |
| Requests are HTTP | Grafana calls a plugin's health check, queries and routes because of an HTTP request to `/apis/…`, and reads the object the request names from storage first. The dev server does the same: a request is the method, path, headers and body Grafana receives, and the object comes from a file in `testdata/resources`. It answers `/apis/…` itself, as Grafana would, and the page sends the same requests. Only metrics and the health check of the plugin as a whole have no HTTP request, and the page calls them directly. |
| Saved resources | `testdata/resources/<group>/namespaces/<namespace>/<resource>/<name>.json`, or `<group>/<resource>/<name>.json` for a cluster-scoped kind: one object per file, as Grafana reads it from storage, at any served version. The dev server never writes them. A request that would store an object (create, update, patch, delete) answers that the dev server does not store objects. |
| Variants | A name can end in `~<variant>`, in the file name and the path: `app/instance~invalid.json` is read for `…/app/instance~invalid/health`. No Kubernetes name contains `~`, and a URL path needs no escaping for it. The dev server removes the variant before it calls the plugin, which sees the name `instance`. So a kind with one fixed name, such as an app's `Settings`, can have several saved objects to try. |
| Admission and conversion | Stay calls in the shape of their gRPC request, in `requests/admission` and `requests/conversion`. They carry their objects in the request, and name no stored parent. |
| Streaming | Queries and routes stream their responses. The dev server writes each chunk to the browser as newline-delimited JSON as soon as it arrives, so the UI shows chunks as the plugin sends them. Closing the request cancels the call to the plugin. |
| Friendly request shapes | Admission and conversion take JSON shaped for people, not raw protobuf JSON: objects are JSON rather than base64, and kinds default to the objects' `apiVersion` and `kind`. HTTP requests take a body as a JSON value or a string, and a query's times can be relative (`now-1h`, `now-7d`). |
| UI | React and TypeScript, built with Vite, in `tools/devserver/ui`. Swagger UI loads on a separate page. The built `dist` is committed, with fixed file names, and embedded with `//go:embed`, so the CLI builds without node. |
| Test where listed | The API tab tests each endpoint in its row, one open at a time: it shows the request and the saved object it names, picked per kind, and the result below. An edited object is sent with the request (`resource` in `POST /api/http`), never saved, so the files stay what tests and teammates read. The access token has a tab of its own, since every call sends it. |
| Request files | A plugin keeps requests in files, in `testdata/requests` (`--requests`), one folder per kind: `token`, `http`, `admission`, `conversion`. A token, admission or conversion file holds what that editor holds, and the editor can load one; it starts with the file named `default`. An `http` file is an HTTP request on the plugin's API, as the API tab sends it; the page does not load them, and the test app's test sends each one. Saved resources are in `testdata/resources` (`--resources`). `testdata` because the go tool ignores it and tests can read it, which a later harness needs. |
| Templates | JSON string values in a request or in the token claims are Go templates with `${{ }}` delimiters, filled from the dev server's environment: `${{ .Env.API_KEY }}`, or ``${{ env `NAME` `default` }}``. The delimiters leave Prometheus legend formats (`{{instance}}`) and Grafana variables (`${var}`) alone. The dev server renders them when it sends a request, whether it came from a file or was typed in the page, so secrets stay in the environment: not in the files, the browser or its `localStorage`. Only strings are templates, so a value is never JSON-escaped by hand, and numbers stay numbers. |
| Traces | Each request the dev server makes on the plugin is a trace, as Grafana's would be. The dev server starts a span for the request, a gRPC client span for the call, and sends the trace context in the call's metadata (W3C `traceparent`). The plugin, run with `GF_INSTANCE_OTLP_ADDRESS` at the dev server, sends its spans there over OTLP gRPC, as it would to Grafana's collector. The dev server keeps the last 200 traces in memory and draws them in the page; it is not a trace store, and nothing is forwarded. The plugin samples only requests that arrive sampled (`const` sampler, 0), so its own background work and the status polls are not traced. |
| CPU profiles | Each request has a CPU profile of the plugin. While a request is in flight, the dev server records the plugin's CPU from `/debug/pprof/profile` on its admin address (`GF_PLUGIN_ADMIN_PPROF=true`), a second at a time: a Go process runs one CPU profile at a time, and the endpoint takes whole seconds, so concurrent requests share the recording. A request's profile is the seconds that overlap it, merged, with only the samples labeled with its `trace_id`. It is made once, when it is ready, and kept with the trace, so the list of traces can show each request's CPU time and a profile outlives the five minutes of recorded seconds. The plugin's tracer provider sets that label on the goroutine of each traced call (otel-profiling-go), and goroutines it starts inherit it, so other work running at the same time is left out. It also sets `pyroscope.profile.id` on the plugin's span of the call, which is how the dev server knows the samples are labeled even when a request has none. The profiler samples 100 times a second: a request that uses less than about 10 ms of CPU may have no samples. A plugin that does not label its samples gets all of its CPU use in those seconds, and the page says so. |
| Default ports | `localhost:7700` for the dev server, `localhost:7701` for the plugin's gRPC address, `localhost:7702` for its admin address and `localhost:7703` for the traces it sends. |

## Non-goals

- **Not an API server.** The dev server answers the `/apis` requests that Grafana passes to the
  plugin, and reads objects from files, but it stores nothing and serves no API it does not pass to
  the plugin: no create, update, patch, delete or watch. A plugin whose runnables call Grafana's
  APIs points at a real Grafana with the `GF_API_ACCESS_*` variables, as it does in server mode
  today.
- **Not a frontend host.** It does not load the plugin's frontend.
- **No hot reload of the plugin.** Restarting the plugin is the editor's job. The dev server
  reconnects when the plugin comes back.
- **No real authentication.** It is a local tool. Testing how the plugin checks signed tokens is
  for the `auth` and `grpcplugin` tests, and for Grafana.

## Design

### Two processes

```
 editor / debugger                     grafana-plugin-sdk dev
┌──────────────────────┐   gRPC   ┌───────────────────────────┐   HTTP   ┌──────────┐
│ your plugin          │◀─────────│ gRPC client, token signer │◀─────────│ browser  │
│ plugin.Run in server │          │ JSON API, embedded UI     │          │ React UI │
│ mode, on localhost   │          │ on localhost              │          └──────────┘
└──────────────────────┘          └───────────────────────────┘
```

The plugin runs in **server mode**, which already exists: a fixed address, no go-plugin handshake,
no parent process. It needs no new mode and no dev-only code path. What runs under the debugger is
what runs in production, apart from skipping authentication.

The dev server calls the plugin with the generated `pluginproto` clients, and puts the token in the
`x-access-token` metadata (`auth.AccessTokenMetadataKey`), as Grafana does. Calls time out after
ten minutes, so a call can wait at a breakpoint.

### Starting the plugin

`dev` prints the environment the plugin needs, and a VS Code launch configuration:

```sh
GF_PLUGIN_SERVER_ADDRESS=localhost:7701
GF_PLUGIN_ADMIN_ADDRESS=localhost:7702
GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION=true
GF_PLUGIN_ADMIN_PPROF=true
GF_INSTANCE_OTLP_ADDRESS=localhost:7703
GF_INSTANCE_OTLP_SAMPLER_TYPE=const
GF_INSTANCE_OTLP_SAMPLER_PARAM=0
OTEL_BSP_SCHEDULE_DELAY=100
```

`GF_PLUGIN_ADMIN_PPROF` serves `/debug/pprof` on the admin address, for each request's CPU profile.
The last four send the plugin's spans of the dev server's requests to the dev server, soon after
each ends. `--trace-address ""` leaves them out, so a plugin can keep its own tracing setup.

Flags: `--address`, `--plugin-address`, `--plugin-admin-address` and `--trace-address`.

Or let `dev` start the plugin, when no debugger is needed. In this repository, the
[test app](../../testapp/README.md) is the plugin to try it with:

```sh
cd testapp
go -C ../tools run ./cmd/grafana-plugin-sdk dev --run ./pkg
```

In a plugin's own directory:

```sh
grafana-plugin-sdk dev --run ./pkg               # arguments after -- go to the plugin
```

`--run`, `--manifest`, `--requests` and `--resources` are relative to the directory `dev` was started from. That is the shell's `PWD`, because
`go -C tools run …` changes the working directory before `dev` starts but leaves `PWD` as it was.

`--run` builds the main package with `go build` into a temporary directory, and runs it with those
variables added to the dev server's environment. The plugin's output goes to the terminal. The
dev server and the plugin stop together: when you stop `dev`, the plugin gets an interrupt (and is
killed if it has not stopped after ten seconds), and when the plugin exits or fails to build, `dev`
exits with its error. There is no rebuild on change; run `dev` again.

Until the plugin is up, the UI shows the plugin as unreachable, with the variables to set. The state
comes from the plugin's gRPC health service (service `plugin`), which server mode serves.

### HTTP API

The UI uses a JSON API, which also works with `curl`. Every response, the UI's files included, has
`Cache-Control: no-store`, so a reload picks up a rebuilt UI and edited request files.

| Method and path | Does |
| --- | --- |
| `GET /api/status` | Whether the plugin is reachable, and its gRPC health status. When that is `NOT_SERVING`, the reason from the plugin's `/readyz` on its admin address, as `NOT_READY`: the plugin still serves calls, but Grafana would wait for it |
| `GET /api/manifest` | The selected plugin.api.json and its capabilities, read on each request |
| `GET /apis/{group}/{version}/` | Kubernetes `APIResourceList` for a served version, with or without the trailing slash. The verbs describe Grafana’s API even when the dev server cannot perform them. |
| `GET /api/openapi/{group}/{version}` | The OpenAPI 3 document for a served version of the selected manifest |
| `GET /api/files` | The request files, by kind, each with its text and, if it is not a valid request of its kind, why |
| `GET /api/resources` | The saved resources, each with its file, identity and revision, why it cannot be read, and the requests the manifest declares on it |
| `GET /api/defaults` | Sample requests for HTTP, admission and conversion, and access token claims |
| `POST /api/http` | An HTTP request, resolved as `/apis` resolves it, streamed with what it called |
| `POST /api/health` | `HealthService.CheckHealth` for the plugin as a whole, with no resource |
| `POST /api/metrics` | `MetricsService.CollectMetrics` |
| `POST /api/admission` | Run [admission hooks](router-admission.md) from the manifest. Plugin callbacks use `AdmissionService.AdmissionReview`. |
| `POST /api/conversion` | Run [conversion rules](router-conversions.md) from the manifest. Plugin steps use `ConversionService.ConvertObjects`. |
| `GET /api/traces` | The recent traces, newest first: each one's request, start, duration, span count, services and CPU profile (without its flame graph), and where the dev server receives the plugin's spans |
| `GET /api/traces/{id}` | A trace's spans, from the dev server and the plugin, ordered by start |
| `GET /api/traces/{id}/profile` | The plugin's CPU profile for the request, as a call tree for a flame graph: `pending` until the second that covers the request's end is recorded, then `ready`, or `unavailable` with the reason |
| `GET /api/traces/{id}/pprof` | The same profile for `go tool pprof` |
| `/apis/…` | The request Grafana would get, answered as Grafana would (see [HTTP requests](#http-requests)) |

The `POST` endpoints take `{"request": <the request message as protobuf JSON>, "accessToken": <claims>}`.
A missing `request` is the empty message, and a missing or `null` `accessToken` sends no token.
They answer with the gRPC code and message, the duration and the token sent, plus:

- health: the response as protobuf JSON, and `json_details` decoded when it is JSON;
- HTTP: a stream (below), whose first line says what the request called;
- metrics: the Prometheus text as `text`, rather than base64 bytes in the response;
- admission and conversion: the response with its objects decoded, and the kind, target and
  namespace that were sent (see below).

A gRPC error is a 200 with the error's code. Input that cannot be parsed is a 400.

An admission request is an operation (`CREATE`, the default, `UPDATE` or `DELETE`), the object,
and for updates and deletes the stored object as `oldObject`. The kind defaults to the object's
`apiVersion` and `kind` (or the old object's), and any of its fields can be set in `kind`. The
namespace is the object's (or the old object's). The response has `allowed`, the warnings, the error
as a `StatusResult`, and the mutated object when the plugin changed it:

```json
{"operation": "CREATE",
 "object": {"apiVersion": "testapp.ext.grafana.app/v1", "kind": "Widget",
            "metadata": {"name": "w1", "namespace": "default"}, "spec": {"title": " Gizmo "}}}
```

A conversion request is a target version and the objects, each converted from its own
`apiVersion`. The target's group and kind default to the first object's, and the namespace to the
objects' namespace when they share one. The response has the converted objects, with their
warnings, or the error:

```json
{"target": {"version": "v1"},
 "objects": [{"apiVersion": "testapp.ext.grafana.app/v1alpha1", "kind": "Widget",
              "metadata": {"name": "w1", "namespace": "default"}, "spec": {"size": 42}}]}
```

The tester follows the same conversion chains as reads of saved objects. It shows the full
conversion result, including changes to metadata. Reads of saved objects restore stored metadata.
Without a matching hook declaration, the admission and conversion testers call the plugin directly.

### HTTP requests

A request is what Grafana receives: a method, a path with its query string, headers and a body.
The body is a JSON value, sent encoded with `Content-Type: application/json` unless the headers
set one, or a string, sent as it is. The dev server reads the group, version and namespace from
the path, looks the version up in the plugin manifest, and makes the call Grafana would make:

| Request | Call | Saved object |
| --- | --- | --- |
| `GET …/{resource}/{name}/health`, on a kind that declares `health` | `CheckHealth` | The object, as the request's resource |
| `POST …/{resource}/{name}/query`, on a kind that declares `query` | `QueryChunkedData` | The object, such as a data source. The body is Grafana's query request, `{"from", "to", "queries": [{"refId", …the query model}]}` |
| `…/{resource}/{name}/{route}` | `CallRoute` on a route the kind declares, or any path below `resources` of an app's or a data source's settings, which Grafana sends to the plugin as v0 sent `CallResource` | The object, as the route's parent |
| `…/{route}` | `CallRoute` on a route the version declares | None |
| `GET …/{resource}/{name}` and `GET …/{resource}` | None, or `ConvertObjects` | The object, or a list of the objects in the namespace, without variants |
| `POST`, `PUT`, `PATCH` or `DELETE` on a kind's objects | None | 405: the dev server does not store objects |

Custom routes keep their trailing slash when matched and forwarded. A path the manifest
does not declare is a 404, as in Grafana, and a route Grafana's proxy runs
(`x-grafana-proxy`) is a 501. A version declared as a `rewrite` of another is sent as its target.

Saved objects are read when they are needed, so edits apply to the next request. The object’s
kind must match the resource in the request before conversion. A saved object
at another version uses the kind's [conversion rules](router-conversions.md).
The dev server runs Risor locally, batches plugin pairs in `ConvertObjects`
and changes only `apiVersion` for automatic conversion. The plugin gets the object's revision from
`metadata.resourceVersion`, or, without one, a hash of the file. Editing a `__decrypted` template
also changes this hash, so a plugin that caches instances by revision builds a new one. The object it
gets has the name, namespace and revision its file leaves to its path, as a stored object does.

`/apis/…` answers as Grafana does: a health check with a `HealthCheckResult`, a query with a
`QueryDataResponse` that joins the chunks of each frame, a route with the plugin's status, headers
and body, streamed, an object or a list as JSON, and an error as a Kubernetes `Status`. It sends the
access token in `token/default.json`, or the default claims. For a version with a `status` field,
`GET …/{name}/status` returns the same full object as `GET …/{name}`. `curl` can call it:

```sh
curl localhost:7700/apis/testapp-app/v1/namespaces/default/app/instance/health
```

`POST /api/http` takes `{"request": <the request>, "accessToken": <claims>}`, as the other calls
do, and answers with a stream. The request can also have a `resource`: the object the path names,
in place of its saved file, which is how the page sends an edited object without saving it. Its first line says what the request called:
`{"elapsedMs": …, "call": {"call": "health" | "query" | "route" | "discovery" | "get" | "list", …}}`, with the
group, version, namespace, the saved object's file, name, variant and revision, and the version it
was converted from. Then come the chunks of a query or a route, and a last line with the result,
which for a health check or a read holds the response. A request that cannot be resolved is a 4xx
or 5xx with the error and the `Status`.

### Plugin manifest

`--manifest` defaults to `src/plugin.api.json`, or, if that does not exist, `plugin.api.json` in
the `--run` package, as in a backend-only plugin such as the test app. The API tab lists API groups,
versions and kinds, the endpoints the plugin answers, the server flag, and background task targets
and descriptions, with the original document available below.

Each request that uses the manifest checks its contents. The server shares the parsed manifest,
diagnostics and compiled hooks until the contents change. An invalid edit replaces the previous
revision so users see the error immediately. A missing file or fatal manifest error is shown in
the tab and does not prevent other debugging.
Invalid individual routes are omitted and listed under Skipped routes; valid endpoints are still
listed. The dev server never derives or rewrites the manifest.

`/api/manifest` describes every published endpoint, and marks the ones the dev server can call
with a tester: health, query, custom and resource routes, reads of a kind's objects (from files),
admission and conversion. The page lists only those. Writes, search, access and proxy operations
need the external API server or Grafana's proxy, and CONNECT admission is not in the plugin
protocol. A manifest with `server: false` can still test local admission and conversion hooks.

Each served version in Plugin capabilities links to Swagger UI at `/swagger/`. The API picker
updates the URL so you can bookmark a version. The page shows the full HTTP API,
including schemas and operations that require Grafana. **Try it out** sends requests directly
to the dev server’s `/apis` paths with the default token. **View trace** opens the request’s trace in a new tab.
The CLI embeds Swagger UI and disables online validation so the page works offline.
The page warns when an operation requires Grafana to write resources, list keys or search.

Swagger UI reads saved resources when the page loads. For example, the file
`testdata/resources/testapp-app/namespaces/default/widgetlayouts/main.json` selects
`default` and `main` for `/apis/testapp-app/v1/namespaces/{namespace}/widgetlayouts/{name}`.
The name dropdown lists files in the selected namespace, including variants. The initial
selection prefers an object without a variant in `default`. With no matching files, the fields
remain editable as text. Reload the page after adding or removing files.

For `/app/instance` and its subroutes, **Saved instance** selects a settings file in the
chosen namespace. Selecting `instance~invalid` sends the dev server a path containing
`/app/instance~invalid`. The plugin receives the settings as `instance`. The picker adds
no parameter to the OpenAPI document or to the plugin call.

### Request files

```
testdata/
  resources/
    example-app/namespaces/default/app/instance.json            an app's settings
    example-app/namespaces/default/app/instance~invalid.json    the same name, another variant
    example-app/namespaces/default/widgets/w1.json              an object of a kind
  requests/
    token/viewer.json         access token claims
    http/default.json         the request of POST /api/http, and of /apis
    admission/create.json     … of POST /api/admission
    conversion/to-v1.json     … of POST /api/conversion
```

`GET /api/files` and `GET /api/resources` read them on each call, so edits show without a
restart; the page reads them again when it gets focus. Each request file is checked as its
endpoint reads it (unknown fields are errors), without rendering its templates, and a file that
fails is listed with the reason. The templates are served as written. A saved resource must be a
JSON object whose `apiVersion` names its folder's group, with a `kind`. Its `metadata.name`, if set,
is the file's name without the variant, and its `metadata.namespace`, if set, is its folder's.
Saved resources are not templates, except for decrypted secure values.

Grafana keeps an object's secure values in its secret store: the stored object names each one
(`"secure": {"apiToken": {"name": "…"}}`), and Grafana sends the plugin the decrypted values with
the calls that carry the object. A saved resource gives a secure value's decrypted value in a
`__decrypted` field, a template, so a secret can come from the environment:

```json
"secure": {
  "apiToken": {"name": "example-api-token", "__decrypted": "${{ env `EXAMPLE_API_TOKEN` `dev-token` }}"}
}
```

The dev server removes `__decrypted` from the object, as storage has it, and sends the rendered
values as the resource's `decrypted_secure_values` with health, query and route calls. Reads of
the object (`GET`) answer without them. A template that names an unset variable without a default
fails the call.

An HTTP request file:

```json
{"method": "POST",
 "path": "/apis/example-app.datasource.grafana.app/v0alpha1/namespaces/default/datasources/ds1/query",
 "body": {"from": "now-1h", "to": "now", "queries": [{"refId": "A"}]}}
```

A template has `.Env.NAME`, which fails if `NAME` is not set, `env "NAME"` and `env "NAME"
"default"`, and `base64`, for basic authentication:

```json
{"path": "/apis/example.grafana.app/v1/search",
 "headers": {"Authorization": ["Bearer ${{ .Env.EXAMPLE_TOKEN }}"],
             "X-Basic": ["Basic ${{ base64 (printf `%s:%s` .Env.USER `pw`) }}"]}}
```

A missing variable fails the call with a 400 that names it and the JSON path of the string,
before anything is sent. Inside a JSON string, quote template strings with backquotes, or escape
the double quotes. In a body given as a JSON value, each string is rendered on its own and stays a
JSON string; a body given as a string is rendered as one string, so a value rendered into it is not
escaped for JSON.

The streaming endpoints answer with `application/x-ndjson`: one line per message from the plugin,
`{"elapsedMs": …, "chunk": …}`, and a last line `{"elapsedMs": …, "result": …}` with the gRPC code,
the number of chunks and the token sent.

A query's `from` and `to` are epoch milliseconds, RFC 3339, `now`, or `now` plus or minus a
number of seconds, minutes, hours, days or weeks (`now-30s`, `now-7d`), as Grafana's are; they
default to the last six hours. A query can set its own `timeRange` with the same `from` and `to`.
Each query is sent whole as the query model, with its `refId`, `queryType`, `maxDataPoints` and
`intervalMs`. The dev server asks for JSON frames. Each chunk is reported with its ref ID, frame
ID, status, error and size, and its frame.

A route's chunks have the HTTP code and headers (first chunk only) and the body, as text or, if it
is not UTF-8, base64.

Metrics are process-wide. In Grafana, `CollectMetrics` needs a token for all namespaces
(`"namespace": "*"`); with authentication skipped, any token or none works.

The default claims are shaped like a token from Grafana's token exchange for a user's call:

```json
{
  "iss": "grafana-plugin-sdk-dev",
  "sub": "access-policy:grafana",
  "namespace": "default",
  "permissions": [],
  "delegatedPermissions": [],
  "act": {"sub": "user:1", "identifier": "1", "type": "user", "namespace": "default",
          "username": "admin", "name": "Admin", "role": "Admin"}
}
```

### UI

Four tabs share the plugin status, polled every two seconds: the plugin's address and health
status, or NOT READY with the reason from its `/readyz`. Switching tabs keeps editor contents and
results. The URL holds the tab (`?tab=`), the open endpoint (`?endpoint=GET /apis/…`) and the
picked trace (`?trace=`), so a reload or a link opens the same view.

**API** lists the endpoints of the manifest that the plugin answers, and tests them where they are
listed. CRUD, which the API server serves, and proxy routes, which Grafana runs, are left out, so
every endpoint listed can be opened and tested:

- Endpoints are listed by group, then by resource, across the group's versions; routes on no
  resource come last. Above each resource's endpoints, a menu picks the saved object they use,
  such as `instance` or `instance~invalid` for an app's settings. It lists the resource's saved
  objects at any version, and for a kind with fixed names only those names. Admission and
  conversion are listed under their kind's resource.
- Clicking an endpoint opens it, and closes the one open before: it shows what Send sends to
  the row's path, with the picked object's namespace and name: the picked object, as its file
  holds it; the headers; and the body, for POST. Each editor is as tall as its content. The object
  and the headers can be edited. An edited object is sent with the request, in place of its file,
  and is not saved. The result shows below it, without leaving the tab.
- The result first says what the request called: the gRPC call, and the object's file, name,
  variant, revision and the version it was converted from. Then it shows what that call returns:
  - a health check: the gRPC code, the health status, the message, the details, the full response;
  - a query: while it runs, a table gets a row for each chunk as it arrives (time, ref ID, frame
    ID, rows, status, size; click a row for its JSON), and each frame's table grows as its chunks
    are joined, with the errors of each ref ID;
  - a route: the HTTP code, headers and body (pretty-printed when it is JSON), and the chunks as
    they arrive;
  - a read: the object or the list.

  Cancel stops a streaming call. Each result shows the token that was sent, and the request's
  trace as a waterfall: a row for each span, under its parent, with a bar for its time and a tick
  for each event, the dev server's in grey and the plugin's in color. Click a span for its
  attributes and events. The trace fills in as the plugin's spans arrive. Below it, the plugin's
  CPU profile for the request is a flame graph, root at the top, each function as wide as its share
  of the CPU time and colored by package; click a function to zoom in, and an ancestor to zoom
  out. A link downloads the profile for `go tool pprof`.
- Admission and conversion endpoints open an editor for the request the test sends, and show the
  result below it.
- **Saved resources** lists the files in `testdata/resources`, with each one's kind, version and
  revision, and the files that cannot be read and why.

**Handlers** calls the services that have no HTTP request:

- **Admission:** a JSON editor for the request. The result shows whether the object is allowed, the
  kind sent, the warnings, the error with its causes, and a diff of the mutated object against the
  one sent. "Put it in the request" replaces the object with the mutated one.
- **Conversion:** a JSON editor for the request. The result shows the target and namespace sent, the
  error, and each converted object as a diff against its source, or in full. "Convert these back"
  makes the converted objects the request, with the first object's version as the target.

  Diffs compare the objects as JSON with sorted keys, so the order a plugin writes keys in does not
  show as a change.
- **Metrics:** collected once or every five seconds, with a filter on the lines and counts of
  metrics and lines.
- **Request files:** the directories, how many files each folder has, and the files that fail.

**Traces** lists the traces of recent requests, newest first, from the page or from `curl`, with
each one's request, time, duration, span count, the plugin's CPU time for it, and services. The CPU
time says "recording…" until the profile is ready, "< 10 ms" when it has no samples, and "(all)"
when the samples are all of the plugin's CPU use rather than the request's. Picking one draws its waterfall.
Admission, conversion, metrics and health checks are there too. Every traced response carries its
trace ID in a `Trace-Id` header.

**Access token** holds a JSON editor for the claims every call sends, from every tab, with a "Send
a token" switch, a menu of the token files, and a reset to the default. "Check health" sends the
token with a health check of the plugin as a whole, and shows the result.

The admission, conversion and token editors have a menu of their kind's request files. The menu
shows the file the editor holds, such as `admission/default.json`, and marks it "(edited)" once the
editor changes. An editor starts with the file named `default` in its folder, if there is one, and
"Reset" goes back to it; without one it starts with the dev server's default. Files that are not
valid requests are listed but cannot be loaded. Files in `http/` are not loaded by the page; they
are examples of the requests the API tab sends, and the test app's test sends each one.

The admission, conversion and token editors and the metrics filter are kept in `localStorage`, so a reload keeps
them, and a kept value wins over the `default` file. They keep templates as written, never their
values.

Working on the UI:

```sh
cd tools/devserver/ui
npm ci
npm run dev       # hot reload, proxies /api to a running `grafana-plugin-sdk dev`
npm run build     # type-checks and writes dist/, which is committed
```

### Where the code goes

| Path | What |
| --- | --- |
| `tools/cmd/grafana-plugin-sdk/dev.go` | The `dev` command |
| `tools/devserver` | HTTP API, token signer, plugin connection, request files and templates, embedded UI, and `PluginProcess` for `--run` |
| `tools/devserver/ui` | The React app and its committed `dist` |

## Replacing standalone mode

Standalone mode lets a debugged plugin talk to a local Grafana. The plugin, started with
`-standalone`, finds its `dist` directory, writes `standalone.txt` and `pid.txt` there, and kills the
plugin process Grafana started. Grafana restarts that process, which finds the files and prints a
fake go-plugin handshake pointing at the debugged process (`RunDummyPluginLocator`). It depends on
the working directory, `pgrep` and `kill -9`, and on Grafana restarting the plugin.

The dev server covers debugging without Grafana. Debugging with Grafana becomes: run the plugin
in server mode, and have Grafana dial it by address. The plugin needs no special mode for either.

To remove:

- `internal/standalone`, and `serveStandalone` and the client-mode branch in `internal/serve`;
- the `-standalone` flag, `standalone.txt` and `pid.txt`;
- `env.StandaloneAddressPrefix` and `env.StandaloneAddress` (`GF_PLUGIN_GRPC_ADDRESS_<ID>`);
- the "standalone" wording in `plugin.Run`, `plugin/doc.go` and `internal/serve`.

Remove them only once Grafana can reach a v3 plugin in server mode by an address in its
configuration. Until then, standalone mode is the only way to debug a plugin inside Grafana.

## Tasks

- [x] `tools/devserver`: plugin connection with status, token signing from edited claims, and
  `POST /api/health`.
- [x] `grafana-plugin-sdk dev`, printing the plugin's environment and a VS Code launch configuration.
- [x] The UI: status and health check.
- [x] Metrics: `POST /api/metrics` and the Metrics section; the token editor is shared by all calls.
- [ ] A CI check that `tools/devserver/ui/dist` matches the sources, and a mage target that builds it.
- [x] Queries, streamed, with chunks shown as they arrive.
  The SDK serves `QueryChunkedData` for an App that implements `pluginproto.DataServiceServer`.
- [x] Routes, streamed.
- [x] HTTP requests against saved resources: `/apis/…` and `POST /api/http` in place of the
  health, query and route editors, with `testdata/resources` and `~` variants.
- [x] Admission and conversion: `POST /api/admission` and `POST /api/conversion`, and their sections.
  They showed that `appadapter` dropped the status code and reason of a `resource.AdmissionError`;
  it now sends them in the `StatusResult`.
- [ ] Decode Arrow frames in the UI, or have the dev server convert them to JSON.
- [x] A call log in the UI: the Traces tab lists each request as a trace.
- [x] CPU profiles: the plugin's CPU for each request, from its labeled samples, as a flame graph.
- [ ] Heap and goroutine profiles, and a timed CPU profile of the whole plugin.
- [x] Traces: a span for each request, propagated to the plugin, whose spans arrive over OTLP and
  are drawn as a waterfall under each result and in the Traces tab.
- [x] Load `plugin.api.json` to list capabilities and open request editors for plugin-owned endpoints.
- [x] `dev --run ./pkg`, which builds and starts the plugin, and stops it with the dev server.
- [ ] `dev --run ./pkg --dlv`, which starts it under `dlv --headless` for editors that attach.
- [x] Run the SDK's test app (`testapp/`) with `dev --run ./testapp/pkg`.
- [x] Request files in `testdata/requests`, with templates from the environment, loaded into the
  page. The test app has one for each kind, and a test sends each to it through the dev server.
- [ ] Run request files as tests: a `.expected.json` file next to a request, and a command or
  `go test` helper that sends each request and compares the response, ignoring fields that change
  (times, durations, tokens).
- [ ] Save the request in a section to a file from the page.
- [ ] Port the todo app's README to the dev server (app-examples).
- [ ] Remove standalone mode, once Grafana dials server-mode plugins by address.
- [ ] Record the decisions in the [v3 plan](v3-plan.md) and the migration guides.

## Open questions

- Does Grafana already have a setting to dial a plugin in server mode by address, or does that
  need adding before standalone mode can go?
- Should the dev server also be able to point the plugin at a fake API server for runnables, or is a
  real Grafana with `GF_API_ACCESS_*` enough?

### Browser request boundaries

The HTTP handler accepts only loopback Host names and uses the standard library's
cross-origin protection for browser writes. Browser calls must come from the dev
server's own origin. Command-line calls without browser headers remain supported.
