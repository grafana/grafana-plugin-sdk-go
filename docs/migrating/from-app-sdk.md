# From grafana-app-sdk to v3

For apps built on `github.com/grafana/grafana-app-sdk`. Start with
[the steps every port follows](README.md): plan first, and report what is missing.

## What changes

v3 contains the app-sdk runtime under the same package names, so most of a port is a change of import
prefix, plus the [object and metadata changes](#objects-and-metadata). The app runs only as a plugin, served by `plugin.Run` over the `grafana.plugin.v3` services
(admission, conversion, routes and diagnostics), and talks to Grafana's APIs over plain HTTP. v3 has no
Kubernetes client, operator, watch, webhooks or CRDs.

Two ported apps show the result:

- [example-todo-app](https://github.com/grafana/app-examples/pull/153): no v2 handlers.
- [example-appsdktest-app](https://github.com/grafana/app-examples/pull/154): has v2
  `CallResource` and `CheckHealth` handlers. Its pull request still uses `backend/v0adapter`,
  which v3 has since removed; see [moving the v2 handlers](from-plugin-sdk-v0.md#apps-move-the-v2-handlers).

Both follow this guide. Each pull request's description names the `v3` commit it builds on.

## Imports

Replace `github.com/grafana/grafana-app-sdk/` with `github.com/grafana/grafana-plugin-sdk-go/v3/` for
these packages, including in generated code:

`app`, `plugin`, `resource`, `simple`, `health`, `metrics`, `routes`, `searchfields`

| app-sdk | v3 |
| --- | --- |
| `github.com/grafana/grafana-app-sdk/logging` (its own module) | `…/v3/logging` |
| `k8s` (the resource client) | `apiclient` |
| `app.Config.KubeConfig` | `app.Config.ClientGenerator` |
| `plugin.WithKubeConfig` | `plugin.WithClientGenerator`. `plugin.Run` builds the client from the environment (`plugin.NewAPIClient`). |
| `plugin.NewLogger` | Removed. The default logger already writes the plugin log format. |
| `plugin.WithAppFunc`, `WithManageOpts` (v2 handlers) | Routes and health checks (see [From plugin SDK v0](from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) |
| `simple.SetTraceProvider` | Removed. `plugin.Run` sets up tracing from Grafana's environment. Use `otel.Tracer(name)`. |
| `k8s.SetTracer`, `operator.SetTracer` | Removed. Use `otel.Tracer(name)`. |
| `metrics.Provider`, `PrometheusCollectors()` | `metrics.Register` on `prometheus.DefaultRegisterer` |
| `k8s.Converter`, `k8s.RawKind` | `simple.Converter`, `simple.RawKind` |
| Webhook servers for admission and conversion | Served as v3 services: `simple` `KindValidator`, `KindMutator` and `Converter` on the managed kind. |
| Mage build targets (`grafana-plugin-sdk-go/build`) | `github.com/grafana/grafana-plugin-sdk-go/tools/v3/build` |
| Generated `RemoteManifest()`, `app.NewAPIServerManifest`, `app.NewOnDiskManifest`, `Manifest.Location` and `ManifestLocation` | Removed. `plugin.Run` needs the manifest compiled in: pass `LocalManifest()`. `app.Manifest` holds only `ManifestData`. |

## Objects and metadata

Typed objects, generated or hand-written, are passed as `runtime.Object`. Their metadata is read and
written through `resource.Accessor`, which is based on Grafana's `utils.MetaAccessor` and uses the same
annotation keys.

| app-sdk | v3 |
| --- | --- |
| `resource.Object` as the type of a typed object (client, codec, schema, admission and list signatures) | `runtime.Object`. `resource.Object` is now what `resource.Accessor(obj)` returns: `metav1.Object` with the GVK, spec, status, subresources and the Grafana annotation helpers. |
| `obj.GetStaticMetadata().Identifier()` | `resource.IdentifierOf(obj)` |
| `obj.GetStaticMetadata().FullIdentifier()` | `resource.FullIdentifierOf(obj)` |
| `obj.GetStaticMetadata().Kind` (`.Group`, `.Version`) | `obj.GroupVersionKind().Kind` on a generated kind, or `GetGroupVersionKind()` on the accessor |
| `obj.SetStaticMetadata(...)` | `SetName`, `SetNamespace` and `SetGroupVersionKind` on the typed object |
| `obj.GetCommonMetadata()`, `SetCommonMetadata` | The `metav1.Object` methods (`GetUID`, `GetLabels`, `GetCreationTimestamp`, ...) |
| `obj.GetCreatedBy()`, `GetUpdatedBy()`, `GetUpdateTimestamp()` and their setters | `m, err := resource.Accessor(obj)`, then `m.GetCreatedBy()`, `m.GetUpdatedBy()`, `m.GetUpdatedTimestamp()` |
| `obj.GetSpec()`, `GetSubresource("status")` on any object | `m.GetSpec()`, `m.GetStatus()`, `m.GetSubresource(name)`. Generated kinds keep their own `GetSpec` and subresource methods. |
| `obj.Copy()` | `obj.DeepCopyObject()` |
| `resource.Store`, `TypedStore`, `SimpleStore` | The generated `<Kind>Client` or `apiclient.Client`. Set status with `UpdateOptions{Subresource: "status"}` (or the generated `UpdateStatus`) after changing it through `resource.Accessor`. |
| `resource.SubresourceStatus` | The string `"status"` |
| `createdBy`, `updatedBy` and `updateTimestamp` in a kind's generated metadata type | Not fields. Read them through `resource.Accessor`. Custom metadata fields may not use those names. |

The accessor writes `grafana.app/createdBy`, `grafana.app/updatedBy` and
`grafana.app/updatedTimestamp`, the keys Grafana's storage writes. It still reads app-sdk's
`grafana.com/createdBy`, `grafana.com/updatedBy` and `grafana.com/updateTimestamp` when the new key is
missing, and removes the old key when it writes the new one. A JSON patch on `/metadata/createdBy`,
`/metadata/updatedBy` or `/metadata/updateTimestamp` goes to the new keys. Regenerate the kinds to drop
the removed methods from generated code.

## Not in v3

Report anything below that the app depends on, with where it is used.

- **Watchers, informers and reconcilers.** The clients have no `Watch`, and v3 does not deliver
  resource events yet. Leave the `Watcher` and `Reconciler` unwired with a
  `TODO(resourcebus)` comment, as the example apps do, and say in the plan what the app loses.
- **`operator`**, `k8s/cache`, `k8s/apiserver` and `plugin/httpadapter`.
- **CRD registration** (`resource.Manager`) and CRD output.
- **AppManifest v1alpha1.** v1alpha2 is the only manifest version.
- **Modules built on app-sdk types**, such as `github.com/grafana/grafana/apps/folder`. Their clients do
  not take a v3 client generator. The example apps copy the kind they need into the app.

## Kinds and code generation

The CLI moved to `github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk`. It is
app-sdk's `generate` command. With `…/tools/v3` required in the app's `go.mod`:

```sh
go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk generate --source kinds
```

Or add it as a `tool` in `go.mod` and run `go tool grafana-plugin-sdk generate --source kinds`. Its
dependencies join the module graph, not the binary.

Change `kinds/config.cue` before you regenerate:

- Remove `definitions.genCRDs` and `definitions.manifestVersion`. The config schema is closed, so they
  are errors now.
- `goGenPath` defaults to `pkg/apis/`, not `pkg/generated/`. Set `goGenPath: "pkg/generated/"` to keep
  the old layout.
- The `--crdmanifest` flag is gone.
- The CUE module path of the kind definitions stays `github.com/grafana/grafana-app-sdk/codegen/cuekind`.

create-plugin's `npm run generate:kinds` (`.config/app-sdk/generate-kinds.mjs`) still downloads the
app-sdk CLI, which writes app-sdk imports. Until create-plugin switches, point the script at the v3
CLI in `package.json`, as the example apps do:
`"generate:kinds": "go tool grafana-plugin-sdk generate --source kinds"`.

## Things to watch for

- **Two SDKs in one binary.** app-sdk links plugin SDK v0, and both conflict with v3 at init. Every
  module the app imports that pulls in app-sdk or v0 has to go in the same change.
- **Tests that use the Kubernetes client**, fake clientsets or envtest need rewriting against
  `apiclient` or a fake `resource.ClientGenerator`.
- **Grafana support.** Grafana loads a v3 app with its existing client, since the service names match.
  It does not call v3 `CheckHealth` yet, so health checks report "not implemented".
