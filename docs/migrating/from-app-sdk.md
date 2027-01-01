# From grafana-app-sdk to v3

For apps built on `github.com/grafana/grafana-app-sdk`. Start with
[the steps every port follows](README.md): plan first, and report what is missing.

Start the plan with the migration check. It changes nothing, and lists every use of grafana-app-sdk
and plugin SDK v0 with where it goes in v3, what v3 does not have, the modules that have to move
first, and the project files and generated code to change. Run it outside the app's module graph,
at the v3 version you will require:

```sh
go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> \
  migrate --check ./...
```

`migrate` is not in `v3.0.0-alpha.1`: use a later tag, or a commit of the `v3` branch. Up to
`v3.0.0-alpha.6`, add `--from app-sdk`. Later versions find the SDKs the plugin uses, and move a
plugin on plugin SDK v0 and grafana-app-sdk in one run.

Add `--json` for a report to process. Its verdict is `stay` (stay on grafana-app-sdk), `blocked` (a
dependency has to move first), `decide` (choose whether to retain app-sdk watchers through an adapter or finish a native port) or `ready`.

To start the port, run it without `--check`, on a clean working tree:

```sh
go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> \
  migrate ./...
```

It rewrites the app's own files: import paths, names that move to another package,
`obj.GetStaticMetadata()` chains such as `.Name` and `.Identifier()`, a `meta := obj.GetStaticMetadata()`
variable that is only read for its fields, and
the generated client constructors (`New<Kind>ClientFromGenerator` becomes `…FromRegistry`), and the
`resource.ClientGenerator` parameters and fields that only pass the value on to the app's own code
and generated clients (they become `*resourceclient.ClientRegistry`), and the
`plugin.BuildClientGenerator` call that made the value (see [Resource clients](#resource-clients)), and
a `resource.Kind` literal built with `resource.NewSimpleSchema` (see [Objects and metadata](#objects-and-metadata)). It
also changes the CUE sources as [Kinds and code generation](#kinds-and-code-generation) lists. A
name that v3 does not have, or a function whose signature changes, keeps its old import. Above each declaration with uses to
change by hand, it writes a `// TODO(v3):` comment that says what to do. It leaves generated files:
regenerate them with the v3 CLI (see [Kinds and code generation](#kinds-and-code-generation)).
Review the diff, then work through the `TODO(v3)` comments and the rest of the report.

## What changes

v3 serves explicitly registered handlers through `plugin.Run(Configure)`, where `Configure`
takes a [generated or hand-written config](../configuration.md) struct or `plugin.StandardConfig` and
returns `(plugin.RunOpts, error)`. The SDK handles version, build info, config
checks and defaults before construction. Return partially built options with
any error so the SDK can run cleanup. Use `opts.Run()` for already-built options.
Admission, conversion and data handlers implement the generated `genproto/v3/plugin` services.
Routes can use `routes.NewHandler(http.Handler)`. A health check goes in
`RunOpts.Handlers.CheckHealth`; `plugin.CheckHealthHandlerFunc` adapts a function.
Set data handlers implementing `pluginproto.DataServiceServer` in
`RunOpts.Handlers.QueryChunkedData`. Functions can use
`plugin.QueryChunkedDataHandlerFunc` or `plugin.CallRouteHandlerFunc` to implement the
generated streaming services.
Construct dependencies in `Configure` and pass them to the handlers that need them.
HTTP route handlers use `routes.RequestFromContext(ctx)` to read the original
`pluginproto.CallRouteRequest`; its `GetResource()` supplies the parent and secure values.
Treat that request as read-only. `resource.RouteRequestInfo` and its context helpers
are removed. Use slices of `resource.Kind` instead of the deprecated
`resource.SchemaGroup` and `SimpleSchemaGroup` helpers.
`app.Provider`, `app.Config`, `app.App`, `simple.App` and their adapters are gone.
AppManifest documents describe APIs for code generation and clients; RunOpts.Manifest declares the plugin and its server and background tasks.

Two apps ported in [app-examples#153](https://github.com/grafana/app-examples/pull/153) show
the result:

- example-todo-app: no v2 handlers. It
  registers admission and conversion handlers, and builds its clients with `grafanaclient.New` and
  `resourceclient.NewClientRegistry`.
- example-appsdktest-app: had v2
  `CallResource` and `CheckHealth` handlers, and moves them to a route and a v3 health check (see
  [moving the v2 handlers](from-plugin-sdk-v0.md#apps-move-the-v2-handlers)). It also registers
  admission, a go-restful route container through `routes.NewHandler`, and two background
  tasks as `RunOpts.Runnables`.

Each app's `PLUGIN_SDK_V3.md` lists every change and names the `v3` commit it builds on.
The SDK's [test app](../../testapp) uses each feature of `plugin.Run` once, and always matches
the current API.

### Process settings

app-sdk apps pass their own settings to the app factory through `app.SpecificConfig`, and often
read more with `os.Getenv`. In v3 these are the plugin's [process configuration](../configuration.md):
declare them in `plugin.config` in `plugin.cue`, or as a Go struct, and take that type in
`Configure`. `plugin.Run` loads them from the `--config` file, `cfg:` properties and the
environment, applies defaults and `Validate() error`, and calls `Configure` only when they are valid.
`--config-check` checks them without starting the plugin.

The variable names follow the field path. A field `gateway.url` reads `GF_PLUGIN_APP_GATEWAY_URL`,
or `GF_PLUGIN_<PLUGIN_ID>_APP_GATEWAY_URL` for one plugin, and `app_gateway_url` under
`[plugin.<id>]` in Grafana's configuration. To keep reading a variable such as `AI_GATEWAY_URL` while
deployments move, list it on the field: `legacyEnvVar:"AI_GATEWAY_URL"` in Go, or
`@legacyEnvVar("AI_GATEWAY_URL")` in `plugin.config`. The SDK logs a warning each time it reads one.

An app that keeps app-sdk can load the same struct with app-sdk's `plugin.RunWithConfig`, which
passes it to the provider, for example as `app.SpecificConfig`.

Settings that differ per app instance, such as plugin.json `jsonData` read from
`backend.AppInstanceSettings`, stay in the app's settings resource.

## Imports

Replace `github.com/grafana/grafana-app-sdk/` with `github.com/grafana/grafana-plugin-sdk-go/v3/` for
these packages, including in generated code:

`plugin`, `resource`, `metrics`, `routes`, `searchfields`

| app-sdk | v3 |
| --- | --- |
| `app` declarations | `…/v3/manifest`. Use `manifest.RawSchema` and `manifest.RawSchemaFromMap` for OpenAPI schemas. |
| `github.com/grafana/grafana-app-sdk/logging` (its own module) | `…/v3/logging` |
| `k8s` (the resource client) | `resourceclient` |
| `k8s.ParseKubernetesError` | `resourceclient.ParseAPIError` |
| `app.Config`, `app.Provider`, `app.App`, `simple.App` | Construct dependencies and handlers in `Configure`, then call `plugin.Run(Configure)`. |
| `app.SpecificConfig`, settings read with `os.Getenv` | The config struct `Configure` takes (see [Process settings](#process-settings)). |
| `plugin.WithKubeConfig`, `plugin.WithClientGenerator` | Call `grafanaclient.New(grafanaclient.WithAudiences(manifest.TokenExchangeAudiences(m)...))`, then `resourceclient.NewClientRegistry(client, resourceclient.DefaultClientConfig())` if handlers need resource clients. |
| `plugin.NewLogger` | Removed. The default logger writes plugin JSON under go-plugin and slog text otherwise. |
| `plugin.WithAppFunc`, `WithManageOpts` (v2 handlers) | Routes and health checks (see [From plugin SDK v0](from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) |
| `simple.SetTraceProvider` | Removed. `plugin.Run` sets up tracing from shared settings. Use `otel.Tracer(name)`. |
| `k8s.SetTracer`, `operator.SetTracer` | Removed. Use `otel.Tracer(name)`. |
| `metrics.Provider`, `PrometheusCollectors()` | `metrics.Register` on `prometheus.DefaultRegisterer` |
| `k8s.Converter`, `k8s.RawKind` | Implement `pluginproto.ConversionServiceServer` directly. |
| Webhook servers for admission and conversion | Set `RunOpts.Handlers.Admission` and `RunOpts.Handlers.Conversion` to generated service implementations. |
| `resource.AdmissionRequest`, validating/mutating admission controllers | Risor rules in the kind's `hooks`, and `pluginproto.AdmissionServiceServer` in `RunOpts.Handlers.Admission` for the rest (see [Routes and admission](#routes-and-admission)). |
| `app.CustomRouteRequest` route handlers, `AppManagedKind.CustomRoutes`, `AppConfig.VersionedCustomRoutes` | Generated route interfaces or an `http.Handler`, served with `routes.NewHandler` (see [Routes and admission](#routes-and-admission)). |
| `MultiRunner`, `SingletonRunner`, `DynamicMultiRunner` | Register background tasks in `RunOpts.Runnables`; `plugin.Run` owns their lifecycle. |
| Mage build targets (`grafana-plugin-sdk-go/build`) | `github.com/grafana/grafana-plugin-sdk-go/tools/v3/build` |
| Generated `RemoteManifest()`, `app.NewAPIServerManifest`, `app.NewOnDiskManifest`, `Manifest.Location` and `ManifestLocation` | Use `manifestio.Load`, `manifestio.Read`, or generated `PluginManifest()`. API groups are `manifest.GroupDefinition` values in `manifest.PluginManifest.APIs`; there is no per-group loader or public local helper. |

## Background work and health

Construct Grafana clients with `grafanaclient.New`. For background calls, set a request namespace
with `auth.WithRequestNamespace`, or explicitly opt into `grafanaclient.WithAllNamespaces()`.
A handler's calls act as its caller. For work the app does on its own behalf, such as updating a
status the caller may not write, pass `auth.AsApp(ctx)`; the calls stay in the request's namespace.
Token exchange takes precedence over deprecated bearer credentials; partial exchange configuration
returns an error. `WithRequireCaller()` requires token exchange.

Register `plugin.Runnable` values in `RunOpts.Runnables`. Each has `Target()`, `Run(ctx)` and `HealthCheck(ctx)`.
`plugin.WithTargets(...)` passed to `plugin.Run` or `opts.Run` selects the launch targets.
Without that option, `plugin.target` (`GF_APP_TARGET`) defaults to `all`, starting the declared server and every runner.
This changes what `GF_APP_TARGET` means. app-sdk's `plugin.Run` always served the API and read the
variable as the App's runnables to start beside it: `GF_APP_TARGET=informers` served the API and
ran the informers. In v3 a target is a whole process role, and a named target does not serve the
API. To split an app across deployments, run one with `GF_APP_TARGET=none` for the API and one
with the background targets, such as `GF_APP_TARGET=informers`.
Explicit names run only those runners, without gRPC or incoming authentication setup; `none`
starts only gRPC. Runners must return when canceled. With named targets, `Run` returns when
all runners finish; a runner error cancels the others and is returned.
When gRPC is running, selected runners contribute to `/healthz` through `HealthCheck(ctx)`.
Set `Healthy` and `Ready` for additional process probes; `CheckHealth` checks the settings on a request.
Authentication uses shared settings and `RunOpts.Manifest`, a `manifest.PluginManifest` containing the plugin ID
and owned groups. Use `manifestdata.PluginManifest()`, load `plugin.api.json` with `manifestio.Load`, or embed it and call
`manifestio.Read`. The ID is required. Groups must equal the ID, equal
`<pluginID>.datasource.grafana.app`, or end in `.ext.grafana.app` (or `.ext.grafana.com`, for a
group already deployed);
see [Plugin manifests](../plugin-manifest.md).
`manifest.TokenExchangeAudiences` is for outgoing calls, including dependency groups.

### Retaining app-sdk watchers during migration

Native v3 delivers no resource events yet. An app that needs its watchers and reconcilers can keep
them on app-sdk while the rest moves:

- app-sdk's `plugin.Run(provider)` serves the App over the v3 protocol and runs its runner, with
  no source changes.
- A plugin that builds its own `RunOpts` registers the initialized app-sdk `*simple.App` as a
  runnable. Its target is `informers`; its `Run` and `HealthCheck` cover only the informers and
  their watchers and reconcilers, not runners added with `AddRunnable`. Use app-sdk's
  `appadapter.Runnable(target, runner)` to run another app-sdk runner, such as `a.Runner()`, or to
  choose another target.

Declare the target with the plugin's other runnables:

```cue
plugin: {
	server: true // the plugin serves its v3 handlers
	runnable: [{target: "informers", description: "app-sdk watchers and reconcilers"}]
}
```

```go
opts := plugin.RunOpts{
	Manifest:  apis.PluginManifest(),
	Handlers:  handlers, // v3 routes and admission
	Runnables: []plugin.Runnable{a},
}
```

`a` is the initialized `*simple.App`, `apis` the plugin's generated package and `handlers` the
plugin's v3 handlers (see [Routes and admission](#routes-and-admission)). Register only one
runnable that starts the informers: `a` and `a.Runner()` both do. Leave the watcher code, its
app-sdk resource types and its client configuration as they are, and run `migrate` with package
patterns that exclude those packages. The plugin keeps linking app-sdk and its watch clients until
that work is ported.

## Routes and admission

For CUE routes, enable [generated Go handlers](../plugin-manifest.md#generate-go-route-servers)
with `config.codegen.goServerEnabled: true`. Implement the generated interfaces and
register them on a shared mux. Use plain request params and response fields.
Set `responseMetadata: typeMeta: true` for a resource-shaped response or
`responseKind` to reuse an existing kind. For [go-restful routes](../plugin-manifest.md#generate-routes-from-go-restful),
declare Grafana access checks with `Metadata` on the Go route. Pass clients and
other dependencies in a single struct to `WebServices`. Bind handler methods
there and use the clients inside the handlers. Generation passes the zero struct.

A route's `authz` declares a resource and a verb, and Grafana checks those. `migrate` removes each
route's `authz.subresource` from the CUE. It also removes each role grant such as `Widget/approve`
that names one: in v3, `Kind/name` grants only a route of the kind whose path starts with `name`, and
generate rejects any other. A TODO(v3) comment keeps the removed grant. Grant the kind's verb to the
roles that need the route. Remove `x-grafana-declared-authz-subresource` from hand-written Go and
JSON, which `migrate --check` lists.

Replace `AdmissionCapabilities`, `MutationCapability` and `ValidationCapability`
with [kind hooks](../specs/router-admission.md). Declare one mutation and a
list of validation rules in `plugin.apis.<group>.kinds.<Kind>.hooks`, or use `manifest.AdmissionHook` on
`manifest.KindDefinition.Hooks`. Prefer Risor for local validation and mutation: Grafana runs the rule
without calling the plugin. Use `engine: "plugin"` for a backend callback, which is called on each write.

The `plugin.cue` that `migrate` writes turns a kind's app-sdk `validation` and `mutation` into
plugin hooks for the versions that declared them, with the operations in upper case, so the app's
Go validators and mutators keep working. Move each check or default that depends only on the
object to a Risor rule, then delete its Go function.

A kind's hook has one list of operations for all its versions. When the app-sdk versions of a kind
list different operations, `plugin.cue` declares all of them for each version that has the hook, so
a version's Go handler is also called for operations it did not list. `migrate` marks each such kind
with a `TODO(v3)` comment in `plugin.cue`, and `--check` reports it. Check that each handler accepts
the added operations. For validation, you can instead declare a rule for each version, with its own
operations.

Then port the app-sdk route handlers and admission functions to v3 handlers. `migrate` writes the
admission handler for an app built with `simple.NewApp` (see [App wiring](#app-wiring)), and marks
each other one with a `TODO(v3)` comment.

A route handler, `func(context.Context, app.CustomRouteResponseWriter, *app.CustomRouteRequest) error`,
becomes a method of the interface generated for its CUE route. A kind's routes
(`AppManagedKind.CustomRoutes`) get their own interface, such as `FooRouteServer`, and a version's
routes (`AppConfig.VersionedCustomRoutes`) get `RouteServer`. Register them on one mux and serve
it with `routes.NewHandler`:

```go
mux := http.NewServeMux()
v1.RegisterFooRoutes(mux, server) // AppManagedKind.CustomRoutes
v1.RegisterRoutes(mux, server)    // AppConfig.VersionedCustomRoutes

opts := plugin.RunOpts{
	Handlers: plugin.Handlers{
		CallRoute: routes.NewHandler(mux),
		Admission: admission{},
	},
}
```

A handler that is not generated is an `http.Handler` on the same mux. It reads the call, with its
resource identifier, parent object and secure values, from `routes.RequestFromContext(ctx)`. A
route that only reads and writes the app's own kinds can go: Grafana serves the kinds under
`/apis/<group>/<version>/`.

Until a handler is ported, its request keeps app-sdk's types, such as the `resource.FullIdentifier`
in `ResourceIdentifier`. Where code fills one with a literal, as a test does, `migrate` keeps that
literal on app-sdk. It marks other values whose type moves to v3, which no longer fit the field.

`Handlers.Admission` is a `pluginproto.AdmissionServiceServer`, which Grafana calls for the kinds
whose hooks use `engine: "plugin"`. Its `AdmissionReview` takes the operation, the kind, and the
object and old object as JSON (`GetObjectBytes`, `GetOldObjectBytes`), which decode into the
generated types. It returns an `AdmissionReviewResponse`:

- To admit the object, set `Allowed`. A mutation puts the whole mutated object, as JSON, in
  `ObjectBytes`.
- To deny it, set an `Error`: a `pluginproto.StatusResult` with the status code and reason that
  a `resource.AdmissionError` carried.
- `Warnings` adds warnings to the response.

The caller is in the context (`types.AuthInfoFrom(ctx)`), in place of `UserInfo`. See
[the test app](../../testapp/pkg/testapp/admission.go) for a mutation and validation in one
handler.

### App wiring

`migrate` writes these handlers for an app built with `simple.NewApp`. It rewrites a function with
the results `(app.App, error)` that returns the app made by `simple.NewApp(simple.AppConfig{…})`:

- `Handler` is served with `routes.NewHandler` as `Handlers.CallRoute`.
- Each `AddRunnable(r)` puts `r` in `RunOpts.Runnables`. A `plugin.Runnable` also has
  `Target() string`, returning a target declared in the plugin manifest's `runnable`, and
  `HealthCheck(context.Context) error`. When the module declares `r`'s type and its
  `Run(context.Context) error`, `migrate` adds the methods it lacks after `Run`, and declares the
  target in the `plugin.cue` it writes. The target is the type's name in lower case with hyphens,
  such as `api-test-job` for `apiTestJob`. For a type named `Runner`, it is the package's name.
  The `HealthCheck` it adds returns nil and is marked: make it report whether the runner works.
  A type added twice, or one whose `Target` does not return a constant, keeps its note.
- A managed kind's `Validator` and `Mutator` go to `Handlers.Admission` when plugin.cue declares
  the kind's hook with `engine: "plugin"` and the value is a `simple.Validator{ValidateFunc: f}`, a
  `simple.Mutator{MutateFunc: f}`, or a value whose `Validate` or `Mutate` method the module
  declares. `migrate` writes an `admissionHooks` type in the package. Its `AdmissionReview` finds
  the hook by the request's kind, decodes the object and old object into the kind's type, runs the
  mutation and then the validation for the operations plugin.cue declares, and denies the request
  with status 400 when a hook returns an error.
- Each function that takes `*app.AdmissionRequest` takes the v3 request and the decoded objects:

  ```go
  func validate(ctx context.Context, req *pluginproto.AdmissionReviewRequest, object, oldObject metav1.Object) error
  func (m mutator) Mutate(ctx context.Context, req *pluginproto.AdmissionReviewRequest, object, oldObject metav1.Object) (metav1.Object, error)
  ```

  `req.Object` and `req.OldObject` become `object` and `oldObject`, which hold the generated types,
  so `object.(*v1.Foo)` still works. A call of a method that `metav1.Object` does not have, such
  as `GetSpec`, is marked: assert the generated type to read the spec. `req.Action` becomes
  `req.GetOperation()`, `req.Kind`, `req.Group` and `req.Version` read `req.GetKind()`, and
  `&app.MutatingResponse{UpdatedObject: x}` becomes `x`: a mutator returns the mutated object, or
  nil to keep it. A call that passes the request to another such function passes the objects too.
  `migrate` marks `req.UserInfo`: read the caller with `types.AuthInfoFrom(ctx)`.
- The other validators and mutators, each kind's `CustomRoutes`, and `VersionedCustomRoutes` are
  kept, unused, in `_ = []any{…}`, with a `TODO(v3)` comment for their v3 handlers (see
  [Routes and admission](#routes-and-admission)). Delete them once they are ported.
- Watchers, reconcilers, unmanaged kinds and converters are kept, unused, there too, since
  v3 runs no watchers (see [Background work and health](#background-work-and-health)). Port the
  converters to conversion rules (see [Conversions](#conversions)).
- `Name`, `KubeConfig` and `ClientGenerator` go, with a variable that only they used.
- The function returns `plugin.RunOpts`, with `Manifest` from the generated `manifestdata.PluginManifest()`.

`migrate` also rewrites the provider that wraps the function,
`func New(…) app.Provider { return simple.NewAppProvider(manifestdata.LocalManifest(), nil, newApp) }`,
or with a function literal that calls `newApp(cfg, …)`. `New` then returns the configure function for
v3's `plugin.Run`, and `newApp` loses its `app.Config` parameter. It does so when `newApp` no longer
reads that parameter and nothing else calls it. In `main`, app-sdk's `plugin.Run(New(…))` becomes v3's
`plugin.Run(New(…))` when its only other option is `WithPluginID`, which the manifest holds. Other
options, such as `WithAppFunc` for v2 handlers, stay for you to move.

`migrate` marks two kinds of admission handlers:

- A validator or mutator of a kind whose CUE declares no `validation` or `mutation`. Grafana calls
  only declared hooks, so the handler never runs, as it did not with app-sdk. Declare its checks as
  rules, declare the hook to call the plugin, or delete the handler.
- A handler that only logs and returns: `nil` from a validator, the request's object from a
  mutator. Grafana still calls the plugin for it on each write. Delete it, and `validation` or
  `mutation` in the kind's CUE.

### Kinds declared in Go

If an app keeps hand-written Go types beside a CUE copy of their schema, keep the Go types and delete
the copy: set `goTypes: true`, or the path of their package if `generate` writes to another, and omit the kinds' `schema`. See
[Declare kinds in Go](../plugin-manifest.md#declare-kinds-in-go).

### Routes from go-restful

A plugin that builds its routes as [go-restful](https://github.com/emicklei/go-restful) services
can generate their OpenAPI from the same code. Export `WebServices` from the package that builds
them, and name the package on the group version:

```cue
plugin: apis: "example.ext.grafana.app": versions: v1: goRestful: "./pkg/greeting"
```

`WebServices` returns `[]*restful.WebService`. It takes no arguments, or one struct with the
handlers' dependencies, such as clients. `generate` calls it with the zero struct and adds the
routes and their request and response types to `plugin.api.json`, beside the routes declared in
CUE. It does not call the handlers. The plugin serves the same services, built with its live
dependencies:

```go
container := restful.NewContainer()
for _, ws := range greeting.WebServices(greeting.Deps{Folders: folders}) {
	container.Add(ws)
}
opts.Handlers.CallRoute = routes.NewHandler(container)
```

This replaces an OpenAPI document saved from the services and imported with `importOpenAPIFile`:
delete the document and the code or test that wrote it. `migrate --check` points at the
`importOpenAPIFile` of a module that requires go-restful. `generate` builds the package. When it
does not build, as when it imports generated code that is not written yet, `generate` writes the Go
code without its routes, then builds it again. See
[Generate routes from go-restful](../plugin-manifest.md#generate-routes-from-go-restful) for
the path rules.

## Objects and metadata

Typed objects, generated or hand-written, are passed as `runtime.Object`. Their metadata is read and
written through `resource.Accessor`, which is based on Grafana's `utils.MetaAccessor` and uses the same
annotation keys.

| app-sdk | v3 |
| --- | --- |
| `resource.Object` as the type of a typed object (client, codec, schema, admission and list signatures) | `runtime.Object`. `resource.Object` is now what `resource.Accessor(obj)` returns: `metav1.Object` with the GVK, spec, status and the Grafana annotation helpers. `migrate` moves the name and marks each parameter, result, field and variable of that type. |
| `kind.Codec(resource.KindEncodingJSON)`, `resource.KindEncodingYAML`, `resource.JSONCodec`, `kind.Read`, `kind.Write`, the generated `<Kind>JSONCodec` | Objects are always JSON: `resource.ReadJSON(r, obj)` and `resource.WriteJSON(w, obj)`. A plugin reads and writes no other encoding: YAML and the rest belong to Grafana's router. |
| `obj.GetStaticMetadata().Name` (`.Namespace`) | `obj.GetName()` (`GetNamespace()`). A variable `meta := obj.GetStaticMetadata()` that is only read for its fields becomes those fields' replacements, unless `obj` is used before the last read. |
| `resource.Schema`, `resource.SimpleSchema`, `resource.NewSimpleSchema` and schema options | Use the generated `WidgetKind()`. For a hand-written `resource.Kind` set `Group`, `Version`, `Kind`, `Resource`, `NewObject` and `NewList`. Each factory must return a fresh instance. Set `ClusterScoped: true` for cluster resources. `migrate` rewrites a `resource.Kind{Schema: resource.NewSimpleSchema(…), Codecs: …}` literal whose objects are `&T{}` or `new(T)` to these fields, with the kind and resource names `NewSimpleSchema` would derive. It marks one with `WithSelectableFields`. |
| `resource.Kind`'s `Codecs` | Removed: clients read and write JSON with the kind's `NewObject` and `NewList`. `migrate` drops the field, and marks a codec other than `resource.NewJSONCodec()`, which nothing calls any more. |
| `kind.Plural()`, `schema.Plural()` | `kind.Resource` holds the explicit resource name used in the API path. |
| `resource.TypedObject` and object wrappers | Use generated types, `TypedSpecObject` or `TypedSpecStatusObject`. Pass the original object directly to `resource.Accessor`. |
| `obj.GetStaticMetadata().Identifier()` | `resource.IdentifierOf(obj)` |
| `obj.GetStaticMetadata().FullIdentifier()` | `resource.FullIdentifierOf(obj)` |
| `obj.GetStaticMetadata().Kind` (`.Group`, `.Version`) | `obj.GroupVersionKind().Kind` on a generated kind, or `GetGroupVersionKind()` on the accessor |
| `obj.SetStaticMetadata(...)` | `SetName`, `SetNamespace` and `SetGroupVersionKind` on the typed object |
| `obj.GetCommonMetadata()`, `SetCommonMetadata` | The `metav1.Object` methods (`GetUID`, `GetLabels`, `GetCreationTimestamp`, ...) |
| `obj.GetCreatedBy()`, `GetUpdatedBy()`, `GetUpdateTimestamp()` and their setters | `m, err := resource.Accessor(obj)`, then `m.GetCreatedBy()`, `m.GetUpdatedBy()`, `m.GetUpdatedTimestamp()` |
| `obj.GetSpec()`, `GetSubresource("status")` on any object | `m.GetSpec()`, `m.GetStatus()`. Generated kinds keep `GetSpec` and `SetSpec`. Access other subresources through their fields. |
| `obj.Copy()` | `obj.DeepCopyObject()` |
| `resource.Store`, `TypedStore`, `SimpleStore` | The generated `<Kind>Client` or `resourceclient.Client`. Set status with `UpdateOptions{Subresource: "status"}` (or the generated `UpdateStatus`) after changing it through `resource.Accessor`. |
| `resource.SubresourceStatus` | The string `"status"` |
| `createdBy`, `updatedBy` and `updateTimestamp` in a kind's generated metadata type | Not fields. Read them through `resource.Accessor`. |
| Custom fields in a kind's `metadata`, with generated `Get<Field>` and `Set<Field>` methods over `grafana.com/<field>` annotations, and the generated `types.metadata.gen.ts` | Not supported: a kind's metadata is `metav1.ObjectMeta`. Keep the value in `spec`, or in an annotation under the plugin's own key. In TypeScript, use the `Metadata` type in `<kind>_object_gen.ts`. |

The accessor writes `grafana.app/createdBy`, `grafana.app/updatedBy` and
`grafana.app/updatedTimestamp`, the keys Grafana's storage writes. It still reads app-sdk's
`grafana.com/createdBy`, `grafana.com/updatedBy` and `grafana.com/updateTimestamp` when the new key is
missing, and removes the old key when it writes the new one. A JSON patch on `/metadata/createdBy`,
`/metadata/updatedBy` or `/metadata/updateTimestamp` goes to the new keys. Regenerate the kinds to drop
the removed methods from generated code.

## Not in v3

Report anything below that the app depends on, with where it is used.

- **Watchers, informers and reconcilers.** The clients have no `Watch`, and v3 does not deliver
  resource events yet. Use the [app-sdk runnable adapter](#retaining-app-sdk-watchers-during-migration)
  to retain them, or explicitly leave them unwired with `TODO(resourcebus)` for a native
  port and record what the app loses.
- **`operator`**, `k8s/cache`, `k8s/apiserver` and `plugin/httpadapter`.
- **CRD registration** (`resource.Manager`) and CRD output.
- **AppManifest v1alpha1.** v1alpha2 is the only manifest version.
- **Modules built on app-sdk types**, such as `github.com/grafana/grafana/apps/folder`. Their clients do
  not take a v3 client registry. Do not copy their kinds into the app either: an app generates code
  only for the kinds it hosts. Call other apps' APIs with a schemaless client (see
  [APIs the app does not host](#apis-the-app-does-not-host)); `migrate` moves their clients to v3's
  typed client first.

## Kinds and code generation

The CLI moved to `github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk`. It is
app-sdk's `generate` command. With `…/tools/v3` required in the app's `go.mod`:

```sh
go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk generate --source kinds
```

Or add it as a `tool` in `go.mod` and run `go tool grafana-plugin-sdk generate --source kinds`. Its
dependencies join the module graph, not the binary. A Magefile that imports `tools/v3/build` gets
`mage generate:kinds`, which runs the same command.

Add `--plugin-dir src` (`mage generate:kinds` adds it for an app) to write the CUE PluginManifest to
`src/plugin.api.json` after checking compatibility with plugin.json; see
[Plugin manifests](../plugin-manifest.md#keeping-pluginapijson-current). The generator also deletes
the generated files it no longer writes in each kind's directory, and the group manifests it no
longer writes beside `plugin_manifest_gen.go`.

A frontend-only app, with `goEnabled: false` and no Go module, runs the CLI at a version:
`go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> generate --source kinds`.
`migrate` rewrites its CUE sources.

### Operator state

App-sdk added `status.operatorStates` and `status.additionalFields` by default.
Remove `config.codegen.enableOperatorStatusGeneration` from `config.cue`; `migrate` does this.
To keep those fields, opt in on each kind that uses them in `plugin.cue`.

```cue
plugin: apis: "example.ext.grafana.app": kinds: Widget: operatorState: true
```

This applies to every version of `Widget`. You can add the declaration alongside
the `plugin` root written by `migrate`. The migration tool leaves the choice of
kinds to you. If you previously disabled generation, omit `operatorState`.

Regenerate and check callers of `UpdateStatus`. A kind with no declared status
and no opt-in no longer generates a status type or an `UpdateStatus` method.
Your own `schema.status` fields are preserved either way.

### Other CUE changes

Update CUE before regenerating. Run `migrate --check` to see which changes
the migration tool can make automatically.

- Use a single `plugin` root in `plugin.cue`. Remove `config.manifestSelectors`; `migrate` removes
  one that names a single root.
  Give each plugin its own CUE package. Move the old API
  declaration (`appName`, `versions`, etc.) into an `apis` map keyed by API group and declare the plugin's
  `id`, `server`, and runnables directly on the root. Keep generation settings in
  `config.cue`. The generator supplies the versioned JSON envelope; the CUE source
  needs no `apiVersion`, `kind`, or `spec`. See [the CUE example](../plugin-manifest.md#cue-generation).
  `migrate` writes `plugin.cue` beside an app-sdk `manifest` root. It takes the plugin `id` and
  `backend` from plugin.json, and the group from app-sdk-manifest.json, `groupOverride` or
  `appName`, in that order. It refers to
  `manifest.versions`, `manifest.extraPermissions` and `manifest.roles`, so each kind stays declared
  once. It copies plugin.json's `iam.permissions` to `access.permissions`, as legacy IAM grants of
  the plugin's identity, with a `TODO(v3)` comment: replace each with an `access.kinds` or
  `access.delegated` grant for the API the plugin calls with `grafanaclient`. Every app declares a `Settings` kind in the group named by its plugin ID, which
  app-sdk took from plugin.json; `plugin.cue` declares it with an open `spec`. Describe the
  app's settings there. The Settings kind declares the proxy routes of plugin.json under
  `/proxy/<path>`, with the `x-grafana-proxy` extension. For a plugin.json with `"backend": true`,
  it also declares `/resources` and `/resources/{path:*}` with the method `"*"`, which answer every
  method, as Grafana serves them for plugin.json apps (see
  [Routes for every method](../plugin-manifest.md#routes-for-every-method)).
- Remove `config.kinds`, including `grouping`. Go packages follow
  `<goGenPath>/<shortGroup>/<version>`, with the full group in place of the short one when two
  API groups share it, such as `exampleokrapp_ext_grafana_app` beside the Settings group
  `example-okr-app`. A kind's schema types take the kind's name: `Spec` becomes `WidgetSpec`,
  `NewSpec` becomes `NewWidgetSpec`, and `Kind()` and `Schema()` become `WidgetKind()`.
  `migrate` does this: it moves imports of app-sdk's per-kind packages
  (`<goGenPath>/widget/v1`) and of its per-group route package to the group package, renames
  the names, and deletes the files app-sdk generated there and its `manifestdata/<app>_manifest.go`.
  It keeps other files in those directories. Methods of app-sdk's kind schema that are fields of
  v3's `resource.Kind` become field reads: `kind.Plural()` becomes `kind.Resource`.
- Remove `config.codegen.enableK8sPostProcessing`. Use `grafana-plugin-sdk write-openapi`
  to export the served schema. A kind version keeps its `additionalPrinterColumns`, which
  Grafana's API server uses when it lists objects as a table.
- Remove `definitions.encoding`, `definitions.genCRDs`, `definitions.manifestVersion`, `definitions.crdEncoding` and
  `definitions.crdPath`. The config schema is closed, so they are errors. Replace
  `definitions.manifestFileName` with `pluginManifestPath`, the path of plugin.api.json.
- Omit scope for namespaced kinds. Set `clusterScoped: {}` for cluster-wide kinds.
- Remove `pluralName`. `resource` is the only path name and defaults to the lowercase kind plus `s`;
  set it for an irregular plural, such as `resource: "people"` for `Person`. Put display text in
  `capabilities.ui.labelPlural`. `migrate` sets `resource` from a custom `pluralName`, or the
  `plural` of older app-sdk kinds, in the `plugin.cue` it writes, and leaves out their
  `apiResource` field.
- Set `operationId` on each route. Move `request.query` fields into `request.parameters`.
  For example, `query: {limit?: int | *10}` becomes
  `parameters: [{name: "limit", in: "query", schema: int | *10}]`. Set `required: true` for required fields.
- `goGenPath` defaults to `pkg/apis/`, not `pkg/generated/`. Set `goGenPath: "pkg/generated/"` to keep
  the old layout.
- TypeScript types are generated only with `config.codegen.tsEnabled: true`; app-sdk generated them
  for every kind. With more than one API group, which the Settings group makes for every app, they go
  under `<tsGenPath>/<group>/<kind>/<version>/`. Move frontend imports such as
  `generated/widget/v1/` to `generated/example.ext.grafana.app/widget/v1/`.
- The `--crdmanifest` flag is gone.
- Use `github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind` for the SDK’s CUE definitions.
- Import generated Go manifests from `<goGenPath>/manifestdata`. Review and remove obsolete generated files.
- Generate `plugin.api.json` before building. For hosts that still load a single AppManifest,
  run `go tool grafana-plugin-sdk manifest --plugin-dir src --export-app-manifest` after generation.
  See [manifest import and export](../plugin-manifest.md#build-time-preparation).

create-plugin's `npm run generate:kinds` (`.config/app-sdk/generate-kinds.mjs`) still downloads the
app-sdk CLI, which writes app-sdk imports. Until create-plugin switches, point the script at the v3
CLI in `package.json`, as the example apps do:
`"generate:kinds": "go tool grafana-plugin-sdk generate --source kinds"`.

### Conversions

An app-sdk converter is Go code that the operator's webhook runs. In v3, declare each direction
as a rule in `plugin.cue`, and Grafana runs it without calling the plugin. Use a
[Risor](../specs/router-conversions.md) script that ports the converter, or `engine: "noop"` when a
direction changes only the version. For the todo app's converter, which turns `completed` into a
`status` and back:

```cue
plugin: apis: "exampletodoapp.ext.grafana.app": kinds: Todo: hooks: conversions: {
    source: v1: target: v2: {
        description: "Replace completed with status"
        engine:      "risor"
        script: """
            const {completed, ...spec} = object.spec;
            {...object, spec: {...spec, status: if (completed) {"completed"} else {"pending"}}}
            """
    }
    source: v2: target: v1: {
        description: "Replace status with completed"
        engine:      "risor"
        script: """
            const {status, ...spec} = object.spec;
            {...object, spec: {...spec, completed: status == "completed"}}
            """
    }
}
```

Generation requires a path in both directions between all concrete versions of a kind, and names
the directions that have none. Test the rules with
[`conversion/conversiontest`](../specs/router-conversions.md#round-trips), then delete the converter.

A plugin callback (`engine: "plugin"`, served by `RunOpts.Handlers.Conversion` with
`pluginproto.ConversionServiceServer`) is called for every converted object, each item of a list
included. Keep it for conversions a script cannot express, such as integers wider than
±(2^53 − 1): `source: v2: target: v1: engine: "plugin"` for one direction, or
`default: engine: "plugin"` for the directions no rule covers.

`migrate` reports the `conversion` flag, the `Converters` of `simple.AppConfig` and each use of
`k8s.Converter` with these steps. The `plugin.cue` it writes declares no conversions, so `generate`
names each direction that needs a rule.

## Resource clients

Use `resource.StatusResult(err)` to report an admission denial or conversion failure.
Use `resource.StatusError(result)` to read the API error, including its field causes.
For failed gRPC calls, `backend.ErrorSourceFromError(err)` reads the source.

`TypedClient`, `NewTypedClient`, `NamespacedClient`, `NewNamespaced`, `UpdateObject`,
and `ErrMissingResourceVersion` move from `resource` to `resourceclient`.

`Update` now checks the object's own `metadata.resourceVersion` when
`UpdateOptions.ResourceVersion` is empty, so an update made from a stale copy returns a
conflict. To write over the stored object, clear the object's resourceVersion first, or
use `resourceclient.UpdateObject`, which reads, changes and retries on conflict.
`resource.ClientGenerator` is removed. Regenerate clients to use `FromRegistry` constructors:

```go
api, err := grafanaclient.New()
if err != nil {
    return err
}
registry := resourceclient.NewClientRegistry(api, resourceclient.DefaultClientConfig())
widgets, err := widgetv1.NewWidgetClientFromRegistry(registry)
if err != nil {
    return err
}
widget, err := widgets.Get(ctx, resource.Identifier{Namespace: "stacks-1", Name: "example"})
```

Generated clients embed `resourceclient.TypedClient`. To reuse the same client for calls in
one namespace, use `resourceclient.NewNamespaced(widgets.TypedClient, "stacks-1")`.
Call kind-specific methods such as `UpdateStatus` on `widgets`.

`migrate` writes these lines in place of `x := plugin.BuildClientGenerator(…)` in a function that
returns an error, when every use of `x` can take a registry. When some uses must stay app-sdk's, such
as `simple.AppConfig`'s `ClientGenerator` while the app is still wired through `simple`, it keeps `x`
and adds the registry after it as `registry`, for the generated clients and the app's own functions.
A `plugin.BuildClientGenerator(…)` call given straight to the app's own function, as in
`newClients(plugin.BuildClientGenerator(cfg))`, gets the same lines before its statement, and the
function is given `registry`.

A test that gives a generator to the app's code does not keep that code on app-sdk: the function
takes a registry, and `migrate` marks the test's call. Build the registry there on
`resourceclient.NewHTTPAPIClient` for a test server, as below, or on `grafanaclient.New`.

A test helper that returns `plugin.BuildClientGenerator(rest.Config{Host: host, APIPath: "/apis"})`
gets a registry helper for the same server, named after it (`testClientGenerator` gives
`testRegistry`), and the calls that pass its result to a function that now takes a registry call
the new helper:

```go
func testRegistry(host string) *resourceclient.ClientRegistry {
    api, err := resourceclient.NewHTTPAPIClient(host, nil)
    if err != nil {
        panic(err)
    }
    return resourceclient.NewClientRegistry(api, resourceclient.DefaultClientConfig())
}
```

The old helper stays while a call still needs a generator, and goes when none does.

Calls made outside a request, such as a report runner's, then need a request namespace (see
[Background work and health](#background-work-and-health)).

Replace `GetInto`, `CreateInto`, `UpdateInto`, `PatchInto` and `ListInto` on `resource.Client`
with `Get`, `Create`, `Update`, `Patch` and `List`. Drop the destination argument and use the
returned object or list. `resourceclient.UpdateObject` also returns the fresh server response.

Generated clients also accept a `resource.Client` directly for tests and custom implementations.
Client options and identifiers remain in `resource`; it no longer implements client behavior.

### APIs the app does not host

An app generates code only for the kinds it hosts. To call another app's API, such as Grafana's
folders, use a schemaless client with `resource.UntypedObject`, not a copy of that app's kinds.
Typed clients for such APIs will come from a shared module that the hosting app publishes; until
one exists, stay with the untyped objects:

```go
folders := resourceclient.NewSchemalessClient(api, resourceclient.DefaultClientConfig())
id := resource.FullIdentifier{
    Group: "folder.grafana.app", Version: "v1", Kind: "Folder", Resource: "folders",
    Namespace: "stacks-1", Name: "example",
}
folder := &resource.UntypedObject{}
if err := folders.Get(ctx, id, folder); err != nil {
    return err
}
title, _ := folder.Spec["title"].(string)

id.Name = ""
list := &resource.UntypedList{}
err = folders.List(ctx, id, resource.ListOptions{}, list, &resource.UntypedObject{})
```

`migrate` takes a step before that. Where the app builds a client that a package generated for
app-sdk outside `goGenPath`, such as Grafana's folder module or a copy of it in the app, with
`New<Kind>ClientFromGenerator` given a variable that becomes a registry, it writes a constructor for
v3's typed client of the same object type, and calls it:

```go
func newFolderClient(registry *resourceclient.ClientRegistry) (*resourceclient.TypedClient[*folderv1.Folder, *resource.UntypedList], error) {
    k := folderv1.FolderKind()
    kind := resource.Kind{
        Group: k.Group(), Version: k.Version(), Kind: k.Kind(), Resource: k.Resource(),
        ClusterScoped: k.Scope() == "Cluster",
        NewObject: func() runtime.Object { return &folderv1.Folder{} },
        NewList:   func() resource.ListObject { return &resource.UntypedList{} },
    }
    client, err := registry.ClientFor(kind)
    if err != nil {
        return nil, err
    }
    return resourceclient.NewTypedClient[*folderv1.Folder, *resource.UntypedList](client, kind), nil
}
```

Each `*folderv1.FolderClient` becomes `*resourceclient.TypedClient[*folderv1.Folder, *resource.UntypedList]`.
`Get`, `Create`, `Update`, `Patch` and `Delete` keep their signatures. `List` and `ListAll` return
untyped items, and there is no `UpdateStatus`: `migrate` marks those calls. A kind whose constructor
is given anything else, or that the app also builds with `New<Kind>Client`, keeps its app-sdk client.
The app still links grafana-app-sdk through the package of the types until it moves to a schemaless
client.

## Things to watch for

- **Two SDKs in one binary.** v3 links next to grafana-app-sdk v0.67.0 or later and plugin SDK v0, so
  modules the app imports that pull them in build, and keep them in the binary. Earlier app-sdk
  versions have their own copy of the `grafana.plugin.v3` protobuf package and fail at init next to
  v3: require v0.67.0 or later.
- **Tests that use the Kubernetes client**, fake clientsets or envtest need rewriting against
  `resourceclient.APIClient` or a fake `resource.Client`. Call handlers with `plugin/plugintest`:
  `Admit`, `Convert`, and `CallRoute` with a request from `NewRouteRequest`.
- **Grafana support.** Grafana loads a v3 app with its existing client, since the service names match.
  It does not call v3 `CheckHealth` yet, so health checks report "not implemented".

## API definitions and legacy manifests

Use `manifest.VersionDefinition` for each entry in `GroupDefinition.Versions`.
Store version routes in `manifest.VersionDefinition.OpenAPI` and object-relative
routes in `manifest.VersionedKindDefinition.Routes`. Call
`version.ResolvedPaths(group.Kinds)` to see both. A path declared on both the
kind and the version fails validation. Key `GroupDefinition.Kinds` by kind
name and `KindDefinition.Versions` by version. For example, the schema at
`plugin.apis.<group>.kinds.Widget.versions.v1` in CUE becomes
`group.Kinds["Widget"].Versions["v1"].Schema` in Go.
Legacy AppManifest export writes the resource name to both `resource` and `plural`.

Put resource, scope, user readability, admission, fixed names, naming strategy
and conversions in `manifest.KindDefinition`. Use `group.KindNamesForVersion("v1")` to list
kind names in order. For each name, read `kind := group.Kinds[name]` and
`kind.Versions["v1"]`. Move storage, search
endpoint settings, provisioning and UI to `KindDefinition.Capabilities`.
Move each resource's `reembedVersion` to `Capabilities.Embed`. Keep
`SelectableFields`, `SearchFields` and `Embed.Fields` on each version. In CUE, set shared properties
under `plugin.apis.<group>.kinds.<Kind>` and declare versions under `versions`. Regenerate the JSON and Go manifests.

`app.ManifestData` becomes `manifest.GroupDefinition` in v3. A versioned PluginManifest contains one
inline group per entry in `spec.apis`. Use `manifest.Health`, `manifest.Query` and
`manifest.SearchField` for the corresponding kind settings. Regenerate code and load the
whole plugin manifest; do not replace `LocalManifest()` with a per-group helper.
Code that read one group from `LocalManifest().ManifestData` finds it in `PluginManifest().APIs`
by `Group`. The settings group, named by the plugin ID, comes first, so do not pick a group by index.
Move `roles` and `roleBindings` to `PluginManifest.Roles.Declare` and `.Bindings`
(`plugin.roles.declare` and `.bindings` in CUE). Move `extraPermissions.accessKinds` and
`extraPermissions.delegatedAccessKinds` to `PluginManifest.Access.Kinds` and `.Delegated`
(`plugin.access.kinds` and `.delegated`). Kind role grants use explicit groups in JSON; generation can
infer an omitted CUE group only from a unique owned group. External grants require a group.
Access applies across every version, so grants have no version field. `manifest.TokenExchangeAudiences`
takes the whole PluginManifest. Temporary AppManifest import performs this promotion automatically.
Only viewer, editor and admin bindings are supported. Additional bindings are deferred; legacy
import rejects populated `roleBindings.additional` instead of dropping it.
Role route lists are also unsupported. Declare the route's `authz` requirement and grant the
matching kind verbs in the role; legacy import rejects populated role route lists.

Remove the kind-level `conversion` flag and declare the kind's conversions in
`plugin.cue` (see [Conversions](#conversions)). Legacy JSON import promotes a true flag to a plugin
default, which keeps the app's converter working until rules replace it. Export requires a plugin
default for any kind with conversion rules.

Legacy AppManifest wire types remain in app-sdk. Use
`grafana-plugin-sdk manifest --app-manifest old-manifest.json` to import legacy JSON
into `src/plugin.api.json`. Add `--update` to replace groups in an existing native file.
The tools module keeps a private compatibility snapshot; runtime plugins do not
import it. For programmatic conversion use app-sdk's `app/pluginmanifest` package.
Export produces one AppManifest per API group and omits plugin-only properties,
including runnables and IAM grants; it is not a lossless round trip.

Replace app-sdk’s `app/manifestdata` resource registration with your plugin’s
generated `PluginManifest()` where a plugin declaration is needed.

Operator URLs, webhook deployment paths, and `dryRunKinds` are not part of native
GroupDefinition. Remove `operator` and `operatorURL` from CUE; configure admission
and conversion through `RunOpts.Handlers`. Legacy imports omit operator metadata.

Omit `scope` for namespaced kinds. For cluster-scoped kinds, set `clusterScoped: {}`
and move `userReadable` inside that object. In Go, use `&manifest.ClusterScopedKind{}`.
Legacy AppManifest imports and exports translate the string scope automatically.

GroupDefinition no longer carries `AppName` or `AppDisplayName`; use the enclosing
PluginManifest’s ID and name. Plugin IDs must end in `-app` or `-datasource`.
Legacy export fills its app names from the supplied plugin properties.

Version routes live in `VersionDefinition.OpenAPI`: paths in `.Paths` and
reusable schemas in `.Components.Schemas`. CUE still supports `routes.namespaced`
and `routes.cluster`; generation expands them into version-relative OpenAPI paths.
Native JSON rejects version `routes`. Legacy AppManifest import translates it.

## Manifest type associations

Generated code exposes `PluginManifest()` without per-group local helpers, `GoTypeAssociator`, or the
`Manifest*Associator` lookup functions. These served the app-sdk Kubernetes
API-server installer. Grafana Router uses manifest schemas and protobuf services;
use generated kind helpers and route types directly in plugin code.

### Server and runnable declarations

Set `RunOpts.Manifest.Server` (`spec.server` in plugin.api.json) to true when registering
handlers, including managed instances or legacy gRPC services. Declare each background task in
`Manifest.Runnables` (`spec.runnable`), with its target and description. Every target must match
one `Runnable.Target()` implementation in `RunOpts.Runnables`. Names use 1–15 lowercase letters,
digits or hyphens, starting and ending with a letter or digit; `all` and `none` are reserved.
When `server` is false, `all` runs background tasks only. Legacy derivation maps `backend` to
`server`; add runnable declarations explicitly.

For partial route setup, pass `manifestio.WithPartialRoutes(report)` to manifest loading. The callback
receives `manifestio.RouteProblem` for each omitted path or method. Fatal errors still return
no manifest. Hosts can also set `openapi.BuildOptions.ReportRouteProblem`; builds remain strict.
See [partial route setup](../plugin-manifest.md#partial-route-setup).
