# Dev server

Run a plugin from your editor, under a debugger, and send it requests without a Grafana.

Status: in progress (health check, metrics, queries, routes, admission, conversion, request files) · Last updated: 2026-12-10

## Goal

A plugin developer opens their plugin in an editor, presses "debug", and gets:

- a breakpoint hit on the first request, in their own process, with no attach step;
- a page in the browser that lists what the plugin serves (kinds, routes, health, metrics, queries)
  and sends requests to it;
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
| Streaming | Queries and routes stream their responses. The dev server writes each chunk to the browser as newline-delimited JSON as soon as it arrives, so the UI shows chunks as the plugin sends them. Closing the request cancels the call to the plugin. |
| Friendly request shapes | Health checks, queries, routes, admission and conversion take JSON shaped for people, not raw protobuf JSON: objects and query models are JSON rather than base64, times can be relative (`now-1h`), a route is the method and URL path Grafana would pass, with the parent resource as JSON, and the dev server reads the group, version, namespace and resource from the path, kinds default to the objects' `apiVersion` and `kind`, and a health check's or query's resource is the object, whose identity the dev server reads from its metadata. |
| UI | React and TypeScript, built with Vite, in `tools/devserver/ui`. React is the only runtime dependency (no `@grafana/ui`). The built `dist` is committed, with fixed file names, and embedded with `//go:embed`, so the CLI builds without node. |
| Request files | A plugin keeps requests in files, in `testdata/requests` (`--requests`), one folder per kind: `token`, `health`, `query`, `route`, `admission`, `conversion`. A file holds what that section's editor holds, so it can be copied from the page, and each section can load one. A section starts with the file named `default`. `testdata` because the go tool ignores it and tests can read it, which a later harness needs. |
| Templates | JSON string values in a request or in the token claims are Go templates with `${{ }}` delimiters, filled from the dev server's environment: `${{ .Env.API_KEY }}`, or ``${{ env `NAME` `default` }}``. The delimiters leave Prometheus legend formats (`{{instance}}`) and Grafana variables (`${var}`) alone. The dev server renders them when it sends a request, whether it came from a file or was typed in the page, so secrets stay in the environment: not in the files, the browser or its `localStorage`. Only strings are templates, so a value is never JSON-escaped by hand, and numbers stay numbers. |
| Default ports | `localhost:7700` for the dev server, `localhost:7701` for the plugin's gRPC address and `localhost:7702` for its admin address. |

## Non-goals

- **Not an API server.** The dev server does not serve `/apis` or store resources. A plugin whose
  runnables call Grafana's APIs points at a real Grafana with the `GF_API_ACCESS_*` variables, as it
  does in server mode today.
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
```

Flags: `--address`, `--plugin-address` and `--plugin-admin-address`.

Or let `dev` start the plugin, when no debugger is needed. In this repository, the
[test app](../../testapp/README.md) is the plugin to try it with:

```sh
cd testapp
go -C ../tools run ./cmd/grafana-plugin-sdk dev --run ./pkg --manifest ./pkg/testapp/plugin.api.json
```

In a plugin's own directory:

```sh
grafana-plugin-sdk dev --run ./pkg               # arguments after -- go to the plugin
```

`--run`, `--manifest` and `--requests` are relative to the directory `dev` was started from. That is the shell's `PWD`, because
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
| `GET /api/status` | Whether the plugin is reachable, and its gRPC health status |
| `GET /api/manifest` | The selected plugin.api.json and its capabilities, read on each request |
| `GET /api/files` | The request files, by kind, each with its text and, if it is not a valid request of its kind, why |
| `GET /api/defaults` | Sample requests for health, queries, admission and conversion, and access token claims |
| `POST /api/health` | `HealthService.CheckHealth` |
| `POST /api/metrics` | `MetricsService.CollectMetrics` |
| `POST /api/admission` | `AdmissionService.AdmissionReview` |
| `POST /api/conversion` | `ConversionService.ConvertObjects` |
| `POST /api/query` | `DataService.QueryChunkedData`, streamed |
| `POST /api/route` | `RouteService.CallRoute`, streamed |

The `POST` endpoints take `{"request": <the request message as protobuf JSON>, "accessToken": <claims>}`.
A missing `request` is the empty message, and a missing or `null` `accessToken` sends no token.
They answer with the gRPC code and message, the duration and the token sent, plus:

- health: the response as protobuf JSON, and `json_details` decoded when it is JSON;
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

### Plugin manifest

`--manifest` defaults to `src/plugin.api.json`. The capabilities panel lists API groups, versions,
kinds and published endpoints, plus the server flag and background task targets and descriptions,
with the original document available below. Manifests with `server: false` have no endpoint Test buttons. Refresh reads the file
again. A missing file or fatal manifest error is shown in the panel and does not prevent other debugging.
Invalid individual routes are omitted and listed under Skipped routes; valid endpoints retain their testers.
The dev server never derives or rewrites the manifest.

Test buttons open the health, query, route, admission or conversion editor with a sample request.
Fill in the resource's spec and request parameters before sending. CRUD, search, access and proxy
operations have no test button: they require the external API server or Grafana's proxy. CONNECT
admission is also informational because the plugin protocol does not support it.

### Request files

```
testdata/requests/
  token/viewer.json         access token claims
  health/default.json       the request of POST /api/health
  query/slow.json           … of POST /api/query
  route/default.json        … of POST /api/route
  admission/create.json     … of POST /api/admission
  conversion/to-v1.json     … of POST /api/conversion
