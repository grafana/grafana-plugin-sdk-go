# Plugin manifests

`plugin.api.json` describes the plugin and the API groups it owns. Its kind is
`PluginManifest`. Each entry in `spec.apis` is a GroupDefinition value. The outer
`apiVersion` selects the schema for the entire document. Plugin-wide role declarations and bindings live in `spec.roles`; requested permissions live in `spec.access`.

```json
{
  "apiVersion": "apps.grafana.app/v1alpha1",
  "kind": "PluginManifest",
  "spec": {
    "id": "example-datasource",
    "title": "Example",
    "description": "An example plugin.",
    "version": "1.0.0",
    "server": true,
    "runnable": [],
    "apis": [
      {
        "group": "example.ext.grafana.app",
        "versions": [{"name": "v1", "served": true}],
        "kinds": {
          "Widget": {
            "resource": "widgets",
            "versions": {"v1": {}}
          }
        }
      }
    ]
  }
}
```

Import `github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio` and use `manifestio.Read` or `manifestio.Load` to validate a document.
Both reject unknown manifest fields, including when partial route loading is enabled.
A kind version without `schemas`, as `Widget` above, is an object with a required `spec` that
holds any JSON object, with the standard `apiVersion`, `kind` and `metadata` (`manifest.DefaultSchema`). Its
declared `schemas` must contain an object named after the kind with a `spec` property.
`DataSource` is the exception. Its `schemas.DataSourceJsonData` describes only the object
in `spec.jsonData`. Generation omits this entry when `jsonData` accepts any JSON object.
When rendering OpenAPI, the SDK adds the shared DataSource fields.
Readers also accept older manifests with a full `schemas.DataSource` entry.

The plugin ID is required: a lowercase DNS-style name of at most 63 characters,
ending in `-app` or `-datasource`. An app's ID names its settings group, so it has no dots. Grafana
stores every data source in one collection, told apart by a label whose value is the ID. Title,
description, and plugin release version are optional.
`server` declares whether this plugin serves gRPC handlers. It must be true when
`RunOpts.Handlers` or `RegisterGRPCServices` is configured. `server` must be set explicitly to a boolean. With false, `all` runs only the
background tasks, without a gRPC server. With no tasks, the process completes.

`runnable` describes available background tasks, for example:

```json
"runnable": [{"target": "sync", "description": "Synchronize remote data."}]
```

These become `Manifest.Runnables` (`[]manifest.Runnable`). Each target must
match exactly one `RunOpts.Runnables` implementation's `Runnable.Target()`, and every
implementation must be declared. Names must be 1–15 lowercase letters, digits or
hyphens, starting and ending with a letter or digit. `all` and `none` are reserved.
The names are safe as filenames and labels. Optional descriptions explain what each task does.
`runnable` declares available tasks. Select tasks at launch with `plugin.WithTargets`.

```go
plugin.Run(Configure, plugin.WithTargets("sync"))
// Or, for an already constructed configuration:
opts.Run(plugin.WithTargets("sync"))
```

Without a launch option, `plugin.Run` resolves `plugin.target` (environment
variable `GF_APP_TARGET`). The default is `all`. An explicit `WithTargets()`
selects all. The last selection wins.

The example uses a datasource plugin. An app plugin must declare the namespaced
`Settings` kind with resource `app` in the group named by its plugin ID.
`apis` is an array and can be empty for a datasource. Each group must equal the plugin ID
(for its settings API), equal `<pluginID>.datasource.grafana.app`, or be a valid DNS
subdomain ending in `.ext.grafana.app`. An app whose API is already deployed in a group ending in
`.ext.grafana.com` keeps that group. A group is a DNS subdomain of at most 253 characters, and at
most 128 when it has kinds, the longest group Grafana stores objects under. A kind's `resource` has
3 to 40 lowercase letters, digits or hyphens, and starts with a letter.
Group names must be unique. Dependency groups in a GroupDefinition's permissions
are not owned groups and do not have this restriction.

Use the generated manifest in `Configure`. This example assumes a server
with no declared runners. Register handlers on the returned options.

```go
func Configure(_ plugin.StandardConfig) (plugin.RunOpts, error) {
    return plugin.RunOpts{Manifest: manifestdata.PluginManifest()}, nil
}
```

The [test app](../testapp/pkg/testapp/app.go) takes `manifestdata.Config` and
registers both handlers and runners. If you distribute the manifest as a file,
call `manifestio.Load("plugin.api.json")` in `Configure`. For embedded
JSON, call `manifestio.Read(bytes.NewReader(manifestJSON))`.

