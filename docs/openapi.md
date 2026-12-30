# Generate the served OpenAPI document

`grafana-plugin-sdk write-openapi` renders a plugin's complete OpenAPI v3 document
from its generated PluginManifest. It needs neither a running Grafana server nor a
plugin backend. Run it after `grafana-plugin-sdk generate`.

```sh
grafana-plugin-sdk write-openapi ./dist/plugin.api.json --group testapp-app \
  --api-version v1 -o ./openapi/app-v1.json
```

Without `--api-version`, `-o` names a directory. The command writes one
`<group>-<version>.json` file for each served version. With `--api-version`, omit
`-o` to write JSON to stdout. Diagnostics go to stderr.

Pass `--group` when the PluginManifest declares multiple groups. A `plugin.json`
beside the document supplies the description, version and build timestamp.
`--plugin-id` overrides the ID from the PluginManifest.
`--grafana-version` fills `info.version`; it is a label, not a selector for a
different API contract.

Each custom operation must declare a nonempty `operationId`. For example,
`{"get": {}}` is invalid. By default, `openapi.Build` returns an error.
With `ReportRouteProblem` set, it reports and skips the invalid method and
keeps valid methods on the same path.

The document includes:

- Resource CRUD, list and status operations, with their query parameters, media
  types, responses, Kubernetes metadata and list schemas.
- Discovery and manifest-defined custom routes, including shared schemas,
  responses and examples.
- Eligible search, trash, hybrid search and list-keys routes. Like Grafana's
  offline exporter, this includes the routes a deployment could enable, subject
  to each kind's opt-outs. A deployed server may disable them with feature flags.
  List-keys is served only at cluster scope, `POST .../{resource}/list-keys`, for
  every kind; the namespaced path is not published.

This describes one plugin API group/version. It does not include unrelated
Grafana API groups or legacy HTTP endpoints. A kind declared with resource `app`
and kind `Settings` includes the plugin instance settings API described below.

Every custom method must have an `operationId` before rendering. The app
settings contract takes precedence over route components with the same name.

When converting legacy app or data source settings, `manifestio.FromPluginJSON`
and `manifestio.SettingsFromPluginJSON` derive missing resource and
proxy IDs from the subresource, method and path. For example, `GET /resources/{path:*}` becomes `resourcesGetPath`.
Declared IDs take precedence. Trailing slash aliases receive a `TrailingSlash`
suffix and name collisions receive a numeric suffix in path order.

## App instance settings

Declare a namespaced kind with **resource `app` and kind `Settings`** to describe
plugin instance configuration. Its `schema.spec` contains the configuration fields
directly, without an extra `jsonData` wrapper:

```cue
plugin: apis: "example-app": kinds: Settings: {
    resource: "app"
    versions: v1: {
        health: {}
        schema: spec: {
            endpoint: string
            retries?: int & >=0
        }
    }
}
```

Declare `v1` in the group’s `versions` map. The generated OpenAPI uses
Grafana's app-settings contract at
`/apis/<group>/<version>/namespaces/{namespace}/app/instance`: GET, PUT, PATCH and
DELETE, plus `/health` and `/resources`. It exposes no collection, editable name,
status, search, trash or list-keys endpoints for settings. PUT creates or replaces
the singleton. The manifest's schema populates `SettingsSpec`, including referenced
types and constraints; the CUE `secure` declaration describes the top-level secure fields.
Without a schema, `spec` remains an open object.

Kind routes declared below `app/{name}/...` are published below
`app/instance/...`. Declared resource routes replace the generic `/resources`
placeholder. `resources` paths use `Handlers.CallRoute`, with settings as the request parent.
A route that answers every method (`x-grafana-any-method`) is published as its GET operation.
`proxy` paths are handled by Grafana Router and never forwarded to the plugin
backend. Their OpenAPI entries describe the Grafana Router contract; upstream
`x-grafana-proxy` configuration is omitted from the published document.

Declare proxy configuration in the CUE operation's `extensions: "x-grafana-proxy"`.
It accepts the same fields as `plugin.json` proxy routes: `url`, `urlParams`,
`headers`, `body`, `reqRole`, `reqAction`, `authType`, `tokenAuth` and
`jwtTokenAuth`. Authentication objects carry `url`, `scopes` and `params`.
The route supplies `path` and the HTTP method. Templates such as
`{{.JsonData.endpoint}}` and `{{.SecureJsonData.token}}` remain in the manifest
for Grafana Router to evaluate. The full configuration stays in the generated
PluginManifest. The published OpenAPI omits the upstream extension.

Other kinds in the same version keep their ordinary resource APIs.
A kind named `Settings` with another resource name is an ordinary resource.

The [test-app declaration](../testapp/kinds/settings.cue) is exercised through
`write-openapi`. Grafana still needs to consume this declaration when installing
its settings API; generating the document does not register server handlers.