```

`GET /api/files` reads them on each call, so edits show without a restart; the page reads them
again when it gets focus. Each file is checked as its endpoint reads it (unknown fields are
errors), without rendering its templates, and a file that fails is listed with the reason. The
templates are served as written.

A template has `.Env.NAME`, which fails if `NAME` is not set, `env "NAME"` and `env "NAME"
"default"`, and `base64`, for basic authentication:

```json
{"path": "/apis/example.grafana.app/v1/search",
 "headers": {"Authorization": ["Bearer ${{ .Env.EXAMPLE_TOKEN }}"],
             "X-Basic": ["Basic ${{ base64 (printf `%s:%s` .Env.USER `pw`) }}"]}}
```

A missing variable fails the call with a 400 that names it and the JSON path of the string,
before anything is sent. Inside a JSON string, quote template strings with backquotes, or escape
the double quotes. A route's `body` is one string, so a value rendered into a JSON body is not
escaped for it.

The streaming endpoints answer with `application/x-ndjson`: one line per message from the plugin,
`{"elapsedMs": …, "chunk": …}`, and a last line `{"elapsedMs": …, "result": …}` with the gRPC code,
the number of chunks and the token sent.

A query request has the fields of `QueryChunkedDataRequest` in protobuf JSON, with three changes.
`resource` is the object itself (below). A query's `json` is the query model as JSON. Its `timeRange` is `{"from", "to"}`, each epoch
milliseconds, RFC 3339, `now` or `now` plus or minus a Go duration. `format` is `JSON`, `ARROW` or
empty. Each chunk is reported with its ref ID, frame ID, status, error and size, and its frame
decoded when it is JSON:

```json
{"resource": {"metadata": {"namespace": "default"}}, "format": "JSON",
 "queries": [{"refId": "A", "timeRange": {"from": "now-1h", "to": "now"}, "json": {"chunks": 5}}]}
```

A health check request is `{"resource", "headers"}`. Without `resource` it checks the plugin as a
whole.

The `resource` of a health check or a query is a Kubernetes object, such as an app's or a data
source's settings as Grafana reads them from storage. The dev server fills in the whole
`ResourceObject` from it: the group, version and kind from `apiVersion` and `kind`, the namespace,
name and resource version from `metadata`, and `raw` from the object itself. So
`{"metadata": {"namespace": "default"}}` is the shortest:

```json
{"resource": {"apiVersion": "example.grafana.app/v1", "kind": "DataSource",
              "metadata": {"name": "ds1", "namespace": "default", "resourceVersion": "7"},
              "spec": {"jsonData": {"url": "http://localhost:9090"}}}}