`plugin.Run` validates the returned manifest before starting tracing, handlers
or runners. It uses the manifest ID and group names for authentication and
checks requested permissions for server readiness. The build ID can select
[configuration sections](configuration.md#share-a-grafana-customini) before
construction. The manifest must still supply its own ID.

The loader converts versioned files into the runtime `manifest.PluginManifest` type.
Writers use `apps.grafana.app/v1alpha1`. The loader also accepts
`app.grafana.app/v1alpha1`. For older readers, writers temporarily include
`plural` with the first letter of `resource` capitalized. For example, the
resource `app` produces `App`. The loader ignores `plural` and requires `resource`.

Each entry in `spec.apis`
declares `group` and `versions` directly. Resource wrappers inside the array
are rejected. The plugin's release `spec.version` and each group's served
API versions are independent of the document format version.

Use Kubernetes version names such as `v1`, `v2beta1` or `v3alpha2`.
Use decimal numbers without leading zeros. Set `preferredVersion` on the group
to choose a served version. By default, codegen and the JSON reader rank stable
versions ahead of beta and alpha versions, then compare numbers within each stage.
They exclude rewrite aliases and unserved versions. If none are served, the
preference stays empty.

Define resource names, scope, capabilities and hooks once under
`apis.<group>.kinds.<Kind>`. Each version in the generated JSON has a `schemas`
object keyed by schema name. The generator and `manifestio.Write` leave it out when it matches the
default: a kind that declares no spec, or `spec: {...}`, and with `definitions.manifestSchemas: false`.
The Go type of such a spec is `map[string]any`.

Grafana's API server registers some types in every group, so a kind cannot be named `Status`,
`WatchEvent`, `ListOptions` or after another of them, nor after another kind's list type
(`WidgetList` beside `Widget`). The `app` resource belongs to the group named by the plugin ID.
`GroupDefinition.CheckRegistration` reports these: `generate` and `openapi.Build` fail on them, and
`plugin.Run` logs a warning for each group and starts.


## Kind discovery

A discovery query returns a `KindDefinition` built from the plugin manifest.
The top-level `kind` identifies the response type. The declared kind name goes in
`spec.kind`. The response includes all versions of that kind.

```json
{
  "apiVersion": "apps.grafana.app/v1alpha1",
  "kind": "KindDefinition",
  "spec": {
    "plugin": "example-datasource",
    "group": "example.ext.grafana.app",
    "kind": "Widget",
    "resource": "widgets",
    "versions": {"v1": {}}
  }
}
```

Use `v1alpha1.NewKindDefinition(m, group, kind)` from
[`apis/apps/v1alpha1`](../apis/apps/v1alpha1)
to build the response. The SDK derives the three identifiers from the plugin ID,
API group and kind map key. The definition lives in the manifest and has no
separate storage, object metadata or status.

## Kind capabilities

Declare `capabilities` once per kind. It controls `search`, `storage`, `provisioning`,
`ui` and the shared `embed.reembedVersion`. Increment the revision when stored
objects need new embeddings. Each version defines the field paths in its own
`selectableFields`, `searchFields` and `embed.fields`, and the columns of its table
listing in `additionalPrinterColumns` (`name`, `type`, `jsonPath`, and optional `format`,
`description` and `priority`).

```cue
plugin: apis: "example.ext.grafana.app": kinds: Widget: {
    capabilities: {
        search: {global: true}
        storage: {listKeys: false}
        provisioning: {enabled: false}
        ui: {icon: "apps"}
        embed: {reembedVersion: 2}
    }
    versions: {
        v1: embed: fields: [{name: "title", path: "spec.title"}]
        v2: embed: fields: [{name: "title", path: "spec.displayName"}]
    }
}
```

In Go, read `widget.Capabilities.Embed.ReembedVersion` and
`widget.Versions["v2"].Embed.Fields`. The methods on `manifest.KindCapabilities`
apply endpoint defaults while preserving explicit `false` settings.

## Temporary AppManifest compatibility

Public conversions live in `github.com/grafana/grafana-app-sdk/app/pluginmanifest`.
The migration CLI reads legacy JSON through a private compatibility snapshot in its tools module.
Go declarations live in `manifest`. The `plugin` package loads and serves them.

`pluginmanifest.ExportAppManifests(manifest)` returns one legacy AppManifest v1alpha2 JSON document per
API group, in API order. A plugin with no APIs returns an empty slice. This is a temporary
projection for older Grafana loaders: plugin ID, release properties, server configuration,
runnables and legacy IAM grants are not represented in the exported documents.

`pluginmanifest.ImportAppManifests(manifest, readers...)` appends legacy documents to a copy of the supplied
plugin manifest, preserving its plugin properties. Duplicate or unowned groups and invalid
documents fail without returning partial results. Neither helper mutates its input.
There is no lossless round-trip promise, bundle, or metadata annotation.

`manifestio.Write(writer, manifest)` emits the native PluginManifest with GroupDefinitions.
New consumers should load that file with `manifestio.Load` or `manifestio.Read`.

## Temporary migration from plugin.json

Only use this temporary migration helper while the plugin has no
`plugin.api.json`. Once that file exists, use `manifestio.Load` or `manifestio.Read`;
an invalid modern manifest is an error, not a reason to fall back to plugin.json.
The derivation helper accepts readers and cannot check files, so the caller
must enforce this precedence.

Legacy `backend` becomes `server`. Legacy files do not declare runnable tasks; add those explicitly.

Use `manifestio.FromPluginJSON(reader)` with an open file or embedded data, and pass the returned manifest to `RunOpts.Manifest`.
It converts app and data source plugins.

For an app, conversion declares the plugin ID as an API group with a `v0alpha1`
namespaced `app` resource of kind `Settings`. Its fixed name is `instance`,
its spec accepts arbitrary settings, and it supports secure values and health.
For a data source, it declares the `<id>.datasource.grafana.app` group with a `v0alpha1`
`datasources` resource of kind `DataSource`. Its `jsonData` accepts arbitrary settings,
and it supports secure values, query and health. Its routes are declared on the kind, below
`/namespaces/{namespace}/datasources/{name}`. A data source that an app includes has a
`plugin.json` of its own: convert it on its own.
Backend plugins also get resource routes: `/resources` and `/resources/{path:*}`, each
a GET operation that answers every method (see [Routes for every method](#routes-for-every-method)).
Proxy routes retain their targets,
templates and method declarations. Unsupported path patterns and overlapping
patterns whose forwarding behavior cannot be preserved return errors.
Literal paths, named parameters and intermediate wildcards get explicit
trailing-slash aliases, so both forms are served without redirects or subtree
matching. Conversion probes the generated ServeMux patterns against the
supported legacy matching rules. Compatible wildcard and overlapping routes are
accepted; routes that change the upstream target or forwarded suffix fail.
Explicit HEAD declarations take precedence over GET fallback. OPTIONS operations
are retained in the published OpenAPI document.

A proxy host must call `routes.MatchProxyPath(route, request.URL.EscapedPath())`
after selecting a route, with a path relative to the API version. If it returns
false, return not found. Otherwise append its decoded suffix to the upstream
path. This preserves legacy wildcard behavior, including ignoring one trailing
slash and rejecting an empty tail. It does not perform the upstream request.

Legacy `iam.permissions` action/scope grants are preserved in
`manifest.PluginManifest.Access.Permissions`. This representation is temporary and may be
replaced. Versioned PluginManifest files can declare the same grants in
`spec.access.permissions`. These grants are declarations for Grafana; they do not
become API-group kind permissions or SDK readiness checks. The legacy AppManifest
schema remains separate from the native GroupDefinition schema. Other legacy UI metadata and role definitions are not converted.


## Route ownership

Declare an operation on one object under its kind version. For example, a Widget
can expose a `GET` operation at `/describe`.

```cue
plugin: apis: "testapp-app": kinds: Widget: versions: v1: routes: "/describe": GET: {
    operationId: "describeWidget"
    response: description: string
}
```

The JSON manifest and discovery response keep `/describe` in the Widget version’s
`routes` map. The router expands that path to
`/namespaces/{namespace}/widgets/{name}/describe` for a namespaced Widget or
`/widgets/{name}/describe` for a cluster-scoped Widget.

Declare independent endpoints under `versions.v1.routes.namespaced` or
`versions.v1.routes.cluster` in CUE. Generation writes those endpoints to
`versions[].openapi.paths` in JSON. Use `version.ResolvedPaths(group.Kinds)`
to get a combined map in Go. The returned map shares the original operations.
`routes.Parse(group, "v1", routes.Options{})` and OpenAPI export resolve the paths
automatically. For the namespaced Widget, `route.Declared` is
`/namespaces/{namespace}/widgets/{name}/describe` and `route.RequestPath()`
is `describe`. Use `route.Pattern` for ServeMux and `route.SpecPath` for OpenAPI.

The AppManifest importer translates version and kind routes. If OpenAPI paths
already exist, the importer discards the old routes and their schemas. Otherwise
it moves schemas into components and keeps existing component definitions.

## Additional APIs

Derivation reads only plugin.json. Append API definitions from another loaded PluginManifest to the result explicitly:

```go
manifest, err := manifestio.FromPluginJSON(pluginJSONReader)
if err != nil {
    return err
}
manifest.APIs = append(manifest.APIs, additionalAPI)
return manifest.Validate()
```

Here `additionalAPI` is a `manifest.GroupDefinition`. Group ownership and uniqueness
rules still apply. Derivation does not merge or override the generated settings
API with another definition.

Structural errors return no usable manifest. AppManifest v1alpha1,
v0 PluginSchema files, plugin discovery and deployment metadata are not loaded.

## Hook script validation

CUE generation compiles every Risor mutation, validation and conversion
script. A syntax error, unknown variable or statically incompatible result
type stops generation. Compilation does not run the script against an object.

The CLI checks scripts on JSON load. `grafana-plugin-sdk manifest` warns
and retains the declarations. Add `--strict` to reject invalid scripts.
The dev server displays warnings under **Invalid hook scripts**.

The SDK checks hook structure by default. Hosts can opt into compilation
by importing `github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck`.
Both `manifestio.Read` and `manifestio.Load` accept
the same options. Pass a callback in place of `nil` to collect warnings
instead of using the default logger.

```go
manifest, err := manifestio.Load("src/plugin.api.json",
    manifestio.WithScriptWarnings(manifestcheck.Scripts, nil))
```

For strict checks use `manifestio.WithStrictScripts(manifestcheck.Scripts)`.
A compilation error then returns an error and no manifest.

The script policy is independent of route handling. Missing required
properties and unsupported engines remain structural errors. An invalid
script still prevents the affected reviewer or converter from compiling.
Loading never drops a rule or switches it to a plugin callback.

## Partial route setup

Opt in when a running deployment should keep valid routes available despite route errors:

```go
manifest, err := manifestio.Load("src/plugin.api.json",
    manifestio.WithPartialRoutes(func(problem manifestio.RouteProblem) {
        logging.DefaultLogger.Warn("Skipping manifest route", "problem", problem.Error())
    }))
if err != nil {
    return plugin.RunOpts{}, err
}
return plugin.RunOpts{Manifest: manifest, Handlers: handlers}, nil
```

`ReadManifest` and `DeriveManifestFromPluginJSON` accept the same option. The callback is
required. Problems identify the group, version, path, method (when only one operation is
omitted), and reason. Malformed path objects are omitted as a unit. Legacy diagnostics retain
original route indexes, and each accepted legacy declaration must preserve the remaining
routes' matching behavior. Modern routes remain authoritative even if all of them are omitted;
deprecated routes are not revived.

The returned manifest contains only accepted route declarations. Invalid JSON documents,
unsupported versions, plugin identity, kind/schema and role errors remain fatal and return no
manifest. `Run` still rejects server/handler and runnable/target mismatches. Diagnostics can be
reported before a later fatal error; the returned error always takes precedence.

Hosts generating served OpenAPI opt in separately with
`openapi.BuildOptions{ReportRouteProblem: func(problem routes.Problem) { ... }}`.
This also isolates host-specific route errors and unresolved route references; invalid shared
schemas remain fatal. Register routes from the accepted manifest/parser output and publish the
filtered OpenAPI document, not the original declarations. The SDK does not rewrite arbitrary
HTTP handlers supplied by a plugin.

Build preparation and `ValidatePluginJSON` keep strict route validation. The devserver uses partial loading
and generation to show valid endpoints alongside a **Skipped routes** list with no Test buttons.
Files are never rewritten by partial loading.

## CUE generation

The `generate` command reads one `plugin` root per CUE package. Put generation
settings in `kinds/config.cue` under `config`. All kinds in a group and version
share a Go package at `<goGenPath>/<shortGroup>/<version>`. For example, the
`Widget` kind generates `WidgetSpec` and `WidgetKind()`. The latter returns a
`resource.Kind` with the API identity, scope, selectable fields and factories
for a fresh object and list. Read the OpenAPI schema from
`group.Kinds["Widget"].Versions["v1"].Schema`.
Use `write-openapi` to render the served OpenAPI document from `plugin.api.json`.

The authoring model does not need `apiVersion`, `kind` or `spec`. In `plugin.cue`:

```cue
package kinds

plugin: {
    id: "example-datasource"
    server: true
    apis: {
        "example.ext.grafana.app": {
            versions: v1: {}
            kinds: Widget: {
                resource: "widgets"
                versions: v1: schema: spec: title: string
            }
        }
    }
    runnable: [{
        target: "watcher"
        description: "Observe changes in an upstream service."
    }]
}
```

In `config.cue`:

```cue
package kinds

config: {
    codegen: {
        goGenPath: "pkg/apis"
        rtkGenPath: "src/generated"
    }
    definitions: pluginManifestPath: "src/plugin.api.json"
}
```

The generator adds the `apps.grafana.app/v1alpha1` PluginManifest envelope.
Configuration is omitted from JSON. Go generation defaults to enabled.
Set `config.codegen.tsEnabled: true` to generate TypeScript resource types.
Set `config.codegen.rtkGenPath` to [export OpenAPI and generate RTK Query
clients](openapi.md#generate-rtk-query-clients) independently.

Set `operatorState: true` on a kind to add `status.operatorStates` and
`status.additionalFields` to every version alongside its declared status fields.
The default is false. Only the generated schemas carry these fields.
See [Widget in the test app](../testapp/kinds/plugin.cue).

Each API group requires a `versions` map. Put shared properties in the
group's optional `kinds` map, keyed by the kind name. These include
`resource`, `clusterScoped`, `folderScoped`,
`fixedNames`, `namingStrategy`, `capabilities` and `hooks`. Each kind's `versions` map holds its
schema and field mappings for each version it supports. The key must name a
concrete version in the group. Group versions carry routes and serving
settings, including rewrites. A group can also serve routes without kinds.

The required `resource` field sets the URL path segment. CUE defaults it to the
lowercase kind name followed by `s`. Override it for irregular names, such as
`resource: "people"` for `Person`. Use `capabilities.ui.label` and
`capabilities.ui.labelPlural` for display text.

In Go, use `group.Kinds["Widget"].Versions["v1"]` for the schema and
`group.Kinds["Widget"].Hooks` for the rules.

The quoted map key sets the group. An explicit
`groupOverride` must agree with it. Without `appName`, generated names use the group with the `.ext.grafana.app`,
`.ext.grafana.com` or `.grafana.app` suffix removed and remaining dots replaced by hyphens. Groups are emitted in sorted order. Multi-API Go manifest filenames use the full
group name. If API groups share a short package name, their generated package
paths use the full group with punctuation replaced by underscores. TypeScript
output adds a full group folder when multiple APIs are generated:
`<tsGenPath>/<group>/<kind>/<version>/`. Single-API TypeScript paths are unchanged.

For routes declared in Go, see [Generate routes from go-restful](#generate-routes-from-go-restful).
A version can also merge paths and schemas from a saved OpenAPI 3.0 document:

```cue
v1alpha1: exampleV1alpha1 & {importOpenAPIFile: "v0alpha1.openapi.json"}
```

Use CUE's `&` and a quoted filename, relative to the CUE package directory.
JSON and YAML are supported. An import can add a new method to a path. Declaring the same method twice fails generation. Imported schemas are included in the manifest,
without generating extra Go or TypeScript types. Missing or malformed files fail generation.

Set `preferredVersion` on each group that needs an explicit choice. The
string names a version in that group's `versions` map.

```cue
plugin: apis: "example.ext.grafana.app": {
    preferredVersion: "v1"
    versions: {
        v1: exampleV1
        v1alpha1: exampleV1alpha1
    }
}
```

When omitted, codegen selects the lexicographically greatest concrete
version name. Set the field explicitly when that order differs from the
desired API preference.

Generation writes the CUE API groups as inline specs in `spec.apis`. Plugin properties and runnable descriptions
come from the root; runnable targets must match the Go implementations.
Leader election is not configured or managed by the SDK yet.

A version can declare an identical, manifest-only alias:

```cue
plugin: apis: {
    "example.ext.grafana.app": versions: {
        v1alpha1: exampleV1alpha1
        v0alpha1: {rewrite: v1alpha1}
    }
}
```

The output version is `{"name":"v0alpha1","rewrite":"v1alpha1"}`. No types,
clients, or schemas are generated for the alias. The target must be a concrete
version in the same group; missing targets, self-references, rewrite chains, and
extra alias properties fail generation. A quoted target name is also accepted.
Rewrite versions cannot be preferred. Grafana does not rewrite requests yet. The
devserver lists no endpoints for an alias, but sends a request to it as one to its target.

Declare [application settings](configuration.md) in `plugin.config`. Go generation
adds `Config` and its `ConfigPluginID` method to the manifest package. This
declaration stays out of `plugin.api.json`. The separate `config.cue` controls
generation.

When Go generation is enabled, the manifest package also exports

```go
func PluginManifest() manifest.PluginManifest
```

It constructs a Go literal and copies the existing generated API data, without
embedding or parsing a second JSON manifest. Validation happens during generation
and in `Run`; each call returns independent mutable data. It includes plugin properties, APIs, runnables, and
rewrite declarations. It is generated even when manifest JSON output is disabled.
No per-group `LocalManifest()` or `LocalGroupDefinition()` helper is generated. With multiple plugin
selectors, each plugin helper is placed in its own selector subdirectory to keep
the function names distinct.

With `definitions.genManifest: true` (the default), generation writes only
`plugin.api.json`, containing inline specs for all API groups.
Separate AppManifest JSON files are not emitted. Plugin properties in `spec` retain
the CUE declaration order. API entries use the GroupDefinition field order. The default plugin output is
`<definitions.path>/plugin.api.json`. With multiple selected roots it is
`<definitions.path>/<selector>/plugin.api.json`; an explicit `pluginManifestPath`
requires a single root. Invalid roots fail before files are written, including
when manifest output is disabled. The legacy AppManifest schema is kept separately for temporary compatibility.

## Declare kinds in Go

A kind's schema can come from Go types instead of CUE. The CUE manifest still declares the group, its
versions and kinds, and everything else about them. Set `goTypes: true` on a version, and put the types in
the package `generate` writes that version to, `<goGenPath>/<group>/<version>`:

```cue
plugin: apis: "sample.ext.grafana.app": {
    versions: v1: goTypes: true
    kinds: {
        Note: versions: v1: selectableFields: ["spec.widget"]
        Widget: versions: v1: schema: spec: title: string
    }
}
```

A kind with a `schema` keeps it, as `Widget` does. A kind without one is read from Go, so a group can
move one kind at a time. For a kind whose spec holds any JSON object in such a version, declare
`schema: spec: _`.

Declare the spec, and a status if the kind has one, in `pkg/apis/sample/v1`:

```go
package v1

// NoteSpec is a remark about a widget.
type NoteSpec struct {
    // Widget is the name of the widget the note is about.
    Widget string `json:"widget"`
    // +k8s:validation:minLength=1
    Text string `json:"text"`
}
```

`generate` writes `Note`, `NoteList` and the kind, client and manifest beside it. If the package
declares `Note` itself, as an API with Kubernetes types does, `generate` uses it and writes only the
functions and methods that are missing, such as `NewNote` and `NoteList.GetItems`. Files from other
generators, such as `zz_generated.deepcopy.go`, count as declared.

`deepcopy_gen.go` holds the deep copy methods that the package does not declare, written by Kubernetes'
deepcopy-gen for the kinds and the types they use. A kind with a field that has no fixed type, such as
`any`, is copied with reflection instead. Put `// +k8s:deepcopy-gen=package` in the package's `doc.go` to
add the package's other exported types, such as options and results. `// +k8s:deepcopy-gen=false` on a type
leaves it out.

The schemas come from Kubernetes' openapi-gen, so its rules apply:

- A field is required unless it has `omitempty`, `omitzero` or `// +optional`.
- `// +enum` on a string type lists its constants. The marker must be in the type's own doc comment.
- `// +k8s:validation:` markers set limits such as `minLength`, `maximum` and `pattern`.
- `// +default=` sets a default. `// +listType=map` and `// +listMapKey=` describe list merging.
- The schema does not set `additionalProperties: false`, which a CUE schema does.

The keys of a `secure` field that is a struct become the kind's secure keys, so omit `secure` in CUE. If
Go declares only the spec, or a map of secure values, list the keys in CUE.

### Declare route types in Go

In a version with `goTypes`, the types of a [custom route](#route-ownership) can come from Go too. CUE still
declares the path, method and `operationId`, and `generate` looks in the package for these structs:

| Go type | Holds |
| --- | --- |
| `<OperationId>RequestParams` | The query parameters, one for each field |
| `<OperationId>RequestBody` | The JSON request body |
| `<OperationId>Response` | The JSON response |

```cue
versions: v1: {
    goTypes: true
    routes: namespaced: "/search": GET: operationId: "findNotes"
}
```

```go
type FindNotesRequestParams struct {
    // Text is what to look for.
    Text  string `json:"text"`
    Limit *int32 `json:"limit,omitempty"`
}

// FindNotesResponse names a type that other routes can share.
type FindNotesResponse = NoteResults

type NoteResults struct {
    metav1.TypeMeta `json:",inline"`
    Items           []Note `json:"items"`
}
```

These are the names `generate` gives the types of a route written in CUE, so clients and servers stay
the same when you move one. Use an alias for a type with another name or from another package.

Each of the three comes from Go or CUE, not both. A route in such a version needs a response in one
of them. Header and cookie parameters stay in `request.parameters`. Query parameters are strings, numbers,
booleans or lists of them, and one without `omitempty` is required.

Each type is a named component of the version's OpenAPI. A kind that it holds, such as `Note`, is described as
the API returns it. To write the handlers and routes in Go as well, use [`goRestful`](#generate-routes-from-go-restful).

#### Return a Kubernetes Status

To return `metav1.Status` instead of a type of your own, declare the route without a `response` and alias
the type:

```cue
routes: namespaced: "/archive": POST: operationId: "archiveNotes"
```

```go
type ArchiveNotesResponse = metav1.Status
```

The server method and the client then use `*metav1.Status`:

```go
func (s *server) ArchiveNotes(ctx context.Context, namespace string, req v1.ArchiveNotesRequest) (*metav1.Status, error) {
    return &metav1.Status{
        TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Status"},
        Status:   metav1.StatusSuccess,
        Message:  "archived 3 notes",
    }, nil
}
```

Set `TypeMeta` yourself. A status returned this way is sent as HTTP 200, whatever its `Code`. To report a
failure, return an error such as `apierrors.NewNotFound(...)`: every route sends it as a `Status` with its
HTTP code, so a route needs no alias for that.

### Move a kind from CUE to Go

1. Copy its types from `<kind>_spec_gen.go` and `<kind>_status_gen.go` to a file of your own in the same
   package, such as `types.go`. You can rename the types they use, but not `<Kind>Spec` and `<Kind>Status`.
2. Set `goTypes: true` on the version, and delete the kind's `schema`.
3. Run `generate`. It removes its own files with the kind's types.
4. Compare the schemas in the manifest. The copied types do not carry CUE constraints such as enums, limits
   and defaults: add them as markers.

### Use types from another package

The types can be in another local package than the generated code, for example to serve two versions from
the same types. Set `goTypes` to its path from the module root:

```cue
versions: {
    v1: goTypes:       true
    v2alpha1: goTypes: "./pkg/apis/sample/v1"
}
```

The generated `v2alpha1` package then has aliases of them. Go cannot add methods to
types of another package, so the methods must exist there: declare them, or have a version of the group
generated in that package, as `v1` is here.

### How it works

`generate` reads the package's source, which need not compile. It then builds and runs a small program
in the package's directory to get the schemas. The module must require `k8s.io/kube-openapi`, which the
SDK does.

See [the test app's note and route](../testapp/pkg/apis/testappapp/v1alpha1/widgetnote.go).

## Generate core apps

A core app is an API group that is part of Grafana, so it has no plugin. Set `coreApp` and omit
the plugin's `id` and `server`:

```cue
config: codegen: coreApp: true
plugin: apis: "playlist.grafana.app": {...}
```

`generate` writes the Go types, clients and the group's manifest with its schemas in
`<goGenPath>/manifestdata`, and no `plugin.api.json`. A plugin without an ID remains an error, and so does a
core app that declares anything but `apis`, such as `roles` or `access`.

`manifestdata.Group()` returns the group's definition. With several groups, each function's name ends with
its group. Delete a `Group` function that you wrote there yourself.

For a version whose kinds are all [declared in Go](#declare-kinds-in-go), it also writes
`GetOpenAPIDefinitions`, which Grafana's API server reads, in `openapi_gen.go`. The function covers the kinds,
their lists and the types they use. Put `// +k8s:openapi-gen=true` in the package's `doc.go` to add its
other exported structs. A version that also has kinds written in CUE does not get the function.

To move a group off `hack/update-codegen.sh`, delete its `zz_generated.*` files, run `generate`, and remove
the group from the script. Keep the script for a group that uses its clientsets, informers, listers or
defaulting functions. `generate` does not write openapi-gen's list of API rule violations.

## Generate Go route servers

Go generation collects CUE route parameters, request bodies and responses in
`routes_gen.go` for each group and version. Use struct literals for plain payloads.
Constructors remain available when they set defaults or allocate collections.

Set `config.codegen.goServerEnabled: true` to generate `server_gen.go` alongside the Go
clients. The default is false. A group version can override it with `codegen.goServer`.
For example, to generate handlers for just one version, leave the global default
and enable that version.

```cue
plugin: apis: "sample.ext.grafana.app": versions: v1: {
    codegen: goServer: true
    routes: cluster: "/echo": POST: {
        operationId: "echo"
        request: body: message: string
        response: message: string
    }
}
```

Implement the generated interface in a plugin-owned file. The generator writes the
interface and HTTP bindings. Your implementation stays in your package across runs.

```go
type server struct{}

func (*server) Echo(ctx context.Context, req v1.EchoRequest) (*v1.EchoResponse, error) {
    return &v1.EchoResponse{Message: req.Body.Message}, nil
}

func newMux() *http.ServeMux {
    mux := http.NewServeMux()
    v1.RegisterRoutes(mux, &server{})
    return mux
}
```

Set `handlers.CallRoute = routes.NewHandler(newMux())`. Each registration function
accepts the same mux, so versions and kinds can share it. A version's `RouteServer`
uses the client signatures. Namespaced methods receive the namespace after the context.
A kind gets its own interface and registration function, such as `WidgetRouteServer`
and `RegisterWidgetRoutes`. Its methods take a `resource.Identifier`. Access the original
request and parent through `routes.RequestFromContext(ctx)`.

Bindings read path values, scalar and repeated query parameters, headers and JSON bodies.
They check required query parameters, headers and cookies and return HTTP 400 for
decoding errors. Handlers remain responsible for business validation. Successful results
are JSON with HTTP 200. API status errors retain their HTTP status and message.
Other errors produce a generic HTTP 500. Use an HTTP handler for streaming or custom
response formats. Proxy and imported OpenAPI operations have no generated bindings.

Route data uses plain Go types by default. Use `responseKind` for an existing kind.
For custom responses, `responseMetadata.typeMeta: true` adds `apiVersion` and `kind`.
Object and list metadata imply type metadata.

See [the test app](../testapp/pkg/testapp/routes.go) for a mux combining CUE and Go routes.

## Generate routes from go-restful

Set `goRestful` on a group version to the local Go package that owns its routes.
The package path is relative to the directory where you run `generate`.

```cue
plugin: apis: "sample.ext.grafana.app": versions: v1: {
    goRestful: "./pkg/greeting"
}
```

Export `WebServices` from that package. It can take one struct of dependencies,
or no arguments if the routes have none. `generate` builds a small program that
calls it. If the package does not build, such as when it uses generated code
that `generate` has not written yet, `generate` writes the Go code without its
routes and builds the package again. Give each operation
a stable name with `Operation` and describe its parameters and response types.

```go
package greeting

import "github.com/emicklei/go-restful/v3"

type Greeting struct {
    Message string `json:"message"`
}

type Handlers struct {
    Greet func(string) string
}

func WebServices(h Handlers) []*restful.WebService {
    ws := new(restful.WebService).Path("/apis/sample.ext.grafana.app/v1").Produces(restful.MIME_JSON)
    ws.Route(ws.GET("/greet/{person}").To(h.greet).
        Operation("greetPerson").
        Param(ws.PathParameter("person", "Who to greet").DataType("string")).
        Returns(200, "Greeting", Greeting{}))
    return []*restful.WebService{ws}
}

func (h Handlers) greet(req *restful.Request, res *restful.Response) {
    _ = res.WriteEntity(Greeting{Message: h.Greet(req.PathParameter("person"))})
}
```

To declare Grafana checks, use the constants from the SDK's `routes` package.
For example, a preview operation on a widget can require read access to widgets and accept a missing parent.

```go
ws.Route(ws.POST("/namespaces/{namespace}/widgets/{name}/preview").
    To(preview).
    Operation("previewWidget").
    Metadata(routes.ExtensionAuthzResource, "widgets").
    Metadata(routes.ExtensionAuthzVerb, "get").
    Metadata(routes.ExtensionAllowMissingParent, true).
    Metadata(routes.ExtensionLongRunning, true))
```

Use a unique operation ID for each method and path. The exporter only copies these
four metadata keys. Declare a key once, through either `Metadata` or `AddExtension`.
The host applies the checks. Long-running routes can outlive the usual request timeout.

Register the services with the existing HTTP adapter in the plugin.

```go
container := restful.NewContainer()
deps := greeting.Handlers{Greet: func(name string) string { return "Hello, " + name }}
for _, ws := range greeting.WebServices(deps) {
    container.Add(ws)
}
handlers.CallRoute = routes.NewHandler(container)
```

Run `go tool grafana-plugin-sdk generate --source kinds` from the plugin module.
Keep the SDK tools module in `go.mod` at the CLI version. The CLI builds and runs
a temporary Go program that imports the package and calls `WebServices`. Package
initializers run too. Keep the factory deterministic, avoid writing to stdout,
and keep the package buildable before the first generation.

During generation, the CLI passes the zero value of the struct. Bind methods in
`WebServices` and use clients and other dependencies only when a request arrives.
The CLI collects route descriptions without calling handlers.

The CLI converts the services to OpenAPI 3 in memory. Operations and schemas
flow into the PluginManifest, OpenAPI export and enabled RTK clients. The Go
package owns the handlers and types. Generation leaves its files untouched.

Each path must start with `/apis/<group>/<version>/`. CUE routes can share
the same version. Duplicate methods on a path fail generation. Choose one of
`goRestful` and `importOpenAPIFile` per version. A Go provider takes precedence
over automatic OpenAPI file discovery.

See the [test app provider](../testapp/pkg/greeting/routes.go) and its
[registration alongside standard HTTP handlers](../testapp/pkg/testapp/routes.go).

## Keeping plugin.api.json current

`mage generate:kinds` invokes `generate --source kinds --plugin-dir src` for app
plugins. `--plugin-dir` writes the CUE PluginManifest to that directory and checks
it against `plugin.json` before writing any generated files. It requires manifest
output to be enabled and one plugin root. All plugin properties come from CUE;
include the settings API and legacy route coverage required by plugin.json.

Generation removes obsolete generated code in the kind/version directories it
writes. It leaves `app-sdk-manifest.json` alone.

## Build-time preparation

Mage app builds require `src/plugin.api.json` and check it against `src/plugin.json`.
Set `Config.PluginJSONPath` to select a different directory. Run `mage generate:kinds`
before the build to create or refresh the file from CUE.

For hosts that still read an AppManifest, export it after generation. The command
requires exactly one API after excluding a group that contains only app settings.
It refuses to overwrite a file for another group.

```sh
grafana-plugin-sdk manifest --plugin-dir src --export-app-manifest
```

To migrate an app without CUE, derive settings from `plugin.json` and import any
existing AppManifest files explicitly. Use `--update` with `--app-manifest` to
replace matching groups in an existing `plugin.api.json`.

```sh
grafana-plugin-sdk manifest --plugin-dir src \
  --app-manifest src/app-sdk-manifest.json
```

Omit `--app-manifest` when no additional AppManifest exists, or repeat it for
multiple APIs. These inputs are used only on first creation. Once plugin.api.json
exists, builds only validate it; code generation keeps it current (see
[above](#keeping-pluginapijson-current)).

The same step is available as
`tools/v3/manifest.Ensure(pluginDir, appManifestFiles...)`.
Schedule it before frontend packaging so both JSON files are bundled.

`manifestio.ValidatePluginJSON(manifest, reader)` checks app or data source identity, legacy IAM grants,
the settings or data source API, and required route shapes and methods (including HEAD fallback).
Additional APIs and routes are allowed. Added routes intersecting legacy routes
must retain their proxy configuration, authorization checks and forwarded suffix.
The comparison is conservative: replacing a legacy route with differently shaped
routes is not accepted merely because sampled requests happen to match.
Other plugin.json metadata, including UI fields and executable information, is
not represented by this compatibility check.

Manifest structure is checked before startup. `spec.server` must be an explicit
boolean; omission and `null` are errors. Unknown PluginManifest fields are errors,
including misspelled runnable fields. Standard `metadata` and `status` are accepted.
The PluginManifest version determines how to decode each group. Partial route
loading does not relax these structural checks.

## Plugin access

Declare user roles under `plugin.roles` and requested permissions under `plugin.access`, across all API groups and versions:

```cue
roles: {
 declare: reader: {
  title: "Example reader"
  description: "Read and describe widgets."
  kinds: [{kind: "Widget", permissionSet: "viewer"}]
 }
 bindings: viewer: ["reader"]
}
access: {
 kinds: [{group: "folder.grafana.app", resource: "folders", actions: ["get", "list"]}]
 delegated: [{group: "dashboard.grafana.app", resource: "dashboards", actions: ["get"]}]
 permissions: [{action: "plugins.app:access", scope: "plugins:id:example"}]
}
```

Role names and binding references without `:` are prefixed with the plugin ID during generation:
`reader` becomes `example-app:reader` for plugin ID `example-app`. Names containing `:` stay
unchanged. Declaring both `reader` and `example-app:reader` is an error, even if their grants match.
This shorthand applies to CUE; generated JSON and Go use the qualified names.

Generation resolves an omitted role grant's `group` only when its kind
exists in exactly one owned group. Multiple versions of that group count as one match.
An ambiguous or missing match fails generation; specify the group explicitly to disambiguate.
An explicit group must be declared in `plugin.apis`, and the referenced kind must belong to that
group. Generation reports the role, group, and kind when a reference is invalid.
Generated JSON always includes groups. External `access.kinds` and `access.delegated` require
an explicit group. Access has no version field. Use either `permissionSet` or `verbs` for a kind grant.

When `roles.declare` is omitted, generation supplies plugin-wide reader, editor and admin roles for
all declared kinds. When `bindings` is omitted, viewer receives reader, editor receives
reader and editor, and admin receives reader, editor, and admin. Only declared plugin roles
with those conventional names are included. Explicit bindings, including `{}`, are preserved.
An explicit empty `roles: declare: {}` suppresses those defaults.

Bindings currently support only `viewer`, `editor`, and `admin`. Additional binding groups
are deferred until their host behavior is defined. Native manifests reject `bindings.additional`;
legacy AppManifest import rejects populated `roleBindings.additional` rather than dropping it.

`access.kinds` grants the plugin's identity access and delegates that access on caller tokens.
`access.delegated` narrows caller tokens only. Token exchange audiences and CAP readiness use
these plugin-wide declarations. Legacy IAM `permissions` remain action/scope declarations for
Grafana and are not checked by SDK readiness.

Temporary AppManifest import qualifies role grants with the document's group and merges roles
and bindings. Matching role names must have compatible titles and descriptions. Export filters
role grants and bindings for each group, repeats external kind permissions, and omits plugin-only IAM grants.

## Routes for every method

A route declared with the method `"*"` answers every method: a backend that serves its
own paths below `/resources`, as plugin.json apps do, declares them this way.

```cue
routes: "/resources/{path:*}": "*": {
 operationId: "resourcesGetPath"
 request: {}
 response: {[string]: _}
}
```

The generator writes it as a GET operation with `x-grafana-any-method: true`, and the
Go types and client are a GET route's. `routes.Parse` serves that operation for HEAD,
POST, PUT, PATCH, DELETE and OPTIONS too, unless the path declares an operation for the
method. OPTIONS implies no access check verb, so a route whose `authz` names no verb does
not answer OPTIONS. A published OpenAPI document has the GET operation only. A path that
declares `"*"` cannot also declare GET.

## Route authorization

Routes declare their permission requirements; roles grant the matching kind permissions.
For example, on the Widget kind:

```cue
routes: "/describe": GET: {
 operationId: "describeWidget"
 authz: {resource: "widgets", verb: "get"}
 request: {}
 response: {description: string}
}
```

A role grants that check with `{kind: "Widget", verbs: ["get"]}` in its `kinds`
list. The group is the route's API group; the referenced kind must belong to that group.
The generator emits `x-grafana-declared-authz-resource` and `x-grafana-declared-authz-verb`.
The check uses the resource and verb only. The route path does not set a subresource.
The Grafana host uses those declarations when authorizing requests. This does not add a new
permission check inside the plugin's handler or make the local devserver an authorization server.

`roles.declare.<name>.routes` is unsupported. Legacy AppManifest import rejects populated role
route lists, since route names alone cannot be faithfully translated into permission grants.
The test app's describe route checks read access to widgets. The reader role grants it
through the Widget viewer permission set.

Kinds are namespaced by default. Declare `clusterScoped: {}` for a cluster-wide
kind or `clusterScoped: {userReadable: true}` to allow end users to get and list it.
In Go, a nil `KindDefinition.ClusterScoped` means namespaced. The AppManifest
adapter translates the legacy string `scope` at import and export.

GroupDefinition identifies an API by `group`; plugin identity and display name
belong to the enclosing PluginManifest. Legacy AppManifest export fills `appName`
and `appDisplayName` from the plugin ID and name.

`plugin.title` is the display name, and `plugin.description` describes the plugin.
Both are optional. Legacy derivation maps `plugin.json` `name` to `title` and
`info.description` to `description`; compatibility checks compare these fields when
they are present in `plugin.json`.

A CUE kind named `DataSource` must use `resource: "datasources"` and the default namespaced scope. These are the defaults
when omitted. Generation rejects conflicting values before producing JSON.

`DataSource` must declare `health`. Declare [`query`](openapi.md#datasource-queries) to expose the query endpoint.
`Settings` with resource `app` must be namespaced and explicitly declare `health`.
Health cannot be disabled for either kind.

Every app plugin, whose ID ends in `-app`, declares `Settings` with resource
`app` in the API group named by its ID. Validation rejects an app manifest
without it. Datasource plugins do not need it.

A resolved path must have one owner. Declaring the same path on both a kind
and its API version fails validation, even if the methods differ or partial
loading is enabled.

Partial loading also reports and omits role grants whose declared subresources
were lost when invalid routes were removed. A grant remains if another version
still supplies that subresource. Undeclared role references remain errors.
