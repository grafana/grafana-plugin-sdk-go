# Moving to v3

Status: alpha (`v3.0.0-alpha.8`) · Last updated: 2026-12-24

v3 merges grafana-plugin-sdk-go and grafana-app-sdk into one SDK,
`github.com/grafana/grafana-plugin-sdk-go/v3`, in which versioned APIs are the native way to build
plugins. It is built on its own `v3` branch, and v0 keeps shipping from `main` until v3 reaches GA.

This plan describes v3 as it is and the work ahead. It is written for the people who move plugins to
v3, from grafana-app-sdk and from plugin SDK v0: the guides in [`docs/migrating/`](../migrating/README.md)
say how, and this plan says why and what is still to come. It keeps no history of how v3 got here;
`git log` has that, and [`changes.md`](../migrating/changes.md) lists what breaks code already on v3.

- [Why v3](../why-v3.md): the case for v3, in one page.
- [Middleware madness](middleware-madness.md): why v3 has interceptors and no handler middleware.

## Goals

- **One SDK** for apps and datasources. Most of grafana-app-sdk moves here, and its repository is archived.
- **Multi-tenant first.** A v3 plugin knows its tenant only by namespace, and its requests never
  carry a `PluginContext`.
- **One behaviour per import path.** `…/backend` (v0) behaves exactly as it does today; `…/v3/backend`
  has the v3 contract. No facades or aliases join the two lines.