## Datasource settings and typed health checks

A namespaced kind with resource `datasources` and kind `DataSource` uses Grafana's
datasource contract. It retains collection operations and named instances at
`/datasources/{name}`, including health, access, resources and an optional query endpoint.
It does not receive generic search, trash, list-keys or status endpoints. The SDK
owns `DataSourceSpec`, including its required fields `title` and `jsonData`.
Within `schema.spec`, generation accepts only `jsonData`. Redeclaring `url` or adding
a sibling field fails.
For example, `schema: spec: jsonData: {region?: string, [string]: _}` accepts an optional
string region and arbitrary additional settings. Omit `[string]: _` to restrict the
object to the named fields. Secure values stay at the top level.
Resource routes reach `Handlers.CallRoute`, while proxy declarations are executed by
Grafana Router. Other kind/resource combinations keep ordinary resource behavior.

Declare `health: {}` for an untyped health check. Use `details` to describe
the response data.

```cue
health: details: {
    application: string
    features: {rulerApiEnabled: bool}
}
```

App settings (`app`/`Settings`) and datasource settings (`datasources`/`DataSource`)
must declare `health`. Other kinds can omit it to skip the endpoint.

Codegen emits `<Kind>HealthCheckDetails` Go types and a `HealthCheckDetails`
component in `health.details`, together with any referenced schemas. This is
separate from the resource's `schemas` map. `write-openapi` publishes a GET `/health`
subresource with a kind-specific response component. It has the standard
`HealthCheckResult` envelope: `kind`, `apiVersion`, `status`, `code`, `message` and
`details`. The `details` property references the declared schema, including nested
types and constraints. The envelope's `apiVersion` is the manifest group/version.

App health is `/app/instance/health`; datasource health is
`/datasources/{name}/health`. Ordinary namespaced or cluster-scoped kinds get a
health endpoint when they declare `health`. App and datasource contracts retain
their existing untyped health endpoint when no details schema is declared.

Handlers continue to return `pluginproto.CheckHealthResponse`, serializing their
generated details into `JsonDetails`. Grafana maps it to the HTTP `details` field.
No custom route handler or handwritten protobuf response wrapper is needed.
The test app demonstrates both app and datasource details. Grafana's shared
renderer follow-up must recognize the `HealthCheckDetails` schema and dispatch
these endpoints through HealthService, including health on ordinary kinds.

## Generate RTK Query clients

Set `rtkGenPath` to generate a client for every served group/version pair.
Rewrite aliases share the target version's client.

```cue
config: codegen: rtkGenPath: "src/generated"
```

Install `@rtk-query/codegen-openapi@2` as a dev dependency in the frontend
project. Run `grafana-plugin-sdk generate` with Node.js on the path. The CLI
looks for the generator from the output directory and the working directory.

Omit `rtkGenPath` to leave clients disabled by default. A version can override
either default with `codegen.rtk`. For example, to exclude one version:

```cue
plugin: apis: "testapp-app": versions: v1alpha1: codegen: rtk: false
```

If you enable a single version without `rtkGenPath`, the client root defaults
to `<tsGenPath>/rtk`. TypeScript resource generation has its own switch,
`tsEnabled`, which defaults to false.

Each client directory, such as `src/generated/testapp-app/v1/`, contains three files.

- `openapi.json` contains the served paths and schemas from the same renderer as
  `write-openapi`. It retains namespace parameters and absolute paths.
- `baseAPI.gen.ts` uses Grafana's `createBaseQuery` and supplies the current
  namespace for namespaced requests. Cluster requests use the group/version root.
- `endpoints.gen.ts` exports `generatedAPI` and React query, lazy query and
  mutation hooks. The generator shortens schema names such as
  `testapp-app.v1.Widget` to `Widget` and qualifies conflicting names.
  Like Grafana's default generator it excludes per-resource
  search, hybrid search and trash endpoints.

The client imports `@grafana/api-clients` and `@reduxjs/toolkit/query/react`.
Register `generatedAPI.reducer` at `generatedAPI.reducerPath` and append
`generatedAPI.middleware` to the Redux store middleware for each client.
See the [test app configuration](../testapp/kinds/config.cue) for a build that generates Go and RTK together.

### Use a custom base API