```

A route request is the HTTP request Grafana would pass: the method, the path
`/apis/{group}/{version}[/namespaces/{namespace}][/{resource}/{name}]/{route}[?{query}]`, headers
and a body. The dev server reads the group, version and namespace from the path:

```json
{"method": "GET", "path": "/apis/testapp.ext.grafana.app/v1/namespaces/default/widgets/w1/describe",
 "parent": {"apiVersion": "testapp.ext.grafana.app/v1", "kind": "Widget", …},
 "headers": {"Accept": ["application/json"]}, "body": ""}
```

`parent` makes the call a route on a resource, which the path names after the namespace. It is the
resource the host would pass, as Grafana reads it from storage; `{}` sends the resource's name
without its object. Each chunk
has the HTTP code and headers (first chunk only) and the body, as text or, if it is not UTF-8,
base64.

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

Two tabs share the plugin status: **API** lists manifest capabilities, and **Handlers** holds the
access token, request editors, metrics and request files. API Test buttons switch to Handlers and
focus the matching editor. Switching tabs preserves editor contents and results.

The Handlers tab includes:

- **Status:** the plugin's address and health status, polled every two seconds.
- **Access token:** a JSON editor for the claims, used by every call, with a "Send a token" switch
  and a reset to the defaults. Editors show parse errors as you type.
- **Health check:** a JSON editor for the request; ⌘/Ctrl+Enter sends. The result shows the gRPC
  code, the health status, the message, the details, the full response and the token that was sent.
- **Query:** a JSON editor for the request. While the query runs, a table gets a row for each chunk
  as it arrives (time, ref ID, frame ID, rows, status, size; click a row for its JSON), and each
  frame's table grows as its chunks are joined, with the errors of each ref ID. Cancel stops the
  call.
- **Route:** a form for the method and the path with its query string, a "Parent" toggle with the
  parent resource as JSON, headers and a body. The result has the HTTP code, headers and body
  (pretty-printed when it is JSON), and the chunks as they arrive.
- **Admission:** a JSON editor for the request. The result shows whether the object is allowed, the
  kind sent, the warnings, the error with its causes, and a diff of the mutated object against the
  one sent. "Put it in the request" replaces the object with the mutated one.
- **Conversion:** a JSON editor for the request. The result shows the target and namespace sent, the
  error, and each converted object as a diff against its source, or in full. "Convert these back"
  makes the converted objects the request, with the first object's version as the target.

  Diffs compare the objects as JSON with sorted keys, so the order a plugin writes keys in does not
  show as a change.
- **Metrics:** collects once or every five seconds, with a filter on the lines and counts of
  metrics and lines.

Each section has a menu of its kind's request files, and the access token has one for the token
files. The menu shows the file the editor holds, such as `query/default.json`, and marks it
"(edited)" once the editor changes. A section starts with the file named `default` in its folder, if there is one,
and "Reset" goes back to it; without one it starts with the dev server's default. Files that are not valid requests are listed but cannot be loaded. The route form
fills in from a route file, and "Copy as JSON" copies the form as one. A "Request files" section
shows the directory, how many files each folder has, and the files that fail.

The editors, the route form and the metrics filter are kept in `localStorage`, so a reload keeps
them, and a kept value wins over the `default` file. They keep templates as written, never their values.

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
- [x] Queries: `POST /api/query`, streamed, and the Query section, which shows chunks as they arrive.
  The SDK serves `QueryChunkedData` for an App that implements `pluginproto.DataServiceServer`.
- [x] Routes: `POST /api/route`, streamed, and the Route section.
- [x] Admission and conversion: `POST /api/admission` and `POST /api/conversion`, and their sections.
  They showed that `appadapter` dropped the status code and reason of a `resource.AdmissionError`;
  it now sends them in the `StatusResult`.
- [ ] Decode Arrow frames in the UI, or have the dev server convert them to JSON.
- [ ] A call log in the UI.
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