- **Smaller plugins:** arrow is optional, and build tooling stays out of a plugin's module graph.
- **The protobuf types are the API.** Handlers take and return the generated messages, with no
  hand-written types, conversions or middleware in front of them. See
  [below](#the-protobuf-types-are-the-api).

## Next

### Core apps run natively in Grafana

Grafana serves its core apps, written on grafana-app-sdk, through app-sdk's `plugin/appadapter`,
which wraps an `app.App`. The goal is for core apps to be v3 apps: Grafana installs each one from its
v3 manifest, kinds and `plugin.Handlers`, with no `app.App` and no app-sdk generated types.

In place:

- `appsdk.NewV3AppInstaller` in Grafana installs an app from its v3 manifest, kinds and handlers.
- The router serves those handlers from an in-process client (`grpcplugin.NewInProcessClient`), with
  the same request checks, token checks, tracing and panic recovery as a plugin process.
- [grafana#140636](https://github.com/grafana/grafana/pull/140636) (draft) moves collections,
  preferences and userstorage.

To do:

- [ ] Move each core app to v3 handlers and generated v3 kinds, then remove the `appadapter` path.
- [ ] Grafana installs plugins from `plugin.api.json`. Then retire the explicit AppManifest export.
- [ ] Grafana's server rewrites requests for a manifest-only `rewrite` version to its target.
- [ ] Grafana renders served OpenAPI for plugin groups with `openapi.Build`, so the two cannot drift.

### Datasource queries

The SDK side is in place: `Handlers.QueryChunkedData` serves `DataService` as `v3-data`,
`Handlers.CheckHealth` serves health, `RunOpts.ManageInstances` holds each tenant's client, and the
test app declares a datasource group (`<pluginID>.datasource.grafana.app`) and answers queries in
chunks. Grafana does not call `v3-data` yet.

For `POST /datasources/{name}/query`, the SDK publishes a shared JSON request and response
in OpenAPI. Each query accepts plugin fields alongside the common fields. The response maps
each `refId` to its status, errors and frames. The SDK joins streamed chunks for JSON clients.
A version declares the route with `query: {}`. Both query types and saved examples are optional.
OpenAPI combines each plugin model with common query fields and uses `oneOf` per query
when there are multiple models. `mage kinds` generates the shared field schemas from
`tools/codegen/cuekind/query.cue`. The renderer embeds them and builds the envelopes
in Go. Plugin query models inline referenced CUE definitions. Generation rejects
component name collisions and validates discriminators and examples after resolving references.
Presence enables query and health routes. An empty health details map means untyped details.

- [ ] Grafana's v3 client dispenses `v3-data`, and the query service calls `QueryChunkedData` for v3
  datasources, with the datasource settings object as the request's `ResourceObject`.
- [ ] Grafana calls v3 `CheckHealth` with the settings object, and `CollectMetrics`.
- [ ] Port one datasource end to end (canary: `ryantxu/noaa-datasource`), and finish
  [the v0 guide](../migrating/from-plugin-sdk-v0.md) and `migrate` from what it needs.
- [ ] Wire the shared `DataSource` settings and health declarations into Grafana.
- [ ] A `grafana.plugin.v3` service for streams, when a ported datasource needs one.
- [ ] Discovery in `queryclient`, once Grafana's server exposes it. It does not yet, so the
  client cannot offer it.

### Porting v0 plugins

`migrate` rewrites a v0 plugin's wiring and marks its handlers. Ports of v0 apps also need:

- [ ] The caller's email and org role. v0 handlers read them from `PluginContext.User`;
  `types.AuthInfoFrom(ctx)` has neither.
- [ ] A way for an app's own services to call Grafana, for apps that send
  `GrafanaCfg.PluginAppClientSecret` to them. The plugin's own calls to Grafana use `grafanaclient`
  (see Clients).
- [ ] Blocked: a multi-tenant way for a backend to get Grafana's URL. Decided: a backend has no
  `GrafanaCfg.AppURL()`. Its calls to Grafana's APIs go through `grafanaclient`, which needs none, and
  `migrate` reports each `AppURL()` call as a blocker, for a plugin that needs the URL for anything else.
- [x] `plugin.json`'s `iam.permissions`: `migrate` copies them to the manifest's `access.permissions`,
  the legacy IAM grants, with a `TODO(v3)` to replace each with an `access.kinds` or
  `access.delegated` grant for the API the plugin calls.
- [x] Proxy routes in `plugin.json` that `manifestio.FromPluginJSON` converts: routes ending in `/*`,
  URLs templated over `jsonData`, and one path declared twice with different roles for read and write.
- [x] Grafana runs the templates in `x-grafana-proxy` URLs and headers as it does for `plugin.json`
  routes, including `if`/`else` and variables: `.JsonData` is an app's Settings `spec` or a data
  source's `spec.jsonData`.
- [ ] Grafana's data source proxy (`datasources/{name}/proxy`) forwards with the routes of
  `plugin.json`, not the `x-grafana-proxy` routes of the data source's manifest, and an app's
  settings proxy serves its manifest's routes only with `appplugins.handleProxyRequests`. Until
  both read the manifest, ported plugins keep their `plugin.json` routes.
- [ ] `plugin.json` routes where Grafana matches a request to another route than the ServeMux
  patterns: a wildcard such as `a/b/*` declared before `a/*`, which takes `a/b`. The conversion
  rejects them; `migrate` converts each route on its own and marks the request.
- [x] A CUE route that declares `"*"` and a narrower GET route below it: `"*"` declares HEAD, which
  ServeMux finds as specific as the GET's. Decided: `migrate` writes each method, as it does
  for a path whose methods forward with different routes, and marks OPTIONS. `"*"` stays alone
  on its path.
- [ ] Blocked: a route's `reqAction` has no CUE declaration. CUE `authz` takes a resource and
  verb, not an RBAC action, and how a v3 route declares one is not decided. The action stays in
  `x-grafana-proxy`, where Grafana's proxies check it.
- [x] `manifestio.FromPluginJSON` converts a data source's `plugin.json`, including a data source that
  an app includes, which has a `plugin.json` of its own.
- [x] `migrate` writes the Settings or DataSource kind and `plugin.cue` from `plugin.json`.

### Reserved names in OpenAPI exports

- [x] Have `openapi.Build` reject kind and resource names that Grafana cannot register.
  `GroupDefinition.CheckRegistration` checks each kind against the types Grafana's API server
  registers in every group, such as `Status` and `WatchEvent`, and each kind's list name against
  the other kinds. `app` is reserved for the plugin's Settings, in the plugin-ID group.
  `generate` and `openapi.Build` fail on them, and `plugin.Run` warns.

### Before GA

- [ ] Port `appsdktest` with the migration command. Use the remaining manual edits to improve the migration rules.
- [ ] Resource events for apps, run as `RunOpts.Runnables`. They replace the watchers and reconcilers
  that ported apps leave as `TODO(resourcebus)`.
- [ ] grafana-app-sdk's `plugin.Run` gives launch targets v3's meaning (see Launch targets).
- [ ] Pass the resolved common settings explicitly to remaining clients that use the process snapshot.
- [x] Handler failures use gRPC statuses with error source details.
- [x] One generic resource client and one typed client per kind.
- [ ] Move to `k8s.io/apimachinery` v0.38, which drops json-iterator, and add a test that keeps it out.
- [ ] Remove the `GF_API_ACCESS_BEARER_TOKEN` fallback once Grafana always sets the token exchange
  variables.
- [ ] CI on pushes to `v3`, Renovate on `v3`, and a `backport v3` label.
- [ ] Clean up the lint debt in tests moved from app-sdk, and fix the timing-sensitive `app` tests.
- [ ] Port the shared libraries that take v0 types: `sqlds`, `grafana-aws-sdk`, `grafana-azure-sdk-go`.
- [ ] Switch the create-plugin templates and `generate-kinds.mjs` to v3.
- [ ] Remove `RunOpts.RegisterGRPCServices` once no app-sdk plugin needs `plugin.WithAppFunc`.
- [ ] Tag `v3.0.0`, rename `main` to `v0`, make `v3` the default branch, and archive grafana-app-sdk.

## Decisions

These are settled. Changing one means updating this table.

| Area | Decision |
| --- | --- |
| Module path | `github.com/grafana/grafana-plugin-sdk-go/v3`, at the root of the `v3` branch. |
| Modules | One runtime module (`…/v3`) holds everything plugins link. Build tooling is a separate module, `…/tools/v3` in `tools/`, so it never enters a plugin's graph. `magefiles/` is a module of its own. A committed `go.work` puts the three in one workspace; `tools/go.mod` has no `replace`, so `go run …/tools/v3/cmd/grafana-plugin-sdk@<tag>` works, and CI builds `tools` with `GOWORK=off` against the runtime version it requires. |
| API types | Handlers use the generated `grafana.plugin.v3` types directly: no hand-written request or response types, no conversions, and no handler middleware. Cross-cutting concerns are gRPC interceptors. |
| Generated Go package | `genproto/v3/plugin`, Go package `pluginproto`, so imports need no alias next to the runtime `plugin` package. |
| Protocol | The `grafana.plugin.v3` gRPC services, from `proto/plugin/v3`. The gRPC names match app-sdk and Grafana, and wire names do not change: the data service stays `DataService`, while Go names use `QueryChunkedData`. The go-plugin handshake stays at protocol version 2. The SDK and the protocol share the version v3. |
| v3 services | From app-sdk: Admission, Conversion, Route (`CallRoute`). From v0, without `PluginContext`: Health (`CheckHealth`, with the settings object as a `ResourceObject`), Metrics (`CollectMetrics`, process-wide) and Data (`QueryChunkedData` only). One `ResourceObject` message carries a resource in every request; on `CallRoute` its fields 1 to 5 match app-sdk's `RouteResource`. Not in v3: unary `QueryData`, `CallResource` (replaced by `CallRoute`), and streams until a ported plugin needs them. |
| pluginv2 | v3 neither contains nor serves `genproto/pluginv2`. A v3 plugin needs a Grafana that calls the v3 services. A plugin that still has v2 callers registers plugin SDK v0's services on the same server with `RunOpts.RegisterGRPCServices`, deprecated from the start, for grafana-app-sdk's `plugin.WithAppFunc`. A binary can link v3 with plugin SDK v0 and grafana-app-sdk v0.67.0 or later; only one of them serves the process. Earlier app-sdk versions have their own copy of the `grafana.plugin.v3` package, which conflicts at init. |
| App-sdk packages | v3 evolves app-sdk's resource, routing and client models; API groups use GroupDefinition, with temporary AppManifest translation. It has no `app.Provider`, `app.Config`, `app.App`, `simple.App` or `plugin/appadapter`: a plugin builds its dependencies and registers generated service handlers with `plugin.Run`. `routes.NewHandler` adapts a standard HTTP handler to the route service. app-sdk keeps its own `plugin/appadapter` for apps that stay on `app.App`. |
| Native Kubernetes | v3 runs apps only through the plugin gRPC model: no client-go, operator, informers, watch, webhooks or CRDs. Apps that need them stay on grafana-app-sdk. |
| Kinds a plugin calls | A plugin generates code only for the kinds it hosts. It calls APIs it does not host, such as Grafana's folders, with `resourceclient.SchemalessClient` and `resource.UntypedObject`, not with a copy of the other app's kinds. Typed clients for those APIs are to come from a shared module the hosting app publishes. |
| API definitions | GroupDefinition describes one inline entry in PluginManifest.spec.apis. Identity is `group`, with plugin ID/title only on PluginManifest. Legacy AppManifest export fills appName/appDisplayName from the plugin properties; kind schemas are OpenAPI documents. Version routes exist only in OpenAPI at runtime; CUE scoped route declarations and imported OpenAPI use a build-time `codegen.ScopedRoutes` intermediate. Legacy AppManifest route fields are normalized during compatibility conversion. Kinds default to namespaced. A non-nil `ClusterScoped` declares cluster scope and owns `userReadable`, which defaults to false. Internal resource scope strings and legacy AppManifest scope values are translated at the boundary. Object routes stay on the kind version in Go, JSON and discovery. `VersionDefinition.ResolvedPaths` expands them for routing and OpenAPI export. Validation rejects duplicate owners of a resolved path, including in partial mode. CUE and OpenAPI imports may contribute different methods to a single owner. Duplicate methods fail generation. Legacy import retains its previous precedence. CUE routes use `operationId` and declare query parameters in `request.parameters`. Native definitions and codegen have no conversion webhook properties, operator URLs, webhook deployment paths, or dry-run installation flag; admission and backend conversion use plugin gRPC handlers. Legacy import omits operator installation metadata. Legacy AppManifest v1alpha1, CRD-shaped schemas and CRD output are not supported. A version can be a `rewrite` alias of a concrete sibling version: it has only a name and a target, generates no types, and is neither served nor preferred. Grafana's server rewrites requests for an alias to its target, so a plugin only sees the target. |
| Plugin manifest | `plugin.api.json` is a versioned `PluginManifest` (`apps.grafana.app/v1alpha1`) with inline GroupDefinition values in `spec.apis`. It shares the `apps.grafana.app` group with AppManifest, and discovery's `KindDefinition` uses it too. Its apiVersion selects the decoder for the whole document. For compatibility, `manifestio` also reads PluginManifest at `app.grafana.app/v1alpha1`. Optional `title` and `description` hold display metadata; legacy derivation maps `name` and `info.description` to them, and compatibility validation checks both. The `manifest/manifestio` package owns versioned JSON I/O. `manifestio.Load` and `manifestio.Read` read it into `RunOpts.Manifest`, a `manifest.PluginManifest` with the plugin's properties and groups; they require `spec.server` and reject unknown PluginManifest fields. `server` says whether the plugin serves gRPC; handlers require it. `runnable` lists each background task's target and description; names are 1–15 lowercase letters, digits or hyphens, and `all` and `none` are reserved. Plugin IDs are DNS subdomains of at most 63 characters ending in `-app` or `-datasource`: an app's ID is its settings group and so a DNS label, and a data source's ID is the label value Grafana stores it under. Groups are DNS subdomains of at most 253 characters, and at most 128 when they have kinds, the longest group Grafana's unified storage takes. Resources have 3 to 40 lowercase letters, digits or hyphens and start with a letter, as Grafana stores them. Generation does not limit a kind and its group together: that limit came from app-sdk's CRDs, and v3 has none. Every group is the plugin ID, `<pluginID>.datasource.grafana.app`, or a DNS subdomain ending in `.ext.grafana.app`, or in `.ext.grafana.com` for groups deployed by earlier app-sdk apps, which cannot change. CUE generation rejects hook compilation errors. Hosts opt into script checks by passing `manifestcheck.Scripts` to `WithScriptWarnings` or `WithStrictScripts`. The CLI warns on JSON load unless strict. Route validation is strict by default. `WithPartialRoutes` reports and omits invalid routes and dependent role grants; grants still supported by another version remain. Unknown role references and other structural errors stay fatal. |
| Migration runner adapter | app-sdk's `plugin/appadapter.Runnable(target, runner)` runs an initialized app-sdk runner, with its configured watchers and reconcilers, as a `plugin.Runnable`, forwarding cancellation, errors and health checks. An initialized `*simple.App` is itself a runnable with target `informers` that runs and checks only its informers. The plugin declares the target in its manifest as usual. This path keeps app-sdk and its watch clients in the plugin; the SDK gains no watch dependencies or leader election. |
| AppManifest compatibility | app-sdk owns the AppManifest schema and the public conversions (`app/pluginmanifest`). The migration tools keep a private copy of the wire types and converter in `tools/internal/appmanifest`, so the tools module does not depend on app-sdk. Import appends groups and unions process-level access; export projects one AppManifest per group and omits plugin-only properties. No bundle or lossless round trip. Native loading rejects embedded AppManifests. |
| Plugin manifest in builds | `generate --plugin-dir` checks the CUE PluginManifest against `plugin.json` and writes `plugin.api.json`. App builds validate the existing file. Explicit `manifest` commands derive or update it from other formats. `manifest --export-app-manifest` writes one API to `app-sdk-manifest.json` for hosts that require it. The plugin.json adapters live in `internal/plugincompat` behind the explicit adapters in `manifest/manifestio`. |
| App settings | Every app plugin (ID ending in `-app`) declares the namespaced `app` resource of kind `Settings` in the API group named by its ID. `PluginManifest.Validate` enforces it, so generation, `manifestio.Read` and `plugin.Run` reject an app without it; `manifest.ValidatePluginID` checks only the ID. Datasource plugins are exempt. `migrate` declares the group in the `plugin.cue` it writes, `manifest --update` imports an AppManifest beside the settings group that `plugin.json` derives, and app-sdk's `plugin.Run` adds that group to the manifest it builds from the AppManifest. `app-sdk-manifest.json` leaves a group that holds only Settings out, since Grafana reads an app's settings from `plugin.json`. |
| Legacy plugin definitions | `manifestio.FromPluginJSON` converts an app's `plugin.json`: the plugin ID API with v0alpha1 `app`/`Settings`, backend resource routes and proxy routes, and legacy IAM grants on `PluginManifest.Access.Permissions` (temporary). It converts a data source's `plugin.json` to the `<id>.datasource.grafana.app` API with v0alpha1 `datasources`/`DataSource`, as `migrate` declares it in CUE: open `jsonData`, any secure values, query and health, and the resource and proxy routes on the kind. `ValidatePluginJSON` checks both. Grafana uses the same converter through `manifestio.SettingsFromPluginJSON` for installed apps, including older IDs without the `-app` suffix. Explicit legacy resource and proxy paths take precedence. When `plugin.api.json` exists, callers load it, even if it is invalid. Hosts forward proxy paths with `routes.MatchProxyPath` or equivalent legacy matching. v0 `PluginSchema` is not supported. |
| RTK Query clients | Setting `config.codegen.rtkGenPath` enables a client per served group/version. Each version can override this with `codegen.rtk`. Both clients and TypeScript resource types (`tsEnabled`) default to off. The CLI exports the served OpenAPI document and uses the plugin’s local `@rtk-query/codegen-openapi` to generate React hooks. Only opted-in builds need Node.js. |
| Operator state | A kind opts in with `operatorState: true` in CUE. Generation merges `status.operatorStates` and `status.additionalFields` into each version of that kind. Other kinds keep only the status fields declared by the plugin. The switch is local to code generation. |
| Generated route types | Collect route payloads in one `routes_gen.go` per group/version. Omit unused constructors that only return an empty struct. Keep defaults, collection initialization and constructors used by other generated code. |
| Go-first kinds | `plugin.cue` always declares groups, versions and kinds. A version sets `goTypes: true` when its generated package holds Go types, or names another local package, and its kinds without a CUE `schema` take it from the Go type of that name, or from `<Kind>Spec` and `<Kind>Status`. The Go type is the only source: CUE does not repeat its fields. The generate command runs openapi-gen in process and builds its output in a separate Go process. The manifest carries those schemas unchanged but for references and zero defaults. A CUE form of them feeds the generators that read CUE: search fields and TypeScript. Generation writes only what the package does not declare. Deep copies come from Kubernetes' deepcopy-gen, run in process on the loaded types, and fall back to reflection for a kind with a field such as `any`. The query parameters, body and response of a route in such a version come from the structs `<OperationId>RequestParams`, `<OperationId>RequestBody` and `<OperationId>Response` when the package declares them. These are the names generation gives types written in CUE, so there is no CUE field that names a Go type, and an alias covers a type with another name. Rejected: a Go type named on a CUE field (grafana-app-sdk#1473), because the CUE schema is still written by hand and can differ from the type; reading Go types without a CUE manifest, because hooks, capabilities and routes would need markers; and `cue get go`, which ignores the Kubernetes markers. |
| Core apps | `codegen.coreApp: true` generates a core app, an API group that is part of Grafana: types, clients and a Go group manifest with schemas that `manifestdata.Group()` returns, and no `plugin.api.json`. The plugin root holds only `apis`: other properties are errors, because no manifest would carry them. A version whose kinds are all written in Go also gets `GetOpenAPIDefinitions` from openapi-gen, so a group without clientsets or informers does not need Grafana's `hack/update-codegen.sh`. Plugins do not get the function: their manifest carries the schemas. It is explicit so that a plugin that omits its ID fails. It replaces `apps/coregen` in Grafana. |
| Go-first routes | A version can name a local `goRestful` package. The generate command calls its `WebServices` factory in a separate Go process and imports the resulting OpenAPI 3 document. The factory accepts no arguments or one struct. Codegen supplies its zero value and the plugin supplies live dependencies. The plugin registers the same services through `routes.NewHandler`. The exporter and Swagger conversion live in the tools module. The exporter preserves Grafana authorization, long-running and missing-parent metadata by operation ID. |
| Codegen model | The CUE parser and generators share concrete `codegen.GroupDefinition` and `codegen.Version` structs. Look up versions by name and use `SortedVersions()` for deterministic output. Each version contains its kinds and routes. One CUE package describes one plugin. All kinds in an API group and version share one Go package. Go type names include the kind prefix. The CLI exports OpenAPI from the manifest and skips Kubernetes post-processing. The runtime manifest model stays separate. |
| CUE generation | `plugin.cue` declares one `plugin` root: plugin properties, runnables, and an `apis` map keyed by group. An API group can set `preferredVersion` to a version name. A version can import a saved OpenAPI file with `importOpenAPIFile`, which generates no types. Generation settings are in `config.cue`. Generated Go manifests use the `manifestdata` package. Optional `plugin.config` declares process settings, generating a Go `Config` alongside `PluginManifest` with defaults and validation. CUE `time.Duration` fields generate Go `time.Duration` fields. Generation and startup both use Go duration syntax. Configuration stays out of the wire manifest and CUE stays in the tools module. The generator supplies the PluginManifest envelope. Each API entry starts with its group and versions. Default app names come from the group without `.ext.grafana.app`, `.ext.grafana.com` or `.grafana.app`, with dots replaced by hyphens. With several groups, file names use the full group, and TypeScript goes under a directory per group. |
| Manifest Go types | Generated code has only `PluginManifest() manifest.PluginManifest`, which returns independent copies of its private API data. There is no public per-group local helper, except `Group()` in core apps, which have no `PluginManifest()`; file and embedded JSON loading go through `manifestio.Load` and `manifestio.Read`. No `GoTypeAssociator` or Go type maps: clients use generated kinds and route types directly. |
| Plugin access | `PluginManifest.Roles` owns `declare` and `bindings` (viewer/editor/admin only; additional groups are deferred until host support is defined); `PluginManifest.Access` owns `kinds`, `delegated`, and temporary IAM action/scope `permissions`. Access is global across versions and API groups: the process receives one CAP token with the union of root requests. Legacy updates replace role kind grants for an updated group while merging external access at the plugin root. Role kind references carry explicit groups in JSON; generation infers omitted CUE groups only when exactly one owned group matches. External grants always require a group. Validation and inference run in Go generation, without cross-group CUE constraints. Omitted CUE bindings cumulatively bind declared conventional roles: viewer gets reader, editor gets reader/editor, and admin gets reader/editor/admin. Explicit bindings, including an empty object, are preserved. CUE role names and binding references without `:` gain the plugin ID prefix; already-qualified names stay unchanged, and collisions fail generation. Routes declare a resource and an optional verb for authorization. Declared checks leave the subresource empty. Roles grant matching kind permissions. Legacy AppManifest import qualifies and merges access and rejects populated role route lists; export projects role grants per group and omits IAM. |
| Kind capabilities | `KindDefinition.Capabilities` holds search endpoint settings, storage, provisioning, UI and a shared embedding revision. Each version owns `selectableFields`, `searchFields` and `embed.fields` because these refer to paths in its schema. CUE and JSON use `kinds.<Kind>.capabilities`. The AppManifest adapter translates the legacy resource-keyed embedding map at the boundary. |
| Declaration packages | `manifest` holds the Go configuration model. `PluginManifest` owns `GroupDefinition` values. `RawSchema` holds OpenAPI schemas for resource and health definitions. `manifest/manifestio` reads and writes versioned JSON through the types in `apis/apps/v1alpha1`. Import `manifest` directly for declarations. API groups and kinds are closed to unknown properties. Both codegen and the runtime validate Kubernetes version names. Codegen chooses the Kubernetes-preferred concrete version when none is explicit. Legacy AppManifest conversion is a build-time migration concern: no runtime package declares or converts AppManifests. |
| Manifest decoding | The plugin loader rejects unknown manifest fields and checks required values. Versioned wire types follow the caller’s JSON decoding options. Conversion preserves OpenAPI extension numbers. A kind version may leave out its schemas: it then has `manifest.DefaultSchema`, an object with a required spec that holds any JSON object, with the standard metadata. Writers leave out a schema that matches it, whether or not that schema lists spec as required. A declared kind schema must be an object with a `spec` property. The runtime model validates declaration semantics. |
| Resource names | `KindDefinition.Resource` is the only API path name. CUE defaults it to the lowercase kind name plus `s`. PluginManifest and discovery writers temporarily include `plural` for older readers by capitalizing the first letter of `resource`. Readers ignore it. Display names belong in `capabilities.ui.label` and `labelPlural`. Legacy AppManifest import prefers `resource`, then lowercased `plural`. Export writes the resource name to both legacy fields. |
| Kind discovery | The shared `apis/apps/v1alpha1` package contains both PluginManifest and KindDefinition. A discovery query builds a read-only `KindDefinition` response from a plugin manifest. The response has TypeMeta and a spec containing the plugin ID, group, declared kind name and inline definition. Only the manifest stores the definition. |
| SDK kinds | `PluginManifest` is the only resource generated from `kinds/`. Its versioned package owns the inline group and kind definitions. Codegen emits the complete plugin document. The wire package `apis/apps/v1alpha1` prefixes types with `PluginManifest`. The runtime package `manifest` uses short names such as `Health`, `Query` and `SearchField`. Each kind version keeps its `additionalPrinterColumns` for table listings; the SDK generates no CRDs. Legacy AppManifest Go types are a compatibility snapshot derived from app-sdk in `tools/internal/appmanifest/v1alpha2`; they are not regenerated here. app-sdk's schema has the optional version `rewrite` target. `manifest.GroupDefinition` is the API-group runtime model, and `manifest.PluginManifest` owns the plugin properties and APIs. `mage kinds` regenerates them and the test app. SDK core generation reads `plugin.apis` with `codegen.typesOnly: true` and `definitions.genManifest: false`. It needs no plugin ID or server declaration. Deployable plugins require both and must own their API groups. |
| Runtime kind | Each generated `<Kind>Kind()` returns a concrete `resource.Kind` with group, version, kind, resource, cluster scope, selectable fields and factories for fresh objects and lists. The resource name is explicit. OpenAPI schemas live in the manifest. Pass native objects directly to `resource.Accessor`. Hand-written objects can use `TypedSpecObject` or `TypedSpecStatusObject`. |
| Object metadata | Resource metadata lives at the top level. CUE generation rejects `spec.metadata` on every kind. `resource.Accessor(obj) (resource.Object, error)` reads and writes object metadata, like `meta.Accessor`. It is based on Grafana's `GrafanaMetaAccessor` (approved for copying under Apache-2.0), writes Grafana's `grafana.app/` annotation keys and still reads the `grafana.com/` ones. Typed objects are `runtime.Object` everywhere; generated kinds keep `GetSpec` and `SetSpec`. No `StaticMetadata`, `CommonMetadata`, `Copy()`, generic subresource accessors or `resource` stores. `resource.Kind.GroupResource()` uses the declared group and resource. |
| Generated clients | Each generated kind client embeds `resourceclient.TypedClient` for CRUD and pagination. Codegen adds typed subresource updates and route methods. Route names must leave the embedded methods accessible. |
| Client results | A kind-bound `resource.Client` uses the kind factories to decode each response into a fresh object or list. `UpdateObject` returns the server response so fields dropped by the server stay absent. Schemaless calls take a destination because they have no kind factories. |
| Grafana discovery | `apis/discovery/v1alpha2` owns the types of Grafana's discovery lists (`/apis/discovery/v1alpha2/groups` and `/plugins`): `GroupSummaryList` and `PluginSummaryList`. Grafana's router writes them, so a client in the SDK can read them later. They are hand-written, since they are never stored, and reuse the manifest's wire types for capabilities, runnables, access and roles. Their optional fields use `omitzero`, so `encoding/json` and `encoding/json/v2` write the same document and an empty `access` (asks for nothing) stays distinct from a missing one (not known). Each package's `GetOpenAPIDefinitions` has its OpenAPI schemas, generated by `mage kinds` from where the types are defined, with tests that regenerate them. The manifest's come straight from CUE, because the Go types have no defaults, allowed values or patterns. The discovery types' come from Go, with kube-openapi's `openapi-gen`, and refer to the manifest's by name. The schemas are for documentation and generated clients; `manifestio` checks manifests. Grafana owns the paths and operations, which refer to these schemas. |
| Clients | `resourceclient` owns resource operations, typed clients, discovery and custom routes, over an `APIClient` transport that `grafanaclient` implements with token exchange: plain `net/http` to Grafana's `/apis`. `grafanaclient` replaces v0's `GrafanaCfg.PluginAppClientSecret`: a call acts as the request's caller, or as the plugin when there is no caller or the context is wrapped with `auth.AsApp`. Plugins hold no service-account token. Grafana APIs are Kubernetes-shaped, so v3 keeps apimachinery wire types and kube-openapi schemas, but not cluster terms: the error parser is `ParseAPIError`, spans use `resource-*` and metrics the `resource_client` subsystem. No watch client: resource events are not delivered yet. `queryclient` runs data source queries through Grafana's query service (`datasource.grafana.app`) in place of `/api/ds/query`, over the same `APIClient` shape, and returns `backend.QueryDataResponse`. It defines that interface itself, so a plugin that only queries does not link `resourceclient` and apimachinery. Query errors come back in their results; `queryclient.Error` is for requests Grafana does not run. It accepts `text/jsonl` and `application/json`, reads the one the response's `Content-Type` names (the two start alike, so the body cannot tell them apart), and collects a stream into the response Grafana sends whole, by the rules of Grafana's chunked query protocol. A plugin that imports `data/arrow` also accepts `application/vnd.grafana.pluginv2.QueryDataResponse`: v0's protobuf `QueryDataResponse`, with Arrow frames, read with `protowire` so no v0 types come back. Without the import, `queryclient` does not ask for it, and Arrow frames fail with `arrowcodec.ErrNotLinked`. Grafana should serve this type from the query service and the data source API servers; it does not yet (grafana/grafana#135969 was a proof of concept). Later, `queryclient` routes a request for one data source, without expressions, to that data source's API server, and sends the others to the query service. |
| Metrics | Every collector registers on `prometheus.DefaultRegisterer` through `metrics.Register`, and `CollectMetrics` gathers the default gatherer. No `metrics.Provider` or `PrometheusCollectors`. Authentication duration and remote signing-key cache/fetch metrics separate token checking from handler time; see [request performance metrics](../performance.md). |
| Health and metrics services | `HealthService` (`v3-health`) is `Handlers.CheckHealth`, or the managed instance's health handler. `MetricsService` (`v3-metrics`) is registered by the SDK and cannot be replaced. A health check without a resource runs the process check that `/healthz` runs. |
| Instances | `plugin.Instance` holds the handlers and cleanup for one parent object revision. `RunOpts.ManageInstances(groupResource, factory)` registers route, data and health adapters for one resource type, in a bounded LRU keyed by namespace, group, API version, resource, name and revision. A new revision retires the old instance after its requests drain. Cache settings apply per field in order from `RunOpts.InstanceDefaults` (a `plugin.InstanceConfig`), `[plugin.instances]`, `[plugin.instances.<resource>.<group>]`, `[plugin.<id>.instances]` and `[plugin.<id>.instances.<resource>.<group>]`. Grafana forwards flat `instances_*` keys from `[plugin.<id>]`. See [Instances](../instances.md). |
| CAP readiness | In server mode, a manifest that asks for extra permissions needs a CAP token and exchange URL. Readiness checks the exchanged token's grants with authlib's permission matcher. `/readyz` and gRPC health share the polled result, which starts as not ready. |
| Process modes | v3 keeps the go-plugin subprocess mode, alongside server mode. |
| Launch targets | `plugin.WithTargets` overrides `plugin.target` (`GF_APP_TARGET`). The default, `all`, starts the gRPC server and every runnable; `none` starts only the gRPC server; named targets run only those runnables, with no gRPC server. |
| Host package | `plugin/grpcplugin` is the host side: the v3 client, `NewRouteHTTPHandler`, `RegisterServices` and `NewInProcessClient`. It takes `plugin.Handlers`, so it links all of `plugin` (23.5 MB, against about 16.2 MB without it). It stays that way: every plugin links `plugin` to serve, and the only client-only process, Grafana, links `plugin` for its in-process core apps. |
| Tenant and config | No `GrafanaConfig`, `UserAgent` or tenant fields. Plugins get the namespace and must not depend on the Grafana version. Process configuration comes from [INI, environment and properties](../configuration.md). Licensed plugins read `GF_MARKETPLACE_LICENSE_PATH` or `GF_MARKETPLACE_LICENSE_TEXT`. |
| Datasource settings | CUE generation supplies the shared [Grafana datasource spec](https://github.com/grafana/grafana/blob/main/pkg/apis/datasource/v0alpha1/datasource.go#L128) for every `DataSource` version. It requires `title` and `jsonData`. Optional fields are `access` (direct or proxy), `readOnly`, `url`, `user`, `database`, `basicAuth`, `basicAuthUser` and `withCredentials`. Plugins define only the contents of `schema.spec.jsonData`. Generated manifests store that object as `schemas.DataSourceJsonData` and omit it for an unconstrained object. Only the rendered OpenAPI document includes the shared spec. `openapi.Build` also accepts the older full `schemas.DataSource` and uses only its `spec.jsonData`. |
| Settings | Settings are passed on each request as a `ResourceObject`. `httpsettings.Options`, `ProxyOptions` and `ProxyClient` read the plugin's settings, an app's Settings `spec` or a data source's `spec.jsonData`, and the decrypted secure values; no instance-settings types or numeric IDs. `backend.SettingsJSONData` returns what v0 called `JSONData`: an app's Settings `spec`, where Grafana keeps the app's `jsonData`, or a DataSource's `spec.jsonData`. It returns one value so that `migrate` can rewrite v0 reads in place, and returns nil for an object without settings or with JSON that does not parse; code written for v3 decodes the object into the generated settings type. App settings are a namespaced `app`/`Settings` kind and datasources a `datasources`/`DataSource` kind, each with a declared health check (required), and for datasources an optional `query` endpoint. Their `resources` paths go to `CallRoute` with the settings as the parent; `proxy` paths are handled by Grafana's router. |
| Routes for every method | A GET operation that declares `x-grafana-any-method: true` also answers every method its path declares no operation for: `routes.Parse` serves it for HEAD, POST, PUT, PATCH, DELETE and OPTIONS (OPTIONS only when its access check names a verb), and a published OpenAPI document keeps only the GET operation. CUE declares it with the route method `"*"`. This is how a backend app's open-ended `/resources` and `/resources/{path:*}` are declared: by the `plugin.json` converter and in the Settings kind `migrate` writes. It changes no request a plugin gets; replacing these routes with declared ones is a later step, which starts by listing the plugins that still declare them. |
| Access tokens | `auth.NewAuthenticatorFromEnv` accepts only signed tokens with an expiry that has not passed. The SDK fetches the keys at `GF_JWKS_URL` itself: keys over five minutes old are refreshed in the background on the next request, keys over ten minutes old are not used, and redirects stay within the URL's origin. |
| Shared Grafana INI | Generated configuration supplies `ConfigPluginID()` before construction. SDK launches fall back to the build ID. The loader matches flat Grafana keys and nested SDK sections for this ID, ignores unrelated Grafana settings and validates declared application sections. Source priority applies before plugin specificity for application fields. |
| Default log level | A shared `slog.LevelVar` applies the launch level to the built-in logger and its children through cleanup. Log calls avoid parsing settings. |
| Process configuration | `plugin.Run` infers T from the constructor. Plugins with only shared settings accept `_ plugin.StandardConfig`. Application settings live under `[app]`. Tests can pass the same constructor to `plugin.ConfigureDefaults` and own cleanup on success. In-process callers use `pluginconfig.Load[T]` or `pluginconfig.Defaults[T]` to construct T without installing process settings. Common settings are shared by SDK clients during the process launch. Existing environment names continue to work. A field lists the variables a plugin read it from before in `legacyEnvVar` (`@legacyEnvVar` in CUE); they rank below its own variables, and each use logs a warning. |
| Environment | Package `env` lists launch settings and imports only the standard library. The go-plugin handshake key and value stay in `internal/pluginconfig/settings` because Grafana supplies them as part of the protocol. Only `internal/pluginconfig/settings` reads the environment and handles legacy fallbacks. The accessor stays separate from the loader so logging and SDK clients can read settings without importing the INI parser. Its constants identify settings that also accept INI and command-line values. Environment-only inputs keep their `env` names. |
| Tracing | `plugin.Run` sets up the global provider from shared settings and shuts it down last. Packages use `otel.Tracer`; there are no tracer setters or provider options. |
| Logging | One package, `…/v3/logging`, based on app-sdk's. The default logger and `logging.New` write to stderr. Grafana's go-plugin handshake cookie selects hclog JSON at debug level. Other processes use slog text at info level. Explicit levels take precedence. |
| JSON | `encoding/json/v2` is the only codec; no json-iterator. Frames and responses implement `MarshalJSONTo` and `UnmarshalJSONFrom`. Objects of kinds are JSON only, through `resource.ReadJSON` and `WriteJSON`; kinds have no codecs or encodings. Other encodings, such as YAML, are the router's job. Route bodies are unchanged. Numbers use the form `encoding/json` writes (`1e-7`, not `1e-07`): regenerate golden files rather than match them. |
| Arrow | Off by default. A plugin opts in by importing `…/v3/data/arrow`. |
| Feature flags | `featureflags.New` returns an OpenFeature client from one source: OFREP at `GF_INSTANCE_OPENFEATURE_PROVIDER_URL`, else the toggle list in `GF_INSTANCE_FEATURE_TOGGLES_ENABLE`, else Grafana's own `/ofrep/v1` under the configured API server URL (`api_access.router_url`). It fails at startup when the variables do not name one source. Evaluations target the request namespace. It is the only way to read toggles. |
| Handler errors | Handlers return gRPC statuses and use `backend.PluginError` or `backend.DownstreamError` to set the source. The SDK sends a `google.rpc.ErrorInfo` detail with domain `grafana.plugin.v3`, reason `ERROR_SOURCE` and metadata key `source`. An explicit source takes priority. Timeouts and cancellations default to downstream, other failures to plugin. Resource errors also carry the generated `StatusResult` detail. Admission denials, conversion results and individual query failures keep their response fields. |
| Experimental packages | v3 has no `experimental` tree. Packages come back one at a time, when a ported plugin needs them. `grafanaclient` is top level, and error sources are public in `backend`. |
| [Object conversions](router-conversions.md) | GroupDefinition.Versions contains VersionDefinition values. Each version carries its routes in VersionOpenAPI. GroupDefinition.Kinds is keyed by kind name. In Go, JSON and plugin CUE, each kind owns a versions map keyed by concrete group version. KindDefinition owns resource, namespace and folder scope, user readability, admission, fixed names, naming strategy and conversions. VersionedKindDefinition holds the version-specific schema and field mappings. `KindNamesForVersion` returns sorted names of kinds that declare a version. Callers use those keys to read shared settings and version-specific fields directly from the two maps. An exact `source` and `target` pair takes precedence over the shortest declared chain toward the target, then the kind-wide plugin default. A `noop` pair explicitly changes only apiVersion and counts toward coverage. Convert accepts and returns the decoded `map[string]any` of an unstructured object. The conversion/conversiontest package checks full objects through one-way paths and round trips. Unmatched pairs use automatic conversion. Only legacy AppManifest adapters use a kind conversion flag. The opt-in `conversion` package compiles a group for Grafana, plugin tests, the dev server and the CLI manifest generator. The generator requires paths in both directions between all concrete versions of each kind before writing JSON or Go. Scripts receive and return the entire object as a map and can run without OpenAPI definitions. The SDK sets the target GVK. The converter implements ConvertObjects and batches plugin callbacks. The host owns stored metadata and final GVK validation. |
| Kind hooks | [Admission](router-admission.md) and conversion live under `KindDefinition.Hooks`. Every CUE group requires a `versions` map. Shared kind properties and hooks go under `plugin.apis.<group>.kinds.<Kind>`. A single optional mutation runs before ordered validation rules. Each rule selects an engine by version. |
| Opt-in packages | Only consumers that import `data/arrow` or `featureflags` link arrow-go or OpenFeature. Only `conversion`, `admission` and `plugin/manifestcheck` use the bounded Risor compiler in `internal/hookscript`. The plugin loader accepts a checker function to keep Risor out of ordinary plugin binaries. CUE generation always validates scripts, including types-only generation. |
| OpenAPI tooling | kin-openapi and package `openapi` are for build tools and Grafana, not a plugin's runtime. Runtime packages use only kube-openapi's `spec3`, `validation/spec` and `common` types. |
| Served OpenAPI | `openapi.Build` and `grafana-plugin-sdk write-openapi` render a full group and version document, matching Grafana's offline exporter. `write-openapi --group` reads `plugin.api.json`. All custom methods require an ID before rendering. The app settings contract takes precedence over route components. See [OpenAPI generation](../openapi.md). |
| Route types | CUE routes use plain Go request parameters, bodies and responses. `{[string]: _}` generates a named `map[string]any`. Resource metadata and runtime object methods require explicit `responseMetadata` or a `responseKind`. |
| Generated route servers | `config.codegen.goServerEnabled` defaults to false. A group version can override it with `codegen.goServer`. Generated server interfaces share the clients' signatures. Registration binds CUE operations to `http.ServeMux` using the host route patterns. `routes.DecodeQuery` binds URL values directly to the parameter fields. `routes.WriteJSON` shares JSON and status handling across generated servers. Plugins own all implementations. Imported and proxy routes have their own handlers. |
| v0 handlers | No adapter. A ported plugin serves its `CallResource` handler as a route and its health check with `Handlers.CheckHealth`. |
| Grafana | Grafana has a v3 client next to the v0 one. It serves routes, admission and conversion; data and health calls are in Next. |
| Names | Where v3 has the same concept as plugin SDK v0, it uses v0's name: `plugin.Run` and `RunOpts`, `Handlers.QueryChunkedData`, `Handlers.CheckHealth` and `Handlers.CallRoute`, `plugin.Instance`, `plugin.InstanceFactoryFunc` and `RunOpts.ManageInstances`. Instance cleanup is an explicit `Close` callback. |
| Renames | Do not introduce aliases for intermediate names added within the same unmerged branch. The app API packages consolidated under `apis/app/v1alpha1` use direct import updates without aliases; its later move to `apis/apps/v1alpha1`, with the group, keeps the old path as aliases. Otherwise, before GA, a moved package keeps its old path as `//go:fix inline` aliases until the second alpha tag after the move; `internal/cmd/genalias` writes them and `grafana-plugin-sdk fix` applies them. A single renamed or removed name gets a `changes.md` row, not an alias. |
| Migration | Plugins move from grafana-app-sdk, plugin SDK v0 or both with `grafana-plugin-sdk migrate`, not `//go:fix inline`, which would need v3 imports in those modules. `migrate` finds the SDKs a plugin uses and moves both in one run. The target is a plugin on v3 alone: app-sdk's adapters (`plugin/appadapter`) are a fallback for code that needs app-sdk for now, such as watchers. `migrate` writes v3 handlers where the rewrite is mechanical, never adapter code: an app's validators and mutators that plugin.cue calls with engine `plugin` are served by a written `AdmissionReview`, and take the v3 request with the objects decoded as `metav1.Object`, which the generated types implement. It marks route handlers and the other admission functions to port. See [the migration tool](migrate-tool.md). The guides describe v3 as it is now. Apps with watchers or reconcilers move without them, or keep them through `appadapter.Runnable`. Canaries: app-examples' `example-todo-app` and `example-appsdktest-app`, and `ryantxu/noaa-datasource`. |
| Before GA | Nothing alerts v0 developers: no deprecation markers on v0, and only prerelease v3 tags (`v3.0.0-alpha.N`). |

## The protobuf types are the API

This is the largest difference from v0, and every v0 plugin feels it.

v0's `backend` package sits between the wire and the plugin: hand-written types (`QueryDataRequest`,
`CheckHealthResult`, `PluginContext`, …) that mirror the pluginv2 messages, conversions in both
directions for every call, and handler middleware for logging, tracing, metrics, error source, tenant,
HAR capture and alert forwarding.

v3 removes that layer. Handlers implement the generated service interfaces, read requests with the
generated getters and build responses with the generated builders (protobuf edition 2024, opaque API).
The message that came off the wire reaches the handler, and the response is sent as is.
Cross-cutting work runs as gRPC interceptors: authentication, tracing, request metrics and panic
recovery.

Why: less code and smaller binaries, no copies on every call, a field added to the `.proto` reaches
handlers without SDK changes, Grafana and the plugin use the same types, and a handler sees the
message Grafana sent behind one auth check.

The cost is a breaking change for every v0 plugin and every shared library built on v0's types
(`sqlds`, `grafana-aws-sdk`, …): handler signatures, request and settings types, and everything
that uses `backend.HandlerMiddleware`. The migration tool and guides cover it.

## Runtime

How `plugin.Run` serves a plugin. The code is in `plugin/run.go`, `plugin/run_opts.go` and
`plugin/handlers.go`.

- `plugin.Run(Configure)` loads and validates the application config, then calls
  `Configure` once. Version, build info, configuration checks and defaults skip
  construction. `opts.Run()` uses already built options and skips configuration
  loading. Both paths own `RunOpts.Close`, including on startup failure.
- `RunOpts.Handlers` holds `CallRoute`, `Admission`, `Conversion`, `QueryChunkedData` and
  `CheckHealth`. Only the ones set are registered; the others return Unimplemented. A plugin without
  an admission handler does not register the service, and host clients allow its admission requests.
- `RunOpts.Runnables` is the one list of background tasks, chosen at launch (see Launch targets).
  With named targets, `Run` exits when they finish, and a runner error cancels the others. With gRPC,
  runner errors are logged. A runner must honor context cancellation.
- `Healthy` and each selected runnable's `HealthCheck` feed `/healthz`; `Ready` and the CAP check feed
  `/readyz` and gRPC health.
- Every API call needs a nonempty group and version: the admission kind, the conversion target, the
  route and every parent object. Queries need a parent. A call without one gets `InvalidArgument`
  before a handler runs, and host clients check the same before token exchange. Only resource-less
  health and metrics have no API identity.
- `routes.Parse(group, version, opts)` resolves version and kind routes together. `Route.Declared`
  has a leading slash and is relative to the version. `Route.RequestPath()` gives the declared
  pattern relative to the namespace or object for `CallRouteRequest.Path`. The URL carries the
  concrete request. The instance manager implements the three resource services directly.
- A route's parent must belong to the request's group. A supplied namespace must match the
  request's, including an explicit empty namespace. If a host omits it, handlers and instance
  caches use the request namespace on a copy.
  The HTTP route adapter parses the URL once, checks it against the request's group,
  version and namespace, and rejects dot segments. It streams bodies in chunks of at most 64 KiB.
  Handlers read the original request with `routes.RequestFromContext`. `status` and `scale` are
  reserved for kinds.
- The request namespace propagates to outgoing calls whether or not the token was verified locally.
  Background calls name a namespace or use `WithAllNamespaces()`. `auth.AsApp` makes a handler's
  outgoing calls act as the plugin.
- `grafanaclient.New` is the one constructor, with token exchange and a 30-second default timeout.
  `resourceclient.NewClientRegistry` shares one transport, metrics and discovery cache between typed
  clients. `TypedClient.ListAll` owns pagination. `Update` checks the object's resourceVersion and
  returns a conflict when the stored object changed. Generated route clients encode query parameters
  with `resourceclient.QueryValues`. Responses over 64 MiB are rejected, and paths with dot segments
  are refused before sending.
- A host that runs an app in its own process serves its `plugin.Handlers` with
  `grpcplugin.NewInProcessClient`, or on its own gRPC server with `grpcplugin.RegisterServices`.
  `grpcplugin.NewRouteHTTPHandler` forwards an HTTP request to a route client, drops credential
  headers and filters response headers as Grafana does for plugin resources.
- `plugin/plugintest` calls admission, conversion and route handlers in tests as a host does, without
  a gRPC server.

## Branches and releases

| | Before GA | At GA |
| --- | --- | --- |
| `main` | v0, default branch, tags `v0.N.x` | renamed `v0`; keeps v0 fixes |
| `v3` | v3 prereleases, tags `v3.0.0-alpha.N` | becomes the default branch, tags `v3.x.y` |
| Tools module | tags `tools/v3.0.0-alpha.N` | tags `tools/v3.x.y`, the same numbers as the runtime |

Go resolves versions by tag, so branch names never appear in a plugin's `go.mod`. Before GA, v3
tags get no GitHub Release, so the repository's Releases page lists only v0.

Until GA, every shared fix and dependency update lands on both branches: fixes land where they were
found and are cherry-picked to the other soon after. Pull requests for v3 target `v3`.

## Open questions

- How long is v0 supported after GA, and for which kinds of fixes?
- Which parts of app-sdk do not move into v3, and where do they go instead? So far `k8s/apiserver` and
  `plugin/httpadapter` stay behind.
- Does the build CLI ship at GA, or only the mage targets?
- Instances are keyed by the parent's revision, so hosts must change the revision when decrypted
  secure values change. Is that the right contract, or should the key include a secure-values revision?
- `routes.NewHandler` links the protobuf package and gRPC into `routes` (10.0 → 17.5 MB). Keep it
  there, or move the adapter to a subpackage?
- `grafanaclient.New` returns `ErrNoAPIServerURL` without a configured API server URL, and each plugin
  decides what to do. Keep that, or let the manifest say a plugin needs API access?