For a plugin with an existing RTK slice, use the output of `write-openapi` as `schemaFile` for
[`@rtk-query/codegen-openapi`](https://redux-toolkit.js.org/rtk-query/usage/code-generation).
An example configuration:

```json
{
  "schemaFile": "./openapi/app-v1.json",
  "apiFile": "./src/api/emptyApi.ts",
  "apiImport": "emptySplitApi",
  "outputFile": "./src/api/generated.ts",
  "exportName": "pluginApi",
  "hooks": true
}
```

`emptyApi.ts` exports the plugin's existing RTK `createApi` instance, with no
endpoints. Keep its base URL compatible with the document's absolute
`/apis/<group>/<version>/...` paths. Run the generator after exporting the spec:

```sh
npx @rtk-query/codegen-openapi openapi-config.json
```

The test app has a [working configuration](../testapp/openapi/rtk-config.json).
The SDK does not add RTK or Node dependencies to Go plugin binaries.

## Use from Go build tooling

`openapi.Build(manifest, version, openapi.BuildOptions{...})` returns a
`*spec3.OpenAPI`. An empty version selects the preferred served version.
`openapi.ServedVersions` lists the available versions. The builder does not
modify its input.

`Build` refuses a group that Grafana's API server could not register, as
`manifest.GroupDefinition.CheckRegistration` reports it. A kind cannot be named
after a type that Grafana registers in every group, such as `Status`,
`WatchEvent` or `ListOptions`, and no kind can be named `<Kind>List` after
another kind's list type. The `app` resource is the plugin's Settings, in the
group named by the plugin ID: an external group or a `.datasource.grafana.app`
group cannot declare it. Keep this import in build tooling; `openapi` is deliberately
outside the plugin runtime dependency graph.

## Grafana parity and follow-up

The reference is Grafana's
[`write-openapi` exporter](https://github.com/grafana/grafana/blob/63cebe9f95a44fd2c18ef103a20c12a5cec7974f/pkg/cmd/grafana-cli/commands/write_openapi_command.go).
The SDK retains generated contracts for built-in routes and their common
schemas in `openapi/contracts`. It combines them with the SDK's kind-schema
conversion, manifest route parsing, and example construction moved from Grafana
under Apache-2.0. This keeps Kubernetes API-server and Grafana server dependencies
out of the SDK.

Three full-document fixtures exported by Grafana 13.4.0-local cover the test app,
cluster-scoped kinds, and dashboard trash and hybrid search. Focused tests cover
endpoint opt-outs, missing status schemas, route-only manifests, legacy route
declarations and schema-less resources. One intentional correction:
schema-less component **keys** are not JSON-pointer escaped. Their `$ref` values
remain escaped; escaping both makes them unresolvable by client generators.

Changes in Grafana still require refreshing these contracts and fixtures; the
SDK does not claim compatibility with an arbitrary Grafana release. See the
[regeneration instructions](../openapi/contracts/README.md).

The companion Grafana change should:

1. Call `openapi.Build` for manifest-backed API documents and the offline exporter,
   passing plugin metadata and the Grafana build version.
2. Share endpoint eligibility and document processing with this package, retaining
   Grafana's handlers for executing requests. Apply deployment feature flags when
   serving a live document; the offline command describes all eligible routes.
3. Compare the shared renderer against Grafana's installed handlers in integration
   tests, and refresh the SDK's built-in contracts when those handlers change.
4. Recognize the namespaced `app`/`Settings` declaration in the settings builder,
   using the manifest version and its `spec` schema instead of a separate plugin
   settings schema. Keep the singleton lifecycle and health handling; dispatch resource paths
   through the existing v3 `Handlers.CallRoute`, passing settings as the parent. Proxy
   paths remain handled by Grafana Router and must not reach the plugin backend.
5. Remove the duplicated manifest post-processing and fix schema-less component
   key escaping in the server output.

No Grafana repository changes are included here.

## Datasource queries

Declare `query: {}` on a `datasources`/`DataSource` version to publish
`POST /datasources/{name}/query` with an open query model. Omit `query` to skip
the endpoint. Only data sources can declare it.

Both `queryTypes` and `examples` are optional. Each schema describes the plugin
fields of a single query. For example, a plugin can support two models.

```cue
query: {
    queryTypes: [
        {name: "metrics", schema: {expr: string}},
        {name: "logs", schema: {limit: int}},
    ]
    examples: [{
        name: "Active targets"
        queryType: "metrics"
        saveModel: {expr: "up"}
    }]
}
```

The generated manifest stores the models and saved examples under `query`.
The full OpenAPI document adds [common fields](../tools/codegen/cuekind/query.cue)
such as `refId` and `intervalMs`. The generator inlines nested CUE definitions and
preserves literal choices. Use `close({expr: string})` to restrict a
model to `expr` and the shared fields.
One model applies directly to each item in `queries`. Multiple models use
`oneOf` per item, so a batch can mix types. By default, each model in a union
requires `queryType` equal to its name. Set `discriminators` on a model to use
other required values, such as `[{field: "mode", value: "range"}]`.

OpenAPI wraps each saved example in a request with a time range and applies
the selected model's discriminators. Generation reports incompatible discriminators,
invalid examples and conflicts with the SDK's query schema names.
The response maps each `refId` to frames, status and errors in `results`.
Execution uses `Handlers.QueryChunkedData`.
