# Migration tool

A command in the tools module that moves a plugin to v3, from plugin SDK v0, grafana-app-sdk or
both. The target is a plugin on v3 alone. app-sdk's adapters (`plugin/appadapter`) are a fallback
for code that needs app-sdk for now.

Code already on v3 that moves to a newer commit is not a migration. It follows
[Changes between v3 versions](../migrating/changes.md), and `grafana-plugin-sdk fix` applies the
`//go:fix inline` aliases that v3's package moves keep (see the Renames decision in
[the plan](v3-plan.md)).

Status: in progress (check, rewrite and mark, for both SDKs) · Last updated: 2026-12-22

## Why

Each port so far (app-examples#153, grafana#140672, grafana#140636) was done by hand, or by an agent
following `docs/migrating/`. The same mechanical edits came up every time: import paths, moved
packages, renamed functions, regenerated kinds, stale generated files. Each v3 change then meant
updating every open port by hand.

`//go:fix inline` cannot do this from v0 or app-sdk. Aliases in those modules would have to import v3,
and every plugin on v0 or app-sdk would link it. A rewriter that runs on the plugin's
source is the only way to automate the mechanical part.

## Who reads what

| Reader | Uses |
| --- | --- |
| An app on grafana-app-sdk, without informers, watchers, operators or raw Kubernetes clients | `migrate`, then [From grafana-app-sdk](../migrating/from-app-sdk.md) |
| A plugin on plugin SDK v0 | `migrate`, then [From plugin SDK v0](../migrating/from-plugin-sdk-v0.md) |
| A plugin on both | `migrate`, then [the steps every port follows](../migrating/README.md), which link to both guides |

The guides and the tool describe v3 as it is now, never its history. A plugin coming from app-sdk or
v0 never reads `changes.md`.

An app that runs its own operator, or uses client-go clientsets, controller-runtime or CRDs, stays
on grafana-app-sdk. Native v3 delivers no resource events yet, so an app with watchers, informers or
reconcilers either keeps them on its app-sdk runner through `appadapter.Runnable`, still linking
app-sdk, or ports without them. The check says which, and changes nothing.

## Command

```sh
grafana-plugin-sdk migrate [--check [--json]] [packages]
```

`migrate` finds which SDKs the plugin's own files import, and applies the rules for both in one
run: a plugin on v0 that also uses app-sdk for kinds or clients moves at once. The report names the
SDKs it found (`from` in the JSON) and links to the guide for each. `--from` is deprecated and
ignored.

Build the CLI outside the plugin's module graph. If the plugin adds the tools module as a `tool`
dependency before it is ported, minimal version selection can raise the Kubernetes and apimachinery
versions that grafana-app-sdk needs and break the build. Add the `tool` line after the port.

Run it with `go run`, which builds it outside the plugin's module:

```sh
go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> \
  migrate --check ./...
```

This needs a version whose `tools/go.mod` has no `replace`: a tag after `v3.0.0-alpha.1`, or a later commit
of the `v3` branch.

With `--check` it stops after step 1, and otherwise runs steps 2 and 3.

### Steps

1. **Check** (`--check` stops here). Writes a report, as Markdown or `--json`, with:
   - every SDK package the plugin and its dependencies import, and where each goes in v3;
   - blockers, with file and line: for app-sdk, the operator, informer and watch packages and
     `k8s.io/client-go`, which mean "stay on app-sdk"; for both, shared libraries still on v0 or
     app-sdk, such as `sqlds` or `grafana-aws-sdk`;
   - every use the tool cannot rewrite, with a link to the guide section;
   - modules of Grafana apps, such as `github.com/grafana/grafana/apps/folder`, that only the
     plugin imports: they do not block, because the app can call those APIs with the schemaless
     client instead;
   - project files: codegen config fields v3 removed, a `goGenPath` that is not set (app-sdk wrote
     `pkg/generated/`, v3 writes `pkg/apis/`), the `package.json` kinds script, mage files and
     `go.mod` requirements;
   - declared route subresources, which v3 does not check: each route's `authz.subresource`, the
     role grants of `Kind/<subresource>` for a subresource that no route path of the kind starts
     with, and `x-grafana-declared-authz-subresource` in hand-written Go and JSON;
   - generated code: the directories to regenerate, generated files outside `goGenPath`, and
     files v3 no longer writes, such as `*_codec_gen.go` and `types.metadata.gen.ts`.

   This is the plan that step 1 of [the porting guide](../migrating/README.md) asks for. The report
   ends with a verdict:

   | Verdict | When |
   | --- | --- |
   | `stay` | The app runs its own operator or informers, or uses client-go clientsets, controller-runtime or CRDs. |
   | `blocked` | A module the plugin depends on still imports grafana-app-sdk or plugin SDK v0, or the plugin uses what v3 does not support yet, such as v0 streams. |
   | `decide` | The app has watchers or reconcilers, which v3 cannot run yet. It moves without them, as the example apps did, or keeps them on app-sdk's runner through `appadapter.Runnable` as a fallback. |
   | `ready` | Everything else. Some uses still need changes by hand. |

   Uses in generated files are not listed: the report lists the files, which regenerating replaces.
2. **Rewrite.** Import paths, moved packages, renamed types and functions, and method calls the type
   information resolves, such as `obj.GetStaticMetadata().Identifier()` to
   `resource.IdentifierOf(obj)`. The edits are made on the source text, then the file is formatted.
   A name with a rule of its own that is not a move, a name the v3 package does not declare, and a
   function whose signature differs keep the old import; the file's other uses of that package
   move to the new path. A *keep* rule names a fallback: code that already uses app-sdk's
   adapters (`plugin/appadapter`), which serve app-sdk code on v3. The name keeps its import, and the report lists it as a fallback, without counting it as a change. Generated files are left for regenerating, but uses of generated names
   in the app's own code follow the v3 generator: `New<X>ClientFromGenerator` becomes
   `New<X>ClientFromRegistry`. The CUE sources are changed so that v3 codegen accepts them:
   `scope` goes for a namespaced kind and becomes `clusterScoped: {}` for a cluster-wide one, a route's `name` becomes `operationId`, the removed codegen
   config fields go, `goGenPath` keeps app-sdk's layout, and `plugin.cue` is written beside an
   app-sdk `manifest` root, referring to it, with the proxy routes of `plugin.json`. A file
   already canonical stays canonical.

   For grafana-app-sdk, a function that returns `(app.App, error)` from `simple.NewApp` returns
   `plugin.RunOpts`. `Handler` is served with `routes.NewHandler`, and `AddRunnable` values go to
   `RunOpts.Runnables`. The validators and mutators of kinds whose hooks plugin.cue declares with
   engine `plugin` go to `Handlers.Admission`: an `admissionHooks` type, written once per package,
   whose `AdmissionReview` decodes the objects with the kind's `NewObject` and calls them for the
   declared operations. Each function that takes `*app.AdmissionRequest` takes
   `(req *pluginproto.AdmissionReviewRequest, object, oldObject metav1.Object)` in its place, and a
   mutator returns the mutated object or nil. `metav1.Object` keeps assertions to the generated
   types working, which v3's `resource.Object` would not. Other validators and mutators, route maps,
   watchers and converters are kept, unused, with a note on their v3 handlers: the rewrite writes no
   app-sdk adapters.

   For plugin SDK v0, the wiring moves too:
   - Each app or data source `plugin.json` without a `plugin.api.json` or `app-sdk-manifest.json`
     beside it gets a CUE package: `plugin.cue` with the Settings kind of an app or the DataSource
     kind of a data source, open schemas marked `TODO(v3)`, and the routes that
     `manifestio.SettingsFromPluginJSON` (for an app) or `manifestio.FromPluginJSON` (for a data
     source) converts from `plugin.json`; `config.cue`, which writes
     `plugin.api.json` beside `plugin.json`; and `cue.mod`. The plugin the Go code serves, the one
     whose type matches its `Manage` call, gets `kinds/` when the project has no CUE sources.
     Every other plugin, such as a data source an app includes, gets `kinds/<id>/` and generates
     Go code into `pkg/apis/<id>/`. Without a Go module, the package sets `goEnabled: false`.
     `configure` then sets `Manifest` to the generated `manifestdata.PluginManifest()`. `--check`
     reports each package in place of the plugin.json manifest conversion.
   - When the routes do not convert because Grafana would match a request differently, each route
     is converted on its own, with a `TODO(v3)` comment naming the request. A route with no `url`
     is left out with a comment, and `--check` reports it.
   - `app.Manage(id, factory, app.ManageOpts{})` and `datasource.Manage` become `plugin.Run(configure)`.
     The added `configure` registers the factory with `opts.ManageInstances` for the settings
     resource: `<id>`/`app` for an app, `<id>.datasource.grafana.app`/`datasources` for a data
     source. The factory is a function, or a function literal that uses no other local variables,
     which moves into `configure`. Calls with options are marked.
   - A function that returns `(instancemgmt.Instance, error)` returns `(plugin.Instance, error)`.
     Its settings parameter becomes `*pluginproto.ResourceObject`, a read of `JSONData` becomes
     `backend.SettingsJSONData(settings)`, and `DecryptedSecureJSONData` becomes
     `GetDecryptedSecureValues()`. Each `return x, nil` returns a `plugin.Instance`, with
     `CallRoute`, `CheckHealth` and `QueryChunkedData` set to `x` when its type has the v0 method,
     and `Close` calling `x.Dispose()`. `return f(…)`, where `f` returns `(T, error)` and `T` has
     the v0 methods, keeps the result and the error in new variables, returns the error, and then
     returns a `plugin.Instance` with the result's handlers.
   - A v0 factory type in a parameter, result, field or variable becomes `plugin.InstanceFactoryFunc`.
   - A function or method of the module with a v0 settings parameter, by value or pointer, takes the
     settings object too, and the factories that pass the settings to it drop `&` and `*`.
     `HTTPClientOptions(ctx)`, `ProxyClient(ctx)` and `ProxyOptionsFromContext(ctx)` on the settings
     become `httpsettings.Options`, `ProxyClient` and `ProxyOptions` of the object. Reads of
     `JSONData` become `backend.SettingsJSONData(settings)`; writes are marked.
   - `httpadapter.New(mux)` becomes `routes.NewHandler(mux)`, and `log.Logger.FromContext` becomes
     `WithContext`. Calls of `backend.SetupPluginEnvironment` are deleted. A `CallResourceHandler`
     field that is only set to `httpadapter.New(…)` becomes a `pluginproto.RouteServiceServer`.
   - A `CheckHealth` method that does not read its request and returns only `CheckHealthResult`
     literals moves to v3's health types, and the handler assertions follow.
   - v0's `backend` is split: the names v3's `backend` declares, such as `DataResponse`, move; the
     handler, settings and `PluginContext` types keep the v0 import and are marked.
3. **Mark.** Where no mechanical rewrite exists, write `// TODO(v3): <names>: <what>` above the
   top-level declaration with the uses, one line for each note: `PluginContext`, `CallResource` to
   a route, handlers that still take v0 types, `simple.App` wiring. A file with a `TODO(v3)` comment is not rewritten again.
4. **Finish.** Require v3 at the tag the tool came from and drop grafana-app-sdk or v0; regenerate the
   kinds with v3 codegen; delete generated files v3 no longer writes, such as `*_codec_gen.go` and
   `types.metadata.gen.ts`; check that the binary links neither app-sdk nor v0.

The tool does not build the plugin for you after step 4. The report ends with the commands to run.

## Design

- **Lives in `tools/v3`**, next to codegen. A rule changes in the same commit as the v3 API
  it describes, and that commit's tests fail without it.
- **No dependency on grafana-app-sdk or v0.** The tool loads the plugin's packages with
  `golang.org/x/tools/go/packages`, so types come from the plugin's own `go.mod`. Tests use small stub
  packages of the old SDKs in testdata, as `analysistest` does. Plugin binaries never link the tools
  module.
- **Rules are data.** One table per source: the old name (package path, type or function), the new
  one, the kind of rewrite (import, rename, method to function, mark) and the guide anchor. The same
  table drives the rewriter, its golden tests and the mapping tables in the guides, so the guides
  cannot drift from the tool.
- **What v3 declares.** `v3names.txt` lists the exported names of each v3 package that a rule moves
  to, with each function's signature. A name with no rule of its own is a move only if the v3
  package declares it with the same signature, once the moved import paths are mapped. When a v3
  package changes, `TestV3Names` fails: rerun it with `UPDATE_GOLDEN=1`, and add a rule for a name
  that goes.
- **Manifests.** The check reads `plugin.json` (in `src/` or the module root) and an
  `app-sdk-manifest.json` beside it with the converter the `manifest` command uses. It writes
  nothing, and reports the command to run or the conversion error. An existing `plugin.api.json`
  is checked against `plugin.json` and never replaced from the legacy files.
- **Golden tests.** Each app in `testdata/<source>` has its report (`<app>.md`) and, for the apps
  the rewrite covers, the files it writes (`<app>.rewrite.txt`).

## Canaries

A CI job is to run `migrate` on a pinned commit of each canary on every `v3` commit, then build and
test it (see Tasks). A failure will mean the change needs a rule or a guide edit in the same pull
request.

| Canary | Source | Pinned at |
| --- | --- | --- |
| [app-examples](https://github.com/grafana/app-examples) `example-todo-app` | grafana-app-sdk | `aea6ead` (main, before #153) |
| [app-examples](https://github.com/grafana/app-examples) `example-appsdktest-app` | grafana-app-sdk, with v0 handlers | `aea6ead` (main, before #153) |
| [noaa-datasource](https://github.com/ryantxu/noaa-datasource) | plugin SDK v0 `v0.303.3` | `e4099a6` |

Until the tool rewrites a canary completely, the job is to compare the report and the `TODO(v3)` markers with
a checked-in expectation, so the gap only shrinks.

## Tasks

- [x] `migrate --check` for grafana-app-sdk, in `tools/internal/migrate`, with the verdicts above. On the
  app-examples apps before #153: todo and okr `decide`, appsdktest and aisdk `ready`
  (appsdktest calls the folder API without `grafana/apps/folder`).
- [x] `migrate --check` for plugin SDK v0, with one rule set for both SDKs, found from the
  plugin's imports.
- [x] The rule engine for app-sdk: import paths, names, metadata chains, with golden tests.
- [x] The v0 wiring rewrite: `Manage` to `plugin.Run(configure)` with `ManageInstances`, instance
  factories to `plugin.Instance`, `httpadapter.New` to `routes.NewHandler`.
- [x] Write the Settings or DataSource kind and `plugin.cue` from a v0 plugin's `plugin.json`,
  including its proxy routes.
- [x] `TODO(v3)` markers.
- [ ] Canary CI job for the three canaries.
- [ ] The finish steps: go.mod, regenerate, delete stale files, link check. The report lists them;
  the tool does not do them yet.
- [ ] Generate the mapping tables in the guides from the rule tables.

## Open questions

- Does the report need a stable JSON schema for agents, or is Markdown enough?

