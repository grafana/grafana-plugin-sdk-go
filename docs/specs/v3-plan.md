# Moving to v3

Status: in progress, phase 1 · Last updated: 2026-12-18

v3 merges grafana-plugin-sdk-go and grafana-app-sdk into one SDK,
`github.com/grafana/grafana-plugin-sdk-go/v3`. It is built on its own `v3` branch, and v0 keeps
shipping from `main` until v3 reaches GA.

Background and the reasoning behind each decision:

- [Why v3](../why-v3.md): the case for v3, in one page.
- [v3 on its own branch](https://claude.ai/artifact/U3zQ9ZHDxMqbCdzwEi2zkJ): the branch model this plan follows.
- [The original merge proposal](https://claude.ai/artifact/AnsRLC7FRYKzCdM5U4mo6s): module layout, logging,
  JSON, arrow and binary size. Where the two disagree, the branch model wins.

## Goals

- **One SDK** for apps and datasources. Most of grafana-app-sdk moves here, and its repository is archived.
- **Multi-tenant first.** A v3 plugin knows its tenant only by namespace, and its request objects never
  carry a `PluginContext`.
- **One behaviour per import path.** `…/backend` (v0) behaves exactly as it does today; `…/v3/backend`
  has the v3 contract. No facades or aliases join the two lines.
- **Smaller plugins:** arrow is optional, and build tooling stays out of a plugin's module graph.
- **The protobuf types are the API.** Handlers take and return the generated messages, with no
  hand-written types, conversions or middleware in front of them. This is the largest change from v0;
  see [below](#the-protobuf-types-are-the-api).

## Decisions

These are settled. Changing one means updating this list and the design doc.

| Area | Decision |
| --- | --- |
| Module path | `github.com/grafana/grafana-plugin-sdk-go/v3`, at the root of the `v3` branch |
| Modules | One runtime module (`…/v3`) holds everything plugins link. Build tooling is a separate module, `…/tools/v3` in `tools/`, so it never enters a plugin's graph. `magefiles/` is a module of its own. A committed `go.work` puts the three in one workspace (2026-12-17); `tools/go.mod` has no `replace`, so `go run …/tools/v3/cmd/grafana-plugin-sdk@<tag>` works, and CI builds `tools` with `GOWORK=off` against the runtime version it requires. |
| API types | Handlers use the generated `grafana.plugin.v3` types directly. v3 has no hand-written request or response types in front of them, no to/from-protobuf conversion, and no SDK handler middleware chain. Cross-cutting concerns are gRPC interceptors. See [The protobuf types are the API](#the-protobuf-types-are-the-api). |
| Generated Go package | Protocol messages live in `genproto/v3/plugin`, with Go package name `pluginproto`, so imports need no alias alongside the runtime `plugin` package. The wire package remains `grafana.plugin.v3`. |
| Protocol | The `grafana.plugin.v3` gRPC services. The protobuf lives in `proto/plugin/v3` with package `grafana.plugin.v3`, so the gRPC names match app-sdk and Grafana. The go-plugin handshake stays at protocol version 2. The SDK module and the protocol share the version v3: they arrive together, and one number is easier to follow than two. |
| App plugins | `plugin.RunOpts{...}.Run()` serves only the `grafana.plugin.v3` services, through `internal/serve`, and does not link the pluginv2 protobuf (`backend.proto`). A binary can also link plugin SDK v0, and grafana-app-sdk v0.67.0 or later, which uses this module's `grafana.plugin.v3` protobuf package (2026-12-18, checked with app-examples' `example-appsdktest-app` on [grafana-app-sdk#1783](https://github.com/grafana/grafana-app-sdk/pull/1783)). Only one of them serves the plugin process. grafana-app-sdk before v0.67.0 has its own copy of the `grafana.plugin.v3` package, which conflicts with this module's at init. |
| App-sdk packages | Keep manifest, resource, routing and client models. Remove `app.Provider`, `app.Config`, `app.App`, `simple.App` and `plugin/appadapter`. A plugin constructs dependencies and registers generated service handlers directly with `plugin.Run`. `routes.NewHandler` adapts a standard HTTP handler to the route service. |
| Kinds a plugin calls | A plugin generates code only for the kinds it hosts. It calls APIs it does not host, such as Grafana's folders, with `resourceclient.SchemalessClient` and `resource.UntypedObject`, not with a copy of the other app's kinds. Typed clients for those APIs are to come from a shared module the hosting app publishes; until then, plugins stay with untyped objects. The codegen config has no option for client-only kinds. |
| Native Kubernetes | v3 runs apps only through the plugin gRPC model: no native Kubernetes operator, webhooks, CRDs or watch. |
| App manifests | AppManifest v1alpha2 adds an optional version rewrite target (approved 2026-12-18). Rewrite entries contain only name and rewrite, generate no types, and must target a concrete sibling version. Runtime rewriting is not implemented; aliases are not served or preferred. Grafana's server rewrites requests for an alias to its target version, so a plugin only sees the target (decided 2026-12-19); Grafana does not do this yet. AppManifest v1alpha2 is the only manifest version: kind schemas are OpenAPI documents. v3 has no AppManifest v1alpha1, no CRD-shaped schemas and no CRD output, in the runtime, `openapi` or codegen. |
| Plugin manifest | `server` declares whether the plugin serves gRPC; configured handlers and additional gRPC registrations require it to be true. With false, the default launch runs background tasks only. `runnable` declares each task’s target and description and maps to `Manifest.Runnables`; names match `Runnable.Target()` implementations exactly. Names use 1–15 lowercase letters, digits or hyphens, beginning and ending with a letter or digit; `all` and `none` are reserved. Runtime and CUE validate this filename/label contract. `RunOpts.Manifest` is one `plugin.Manifest` with plugin properties and owned groups. `plugin.api.json` is a versioned `PluginManifest` (`plugins.grafana.app/v1alpha1`), with independently versioned AppManifest documents in `spec.apis`. Explicit `LoadManifest`/`ReadManifest` converts it to the runtime type and normalizes deprecated AppManifest routes into OpenAPI paths using Grafana’s precedence rules; AppManifest types remain unchanged. Every group must equal the plugin ID, equal `<pluginID>.datasource.grafana.app`, or be a DNS subdomain ending in `.ext.grafana.app`; duplicate groups and unsupported versions fail. Run validates before startup and uses the ID and groups for authentication and CAP readiness. The ID is required, with no build-info fallback or implicit file loading. CUE in `kinds/pluginmanifest.cue` generates the wire types; `mage kinds` also writes the test app’s embedded `plugin.api.json`. |
| Legacy plugin definitions | `internal/pluginjson` reads existing `plugin.json` files for app-only conversion through plugin.DeriveManifestFromPluginJSON. The result owns the plugin ID API with v0alpha1 app/Settings, backend resource routes and proxy declarations. Legacy IAM action/scope grants live temporarily on plugin.Manifest.Permissions and may be replaced; AppManifest is unchanged. Identity, capabilities and IAM action/scope permissions are typed; proxy routes reuse `routes.ProxyTarget`. Other fields remain raw JSON. Parsing checks ID and plugin type without applying Grafana server defaults. The reader stays internal; manifest conversion is a separate step. Conversion materializes trailing-slash aliases and probes ServeMux matching against the supported legacy matcher semantics without importing Grafana. Compatible overlaps and wildcards are checked with the host forwarding adapter, routes.MatchProxyPath, which rejects nonmatches and returns a decoded legacy suffix; hosts must use it or equivalent legacy matching. Explicit HEAD operations override GET fallback. OPTIONS is retained in OpenAPI publication. Derivation reads only plugin.json and builds its settings API. Additional AppManifest data is appended manually to Manifest.APIs; settings composition and overrides are not supported. DeriveManifestFromPluginJSON is the single temporary migration helper, accepting one reader; callers must use LoadManifest/ReadManifest whenever plugin.api.json is available, even if invalid. Loading is strict by default; WithPartialRoutes opts into reporting and omitting invalid route declarations, while structural errors remain fatal. v0 PluginSchema support stays excluded. |
| Build-time plugin manifest | The tools/manifest.Ensure step creates plugin.api.json only if absent, using the public legacy derivation helper and explicitly supplied AppManifest files. Existing files are authoritative and validated with Manifest.ValidatePluginJSON without rewriting or fallback. Mage app backend targets run it before compilation; the manifest CLI command supports frontend and other builds. Publication uses a complete temporary file and exclusive hard link to avoid overwriting concurrent output. CUE generation owns the complete PluginManifest; generate --plugin-dir validates it against plugin.json before writing, while the external manifest Update command can still replace individual APIs. The generator removes obsolete kind code. For a plugin with one API, generate --plugin-dir also writes that AppManifest to app-sdk-manifest.json, which Grafana reads; it keeps doing so until Grafana loads plugin.api.json, then stops (decided 2026-12-19). Compatibility requires legacy identity, IAM grants and route coverage, rejects changed proxy behavior, and permits nonconflicting additions. Tools pins a published runtime commit containing the manifest APIs, including version rewrites. |
| Manifest Go types | Generated manifests expose `LocalManifest()` and schemas. Go generation also emits `LocalPluginManifest() plugin.Manifest`, constructing a Go literal with independent copies of the generated API data. Validation happens during generation and in Run, independently of JSON file output. ManifestData.DeepCopy copies nested manifest, schema and JSON extension data without JSON encoding; both generated accessors return independent data. Multiple APIs use group-qualified LocalManifest names and schema symbols. Grafana Router hosts kinds from the manifest and calls protobuf services; it does not need app-sdk’s Kubernetes API-server Go type resolver. Do not generate `GoTypeAssociator`, its lookup functions or type maps. Clients use generated kinds and route types directly. |
| CUE generation roots | The CLI accepts only plugin declarations. Each selected root declares plugin properties and runnable targets/descriptions directly, with CUE API declarations in an apis map keyed by group. Values can list versions directly or use explicit API declarations for group-level options; map keys supply the group, and output groups are sorted. A version can set preferred: true (for example through a reusable preferredVersion CUE value). More than one marker per group, or a conflicting explicit preferredVersion, fails generation; otherwise the existing fallback applies. Versions may use importOpenAPIFile to merge a saved OpenAPI document relative to the CUE package; imported schemas do not generate additional types. The authoring model omits apiVersion, kind and spec; the generator supplies the versioned PluginManifest envelope and versioned AppManifest documents, without standalone AppManifest outputs. Generation settings live in a sibling config.cue at the CUE package root; config is the default configuration selector and selects the plugin root by default, conventionally declared in plugin.cue. Mage has no test-app-specific manifest properties. Leader election remains a future runnable capability. |
| SDK kinds layout | One CUE package under `kinds/` contains both kinds. `appmanifest_compat.cue` holds the app-sdk-compatible AppManifest kind and its generation manifest; `appmanifest_v1alpha2.cue` preserves its schema. `pluginmanifest.cue` holds PluginManifest and its generation manifest. Shared `config.cue` provides `config` and `pluginManifestConfig`, selecting the two plugin declarations. Separate configurations preserve the API groups and generated paths: `apis/appmanifest/v1alpha2`, `apis/manifestdata`, and `apis/plugins/`. Standalone manifest JSON generation is disabled. `app` holds the AppManifest runtime model and `plugin` holds the PluginManifest runtime model. `mage kinds` runs both configurations and regenerates the test app. |
| Object metadata | One accessor, `resource.Accessor(obj) (resource.Object, error)`, reads and writes object metadata, like `meta.Accessor` in apimachinery. It is based on Grafana's `GrafanaMetaAccessor` (`pkg/apimachinery/utils/meta.go`, with the parts of `manager.go` it needs; both approved for copying under Apache-2.0). It uses Grafana's `grafana.app/` annotation keys and still reads the old `grafana.com/` ones. `resource.Object` is the accessor's interface (`metav1.Object` with the GVK, spec, status and the annotation helpers), not something typed objects implement. Typed objects are passed as `runtime.Object` in clients, codecs, schemas, lists and admission; generated kinds keep `GetSpec` and `SetSpec`, and copy with `DeepCopyObject`. `resource.Kind` exposes `GroupResource() schema.GroupResource` using the declared API group and resource name, independent of object metadata and API version. Generic `GetSubresource` and `SetSubresource` methods are removed from generated and hand-written types. Use fields directly, or the accessor’s `GetStatus` and `SetStatus`, which support struct fields and the typed, untyped and unstructured status containers. `StaticMetadata`, `CommonMetadata`, their methods and `Copy()` are gone, from the runtime, the hand-written types and the generated code, and so are the `resource` stores. Later, Grafana's `utils.MetaAccessor` can wrap the v3 one. |
| Client packages | `resourceclient` owns resource operations, typed clients, discovery and custom routes. It accepts an `APIClient` transport; `grafanaclient` provides Grafana authentication and HTTP connectivity. The former `apiclient` package is renamed to `resourceclient`. |
| API terminology | Grafana APIs are Kubernetes-shaped: groups, versions, namespaced resources, metadata and Status errors. Keep apimachinery wire types and kube-openapi schema types; avoid cluster terminology for Grafana HTTP requests. The error parser is `resourceclient.ParseAPIError`, spans use `resource-*`, and metrics use the `resource_client` subsystem. |
| Kubernetes client | The resource clients send plain `net/http` requests to Grafana's `/apis` through `resourceclient.APIClient`, which `grafanaclient` implements with token exchange. v3 does not link `k8s.io/client-go`, `k8s.io/api` or `apiextensions-apiserver`, and has no watch client. Resource events are not delivered to apps yet. |
| Metrics | Process-wide: every collector registers on `prometheus.DefaultRegisterer` (`metrics.Register`), and `CollectMetrics` gathers the default gatherer. No `metrics.Provider` or `PrometheusCollectors`. |
| Health and metrics | `HealthService` (`v3-health`) is a normal generated handler in `Handlers.CheckHealth` and managed resource handlers. `MetricsService` (`v3-metrics`) is registered by the SDK with its internal default-registry collector; plugin authors cannot replace it. Resource-less health uses the same process check as `/healthz`. Hosts must adopt both services and keys; `v3-diagnostics` is no longer registered. |
| v3 services | From app-sdk: Admission, Conversion, Route (`CallRoute`). Copied from v0 without `PluginContext`: Health (`CheckHealth`, whose request carries the settings object as a `ResourceObject`), Metrics (`CollectMetrics`, which is process-wide) and Data (`QueryChunkedData` only). One `ResourceObject` message carries a resource in every request; on `CallRoute` its fields 1 to 5 match app-sdk's `RouteResource`, so Grafana's app-sdk client stays compatible. No Stream service until a plugin being ported needs one. |
| Not in v3 | Unary `QueryData` (a whole-frame response is one chunk per frame) and `CallResource` (replaced by `CallRoute`). |
| pluginv2 | v3 neither contains nor serves the pluginv2 protobuf (`genproto/pluginv2`). A v3 plugin needs a Grafana that calls the v3 services. A plugin that still has v2 callers registers plugin SDK v0's services on the same server with `RunOpts.RegisterGRPCServices` (2026-12-18), deprecated from the start: it exists only for grafana-app-sdk's `plugin.WithAppFunc`, which fewer than ten deployments use. |
| Instances | `Instance` is the factory result: handlers and cleanup for one parent revision (2026-12-17; named after plugin SDK v0's instances on 2026-12-18). The manager is private; `plugin.RunOpts.ManageInstances` registers route, data and health adapters and cleanup for an explicit `schema.GroupResource`. Repeated calls register distinct resource types with separate factories and cache options; duplicates fail without changing the config. Cleanup composes with previously registered instances and custom cleanup. Other resource types use direct handlers without instance construction. This renames individual symbols without aliases. A different RV or API version retires the previous entry for the resource in arrival order; existing requests drain before cleanup. Optional idle expiration starts after the last request releases. Process-wide metrics report cached and draining entries, construction failures and eviction reasons, labeled by API group and plural resource name. Namespace, name, API version and revision are not labels. `plugin.RunOpts.ManageInstances` supplies data, route and resource-health adapters through `RunOpts.Handlers`. A bounded LRU keys entries by namespace, group, API version, resource, name and RV. Factories run once per concurrent miss; cleanup waits for active requests. `RunOpts.Close` lets `plugin.Run` own cleanup, including startup failures. See [Instances](../instances.md). |
| CAP readiness | In server mode, manifests requesting extra permissions require a configured CAP token and exchange URL. Readiness checks the exchanged token's grants and delegation with authlib's permission matcher, including exact `plugins.app:access` delegation for app-plugin groups. Checks compose with `RunOpts.Ready`; neither an insecure incoming transport nor a custom callback bypasses them. HTTP `/readyz` and gRPC health Check/Watch share a polled result, initially not ready. Liveness, subprocess mode and named runners are unchanged. |
| Process modes | v3 keeps the go-plugin subprocess mode, alongside server mode. |
| Launch targets | `GF_APP_TARGET` or `plugin.WithTargets` selects a process role (decided 2026-12-19). The default, `all`, starts the gRPC server and every runnable; `none` starts only the gRPC server; named targets run only those runnables, with no gRPC server. app-sdk's `plugin.Run`, which serves the API whatever the target, moves to this meaning. |
| Host package | `plugin/grpcplugin` is the host side: the v3 client, `NewRouteHTTPHandler`, `RegisterServices` and `NewInProcessClient`. It takes `plugin.Handlers` and so links all of `plugin`: 23.5 MB against about 16.2 MB without it (19 December). It stays that way (decided 2026-12-19): every plugin links `plugin` to serve, and the only process with just a client, Grafana, links `plugin` for its in-process core apps. |
| Tenant and config | `GrafanaConfig`, `UserAgent` and the tenant fields go away. Plugins get the namespace and must not depend on the Grafana version. Process configuration comes from environment variables; licensed plugins read a license file or variable (`GF_MARKETPLACE_LICENSE_PATH`, `GF_MARKETPLACE_LICENSE_TEXT`). |
| Settings | Settings are passed explicitly as a `ResourceObject` on each request. `httpsettings.Options`, `ProxyOptions` and `ProxyClient` read `spec.jsonData` and the message's decrypted secure values; no instance-settings types or numeric IDs. Basic-auth fields live in `jsonData`. HTTP metric labels retain their names, using the resource name for identity and API group for type; the default SOCKS username is the resource name. The namespaced `app`/`Settings` declaration describes app configuration in generated OpenAPI; Grafana adoption and the `DataSourceSettings` contract remain phase 2 work. |
| Access tokens | `auth.NewAuthenticatorFromEnv` accepts only signed tokens that have an expiry that has not passed. The SDK fetches the keys at `GF_JWKS_URL` itself, not with authlib's key retriever, which keeps a fetched key for the life of the process and follows redirects to any host. Once fetched keys are five minutes old, a request starts a fetch in the background and does not wait for it; nothing fetches without requests, so an idle plugin does not poll. Keys ten minutes old are not used, even while fetches fail: the next request waits for a fetch, and is rejected if it fails. So a key removed from the set stops working within ten minutes, and a plugin with traffic rides out a keys server (auth-api in Grafana Cloud) outage of about five minutes. A token whose key ID is not in the set fetches the keys too, at most once a minute. The fetch follows redirects only within the URL's origin (2026-12-18). |
| Environment | Package `env` names every environment variable the SDK reads, and reads them (`env.Get`, `env.Lookup`, with fallback to legacy names). It imports only the standard library. A forbidigo rule in `.golangci.toml` stops other packages calling `os.Getenv` or `os.LookupEnv`, and `internal/optionaldeps` checks that `env` links only the standard library. v3 has no `GrafanaCfg`: nothing sets per-request Grafana configuration, so the proxy settings and the response limit come from `env` alone. |
| Tracing | `plugin.Run` sets up the global provider automatically from environment settings, with service attributes from the plugin ID and build info. There is no `Config.Tracing` or public provider-options type. Plugins use `otel.Tracer` and add attributes to individual spans. |
| Logging | One package, `…/v3/logging`, based on app-sdk's. Its default logger writes the hclog-style JSON that Grafana reads from a plugin's stderr. Done. |
| JSON | `encoding/json/v2` is the only codec; json-iterator and `GF_PLUGIN_JSON_V2` are gone ([#1907](https://github.com/grafana/grafana-plugin-sdk-go/pull/1907) added the codecs to v0 as an opt-in). `Frame`, `Frames`, `Labels`, `Threshold`, `QueryDataResponse` and `DataResponse` have `MarshalJSONTo` and `UnmarshalJSONFrom` methods, so `encoding/json` and `encoding/json/v2` stream them. Objects of kinds are always JSON: `resource.ReadJSON` and `resource.WriteJSON` read and write them, and kinds have no codecs or encodings (`resource.Codec`, `KindEncoding` and the generated `<Kind>JSONCodec` are gone). Other encodings, such as YAML, belong to Grafana's router, not the plugin. Route bodies are unchanged: `CallRoute` carries them as `CallResource` does in v0. Numbers use the standard form that `encoding/json` and JavaScript write (`1e-7`), not json-iterator's `1e-07`: regenerate golden files written with json-iterator rather than match them. Done. |
| Arrow | Off by default. A plugin opts in by importing `…/v3/data/arrow`. |
| Feature flags | `featureflags.New` returns an OpenFeature client configured from the process environment: OFREP at `GF_INSTANCE_OPENFEATURE_PROVIDER_URL` when it is set; else the explicit toggle list in `GF_INSTANCE_FEATURE_TOGGLES_ENABLE` when it is set, even empty; else OFREP at Grafana's own `/ofrep/v1` under `GF_API_ACCESS_ROUTER_URL`, the URL the API client uses (with its CA and TLS settings, and no token: the endpoint needs no authentication). `featureflags.New` fails at startup when the variables do not name one source: a provider URL without a type, a type without a URL, or a provider URL and a toggle list together. OFREP results are cached for `GF_INSTANCE_OPENFEATURE_CACHE_TTL`, or five minutes. The provider is registered under its own OpenFeature domain, not the default. Every evaluation targets the request namespace (`auth.RequestNamespace`) and carries the host's `GF_INSTANCE_OPENFEATURE_CONTEXT` attributes. It replaces v0's per-request `GrafanaCfg.OpenFeature()`. It is the only way to read feature toggles: `GrafanaCfg.FeatureToggles`, `backend.FeatureToggles` and `backend.EnabledFeatures` are gone, and so is `backend/httpsettings` forcing TLS 1.3 when Grafana enables `pluginsForceTls13`. That toggle is experimental, off by default and not enabled in Grafana Cloud; if v3 needs it, it comes back as a minimum TLS version in `env`, not as a toggle. Grafana sends the `GF_INSTANCE_OPENFEATURE_*` variables only per request today. Plugins do not wait for that: without a toggle list, the API server URL is enough to evaluate flags at Grafana's `/ofrep/v1`. |
| Experimental packages | v3 has no `experimental` tree. Packages come back one at a time, when a plugin being ported needs them. Moved out first: `grafanaclient` (top level), the error-source types (now public through `backend`, with implementation in `internal/status`), and the feature-toggle constants (since removed: see Feature flags). Removed: `apis/datasource/v0alpha1`, `pluginschema`, `schemabuilder` (v3 plugins write an AppManifest directly), `marketplace`, `slo`, `featuretoggles`, `e2e`, `http_logger`, `mock`, the golden-file checker, `authclient`, `actions`, `concurrent`, `macros`, `errorsource`, and the root package's frame sorter, file-info frame and REST client. |
| Opt-in packages | `data/arrow` and `featureflags` stay in the main module, and only the plugins that import them link arrow-go or OpenFeature. No other package may import them: a depguard rule in `.golangci.toml` catches direct imports, and `internal/optionaldeps` fails if any other package links them indirectly. Tests are exempt. |
| OpenAPI tooling | kin-openapi and package `openapi` are for build tools and the Grafana server, not a plugin's runtime. Runtime packages use only the kube-openapi types their manifest and route models are made of (`spec3`, `validation/spec`, `common`). Two depguard rules in `.golangci.toml` enforce it, and `internal/optionaldeps` fails if any package other than `openapi` itself links it: nothing else in the runtime module imports `openapi`. |
| Served OpenAPI | Build tooling calls `openapi.Build` or `grafana-plugin-sdk write-openapi` to render a full group/version document, including CRUD, status, discovery and eligible generic routes. Generated built-in contracts come from Grafana's offline exporter; parity fixtures compare complete documents. Example processing is moved from Grafana under Apache-2.0, as authorized by the repository owner. No Grafana or Kubernetes API-server dependencies are added. Grafana adoption of the shared renderer is a follow-up; see [OpenAPI generation](../openapi.md). |
| Open-map route responses | `{[string]: _}` generates a named `map[string]any` Go type. Set `responseMetadata.typeMeta: false` for a plain JSON object without a Kubernetes metadata wrapper. |
| v0 handlers | No adapter. `backend` has no `PluginContext`, no v0 request types, no handler interfaces and no handler middleware. A ported app serves its `CallResource` handler as a route (Grafana forwards the settings' `resources` subresource to `CallRoute`, with the settings object as `resource`) and its health check with `RunOpts.Handlers.CheckHealth`. `backend/v0adapter` did this for a while (`42f5a89`) and was removed. |
| Grafana | Grafana supports both lines: a separate v3 client next to the v0 one, with adapters between them. |
| Renames | Before GA, a moved or renamed package keeps its old path as `//go:fix inline` aliases until the second alpha tag after the change. `genalias` (`internal/cmd/genalias`) writes them, as for `apiclient` and `genproto/pluginv3`, and `grafana-plugin-sdk fix` applies them. It runs the `inline` analyzer until no fix is left, because `go fix -inline` (Go 1.27.5) writes nothing to a file whose fixes overlap, as nested calls of old functions do. Variables cannot be inlined; the old package keeps them as plain variables. Renamed or removed single names get no alias (2026-12-17): few plugins are on v3 yet, and hand-written aliases add API to keep for two tags. The ones already written, in `backend/status` and `plugin/deprecated.go`, stay until they expire, except `plugin.ServeOpts` and `plugin.Serve`, which went with the Names change. Every alias written so far (`apiclient`, `genproto/pluginv3`, `backend/status`, `plugin/deprecated.go`) was in `v3.0.0-alpha.1` and `v3.0.0-alpha.2` and is removed before `v3.0.0-alpha.3`. `genalias` and `fix` stay for later moves; their tests use generated and fixture aliases. |
| Names | Where v3 has the same concept as plugin SDK v0, it uses v0's name (2026-12-18), so a ported plugin reads the same: `plugin.RunOpts` and `opts.Run()`, like v0's `backend.ServeOpts` and `backend.Serve` but named after `plugin.Run`, since a process with named targets starts no server; `Handlers.QueryChunkedData`, `Handlers.CheckHealth` and `Handlers.CallRoute` (v0's `QueryChunkedDataHandler`, `CheckHealthHandler` and `CallResourceHandler`, without the suffix); `plugin.CheckHealthHandlerFunc`; and `plugin.Instance`, `plugin.InstanceFactoryFunc` and `RunOpts.ManageInstances` (v0's `instancemgmt.Instance`, `datasource.InstanceFactoryFunc` and `datasource.Manage`). `RunOpts` replaces `Config`, which reads like saved settings. `routes.NewHandler` drops the stutter of `routes.NewRouteHandler`. Within v3 these renames have no aliases. Handler fields match their generated methods: `QueryChunkedData` makes the streaming contract explicit. `CallRouteHandlerFunc` and `QueryChunkedDataHandlerFunc` join `CheckHealthHandlerFunc` as direct adapters to generated services. `WithInstanceCacheCapacity` names the cached-entry limit; draining entries may exceed it. Apps and datasources use `plugin.Run(configure)` by default, with `opts.Run()` for already-built configurations. Instance cleanup stays an explicit `Close` callback; v0's `Dispose()` is not discovered. |
| Migration | Plugins move to v3 from grafana-app-sdk or plugin SDK v0 with `grafana-plugin-sdk migrate --from app-sdk` or `--from v0` in the tools module, not `//go:fix inline`: aliases in those modules would import v3 into every plugin that uses them. See [the migration tool](migrate-tool.md). The guides in `docs/migrating/` describe v3 as it is now; `changes.md` is only for code already on v3. Apps that run their own operator or informers, or use client-go clientsets, stay on grafana-app-sdk. Apps with watchers or reconcilers move only if they can do without them. Canaries: app-examples' `example-todo-app` and `example-appsdktest-app`, and `ryantxu/noaa-datasource`. |
| Before GA | Nothing alerts v0 developers: no deprecation markers on v0, and only prerelease v3 tags (`v3.0.0-alpha.N`). |

### Review follow-up (2026-12-16)

- `plugin.Run` owns the tracing provider it creates and defers its cleanup before
  authentication setup. Serving functions do not shut down a global provider.
  Tracing validates propagation before creating exporters and closes exporters
  when provider construction fails.
- Host clients expose narrow admission, conversion, health and metrics client interfaces,
  alongside route and data clients. They use generated messages without embedding
  generated server interfaces. Only absent optional go-plugin registrations fall
  back to Unimplemented; initialization and type errors are returned.
- A plugin without an admission handler does not register the admission service.
  Host clients allow its admission requests, so an app whose manifest declares
  admission needs no handler that only allows.
- HTTP settings decode known fields into typed values and return errors for wrong
  types. Plugin-specific JSON fields and decrypted values remain available unchanged.
- JSON codecs, including generated resource clients, use `encoding/json/v2`. Objects of kinds are
  always JSON, read and written with `resource.ReadJSON` and `resource.WriteJSON`; kinds have no codecs.
  Other encodings, such as YAML, are the router's job.
  Explicit compatibility options preserve existing wire semantics. `encoding/json`
  remains available for RawMessage, Number and compatibility options, and in tests
  that exercise legacy callers; lint rejects its encoding and decoding functions
  in production code. Proxy declarations retain strict case, duplicate-name and
  unknown-member validation, and preserve large numbers.
- OpenAPI generation rewrites built-in operation versions before inserting kind
  names, so a kind's `V1` suffix is preserved.
- Resource clients reject an item call with no name, a namespaced kind with no
  namespace and a cluster-scoped kind with one, before sending a request. Paths skip
  empty segments, so these calls used to reach the collection or the cluster path.
- `Update` checks against `UpdateOptions.ResourceVersion`, or else the object's own
  resourceVersion, and returns a conflict when the stored object has changed. Only an
  object with neither is written over the stored one. app-sdk always replaced the
  object's version with the stored one.
- Generated route clients encode query parameters with `resourceclient.QueryValues`, which
  uses the parameters' JSON names and leaves out unset optional ones. A route with
  path parameters takes them in `<Route>RequestPath`, and the client fills them through
  `CustomRouteRequestOptions.PathParams`. The route's pattern, not the filled-in path,
  labels the request metrics. Header parameters are set in the request's `Headers`.

### Data service name

The data service stays `DataService` (2026-12-18). Its RPC path,
`/grafana.plugin.v3.DataService/QueryChunkedData`, is part of the wire protocol that Grafana,
grafana-app-sdk v0.67.0 and later, and plugins built on them already use, so v3 does not
rename it. Go handler names do not follow the generated interface:
`Handlers.QueryChunkedData` and `plugin.QueryChunkedDataHandlerFunc` take a
`pluginproto.DataServiceServer`. A rename to `QueryChunkedData` (`8a935d00`) was reverted
for this reason.

## The protobuf types are the API

This is the largest difference between v0 and v3, and every v0 plugin feels it.

v0's `backend` package sits between the wire and the plugin:

- **Hand-written types** (`QueryDataRequest`, `CheckHealthResult`, `PluginContext`, …) mirror the
  pluginv2 messages.
- **Conversions:** every request and response is copied through `convert_from_protobuf.go` and
  `convert_to_protobuf.go`.
- **Handler middleware:** `handler_middleware.go` and the `*_middleware.go` files wrap the handler
  interfaces with logging, tracing, metrics, error source, tenant, chunked, HAR capture and alert
  forwarding.

v3 removes that layer:

- **Generated types:** handlers implement the generated service interfaces, or the
  `RunOpts.Handlers.CheckHealth` handler with the generated request and response.
- **Generated accessors:** requests are read with the generated getters, and responses are built with
  the generated builders (protobuf edition 2024, opaque API).
- **No conversion:** the message that came off the wire reaches the handler, and the handler's response
  is sent as is.
- **Interceptors:** cross-cutting behaviour runs as gRPC interceptors on the server (`internal/serve`
  already has authentication, metrics, panic recovery and tracing), not as wrappers around handler
  interfaces. Each v0 middleware gets an interceptor before GA, or is dropped (phase 3).

Direct setup (2026-12-16):

The entry point is `plugin.Run(configure)`, where `configure` is a plain
`func() (plugin.RunOpts, error)`. `config.Run()` accepts an already-built
configuration. `Run` handles `-version` and `-buildinfo` before construction, then
calls the constructor once. Both entry points own `RunOpts.Close`; `Run` also closes
a partially returned configuration on constructor failure, joining both errors.
Construction precedes tracing setup. `Run` covers both serving gRPC
and executing named runners. Its implementation is in `plugin/run.go`, configuration
is in `plugin/run_opts.go`, and service interfaces remain in `plugin/handlers.go`.

- `plugin.RunOpts.Run` groups route, admission, conversion and data service implementations
  and a health-check handler under `RunOpts.Handlers`. Process configuration, runners and probes
  remain on `RunOpts`. Only configured services are registered; omitted services are absent
  from gRPC discovery and return Unimplemented. Health and metrics remain configured by the SDK for process probes and the default
  Prometheus gatherer, even without a resource health handler.
- There is no provider or application container. `app` retains manifest models; runner lifecycle is owned by `plugin.Run`;
  the `simple` package and app adapters are removed. Admission and conversion handlers decode their
  own generated resource types and return the protobuf responses directly.
- `routes.NewHandler` owns the HTTP-to-CallRoute adapter and its tests. Plugins register
  its result as `RunOpts.Handlers.CallRoute`; the adapter does not depend on `plugin`.
- `plugin.Handlers` and `CheckHealthHandlerFunc` are author-facing types.
  Handler fields, including CheckHealth, use generated protobuf service interfaces directly. The `service` package is
  removed. `internal/grpcplugin.NewPluginSet` accepts generated server interfaces and resolved
  authentication; it does not import `plugin`.
  Server registration, authentication wrappers, process health and metrics live in `internal/grpcplugin`.
  Public `plugin/grpcplugin` exposes host-client interfaces, options, constructors,
  authentication delegation and client registrations. A host that runs an app in its own
  process, as Grafana does for core apps, serves its `plugin.Handlers` with
  `grpcplugin.NewInProcessClient`: an in-memory gRPC server with the same service wrappers,
  access token checks, tracing and panic recovery as a plugin process, without request metrics.
  A host that serves them on its own gRPC server registers them with `grpcplugin.RegisterServices`,
  and verifies tokens with `auth.NewRequestAuthenticator` interceptors or its own. Both host-client constructors support streaming
  `QueryChunkedData`, with token exchange scoped to the settings resource's group and namespace
  (or the plugin ID when no group is supplied). An absent Data service returns Unimplemented.
  The host side of routes is `grpcplugin.NewRouteHTTPHandler`: it forwards an HTTP request to
  a `RouteClient` with the `RouteInfo` the host adds (`WithRouteInfo`), drops credential headers,
  filters the plugin's response headers as Grafana does for plugin resources, and writes errors as
  a Kubernetes Status. Hosts that wrap or stand in for a client embed
  `grpcplugin.UnimplementedClient` or use `grpcplugin.ClientFunc`, which resolves the client, or
  an error, on each call.
  Plugins use `plugin.Run`.
- `RunOpts.Manifest` supplies the plugin ID and owned API groups. Authentication resolves from
  the environment using that identity and those groups. Outgoing token audiences
  from `app.TokenExchangeAudiences` include dependencies and are not used for incoming verification.
  `plugin.Run` resolves authentication once; internal serving consumes those resolved settings.
  Invalid and duplicate groups fail before startup. There is no author-facing authentication-settings field.
  The manifest is required, and may declare no groups. API clients are constructed explicitly with
  `grafanaclient.New(grafanaclient.WithAudiences(audiences...))` when needed. `app.TokenExchangeAudiences` derives
  audiences from a manifest; `resourceclient.NewClientRegistry` constructs resource clients.
  Outbound API setup lives outside `plugin`. `grafanaclient.New` is the sole constructor,
  with shared TLS setup for token exchange and legacy bearer credentials. Background requests
  require a namespace or an explicit `WithAllNamespaces()`; no constructor enables it implicitly.
- Admission handlers implement the generated service directly. The unused `resource.AdmissionRequest`,
  admission controller interfaces, user-info mirrors and mutation response types are removed.
- `plugin/plugintest` calls admission, conversion and route handlers in tests as a host does,
  without a gRPC server. It reuses the server's request checks and namespace handling, with tokens
  unverified; `User` gives a caller for `types.WithAuthInfo`. It replaces each app's fake route stream.
- `auth.AsApp` makes a handler's outgoing calls act as the plugin, in the request's namespace, for
  work the app does on its own behalf. The caller stays in the context. Clients that require a
  caller reject these calls.
- Resource models and lightweight client contracts stay in `resource`. Typed/namespaced clients
  and update helpers live in `resourceclient`. A `ClientRegistry` constructs clients sharing one
  `APIClient`, configuration, metrics and discovery cache. Generated `New…ClientFromRegistry`
  constructors replace `FromGenerator`; the redundant `resource.ClientGenerator` is removed.
- Launch option `WithTargets(...)` or `GF_APP_TARGET` selects what runs.
  `RunOpts.Runnables` declares implementations; target selection belongs to `Run(configure, options...)`
  or `opts.Run(options...)`, not the configuration. `WithTargets` overrides the environment; an
  explicitly empty selection means all. The default, `all`, starts the gRPC
  handlers when `Manifest.Server` is true and every `plugin.Runnable`; `none` starts only gRPC and requires `server: true`. Explicit runner names
  run only those runners, without gRPC or incoming authentication setup. This mode exits when
  all selected runners finish; a runner error cancels the others and is returned. SIGINT and
  SIGTERM cancel and join runners. With gRPC, runner errors are logged without stopping the server.
  A target is a process role (see Launch targets). app-sdk's `plugin.Run` instead always served the API and read
  `GF_APP_TARGET` as the runnables to add; v3 does not follow it, and app-sdk should move to v3's
  meaning (`none` for the API, names for background work).
  A runner must honor context cancellation.
- `Healthy` and `Ready` are process checks for server mode's `/healthz` and `/readyz`. Readiness
  also follows server shutdown. In server mode it additionally checks manifest CAP permissions
  and feeds gRPC health. The first check must complete before readiness succeeds. Each selected `Runnable.HealthCheck` contributes to `/healthz`,
  alongside `Healthy`; failures include the runner target.
  A `CheckHealth` request without a resource runs the same combined liveness check.
  With a resource, it calls the author's `Handlers.CheckHealth` implementation.
- `config.ManageInstances(resource, factory, options...)` provides opt-in adapters
  for `RunOpts.Handlers.QueryChunkedData`, `CallRoute` and `CheckHealth`, scoped to the required group and plural resource name. Other resource types bypass construction and use direct handlers, or return Unimplemented.
  `WithInstanceCacheCapacity` defaults to 128; `WithInstanceTTL` defaults to zero (disabled).
  `WithInstanceIdleTimeout` defaults to zero and measures inactivity after the last request releases. Different RVs or API versions retire the previous entry for the same namespace/group/resource/name in arrival order, even if replacement construction fails. Retired entries drain and cannot return to the cache.
  TTL is measured from successful construction and is not renewed on access. Timers
  retire expired entries even without requests; cleanup still waits for active leases.
  Options reject negative values; later options override earlier ones. Registration
  installs route, data and health adapters together for the `schema.GroupResource`;
  there is no per-service selection. Resource health can initialize the instance and
  share its dependencies with queries and routes. Admission and conversion stay direct.
  Invalid scope, options or duplicate registration return an error without changing the config.
  Custom hosts use the returned handlers and cleanup; the manager is private.
  Parent-less requests and missing instance services fall back
  to the direct handler when configured; factory errors propagate. `RunOpts.Close`
  runs after serving and runners stop, before tracing shutdown, on every exit
  including startup failures. Its error is joined with the run error. Factories return `Instance` with
  data, route and health handlers plus their shared `Close` callback;
  admission and conversion stay direct because they carry no parent settings object.
  LRU keys include namespace, group, API version, resource, name and RV. Factory inputs,
  including decrypted values, must be stable for a key. Failed construction is not
  cached. One canceled waiter does not cancel construction for other waiters; the
  last waiter or manager shutdown cancels it. Eviction removes entries from lookup
  but defers cleanup until all requests, including streams, release them. `Close`
  drains outstanding work and cleanup. Lifecycle metrics use the existing Prometheus dependency; no new modules are added. Details and composition examples are in [Instances](../instances.md).
- All v3 API service boundaries require a nonempty group and version, independently
  of authentication: admission kind, conversion target, route identity and every supplied
  resource parent. Queries require a resource parent. Invalid requests return gRPC
  `InvalidArgument` before invoking handlers. Process-wide metrics and resource-less
  health checks have no API identity and remain exempt.
- Parent identity validation is shared by all managed services, including a required API
  version. Route adapters additionally validate request scope without rewriting parent fields.
- HTTP routes access the original protobuf with `routes.RequestFromContext`; the
  handwritten `resource.RouteRequestInfo` and its context helpers are removed.
  The request is read-only. This keeps parent metadata identical across HTTP and gRPC handlers.
- Manifest and route validation share built-in reservations through `internal/routepolicy`.
  Both reserve `status` and `scale` for kinds.
- Resource client construction uses one internal path for direct and registry clients,
  preserving the registry's shared metrics. `List` delegates to `ListInto` for scope validation.
- Remove unused `Handlers.IsZero`, `resourceclient.ValidateNamespace`, and the deprecated
  `resource.SchemaGroup`/`SimpleSchemaGroup` APIs. `resource.Schema` and `SimpleSchema`
  remain the schema definitions used by kinds and generated code.
- Request namespace propagation is independent of token verification. Local requests
  retain their concrete namespace; unverified identity is preserved without adding
  incoming authorization checks. Outgoing calls still validate the caller's scope.
- Authenticated host clients validate group/version before token exchange, sharing
  the server's validator. Only resource-less health and metrics use the process token audience.
- `grafanaclient.WithTimeout` defaults to 30 seconds; zero disables it and negative
  values are rejected. `Client.CloseIdleConnections` closes its owned API transport's
  idle connections without interrupting active requests.
- `TypedClient.ListAll` owns pagination, including honoring `Continue`, preserving
  options, and rejecting repeated tokens. Generated and namespaced clients delegate
  to it. Generated Create methods rely on TypedClient to set GVK once.
- `backend` is the public error-source API. The former `backend/status` package moves
  to `internal/status`; HTTP helpers share that private implementation. The public
  `backend.InitErrorSource` initializes request error tracking. HTTP APIStatus and
  gRPC status representations remain separate transport contracts.
- The test app uses these options directly, with protobuf admission, conversion and query handlers,
  an HTTP route mux, a settings health check and sample watcher and reconciler runners.

Why:

- Less code and smaller binaries.
- No copies on every call.
- One source of truth: a field added to the `.proto` reaches handlers without SDK changes.
- The same types on both sides of the wire, since Grafana uses them too.
- No hidden layers: a handler sees the message Grafana sent, behind one auth check. See
  [Middleware madness](middleware-madness.md) for what the v0 chains do and the rules for adding an
  interceptor.

The cost is a breaking change for every v0 plugin and for every shared library built on v0's types
(`sqlds`, `grafana-aws-sdk`, …). It touches:

- the handler signatures;
- the request and settings types;
- `backend.HandlerMiddleware` and everything that uses it.

The v0 adapter, the rewrite tool and the migration guide have to cover it.

## Branches and releases

| | Before GA | At GA |
| --- | --- | --- |
| `main` | v0, default branch, tags `v0.N.x` | renamed `v0`; keeps v0 fixes |
| `v3` | v3 prereleases, tags `v3.0.0-alpha.N` | becomes the default branch, tags `v3.x.y` |
| Tools module | tags `tools/v3.0.0-alpha.N` | tags `tools/v3.x.y`, the same numbers as the runtime |

Go resolves versions by tag, so branch names never appear in a plugin's `go.mod`. Before GA, v3
tags get no GitHub Release, so the repository's Releases page lists only v0. The first tags are
`v3.0.0-alpha.1` and `tools/v3.0.0-alpha.1`, at `27ddd57`.

## Phases

### Phase 0: size fixes on v0

Ongoing on `main`, released in v0. Not blocked by and not blocking v3.

### Phase 1: the v3 branch, with app plugins running

Done:

- [x] Create `v3` from `main`, set the module path to `…/v3` and rewrite imports (`fc9e158`).
- [x] Add the `grafana.plugin.v3` protobuf: app-sdk's services plus copies of Diagnostics, Data and Stream
  (`8bb7399`, moved to `proto/plugin/v3` in `3db0bf7`).
- [x] Lay out the modules: `tools/` (with `build` and `e2e/mage`), `magefiles/`, and placeholder
  packages `app`, `plugin`, `resource`, `openapi`, `data/arrow` and `backend/v0adapter` (`3abb8e7`).
- [x] Copy app-sdk's code generation into `tools/codegen` (`40c3083`).
- [x] Merge logging into `…/v3/logging` (`ee1d3c1`).
- [x] Mark the branch as under development in the README.
- [x] Extract pluginv2-free serving (subprocess, server and standalone modes) into `internal/serve`;
  `backend` keeps its names as aliases (`9187673`).
- [x] Move app-sdk's runtime packages, keeping their names: `app`, `plugin`, `resource`, `simple`,
  `operator`, `k8s` (with `cache`), `health`, `metrics` and `resourcebus` (`f23f869`), then `routes` and
  `searchfields` (`109f9f0`). `plugin.Run` serves `grafana.plugin.v3` only. Not moved: `k8s/apiserver`
  and `plugin/httpadapter`.
- [x] Point `tools/codegen` at the moved packages; the tools module no longer requires grafana-app-sdk
  (`109f9f0`). The CUE module path of the kind definitions and the `InlineSecureValue` OpenAPI model
  name keep their app-sdk names, because apps and Grafana read them.
- [x] Pin `tools/go.mod` to a published v3 pseudo-version, so other modules can require `tools/v3`
  (`0224a12`). It now requires `v3.0.0-alpha.1`.
- [x] Port an app: [app-examples#153](https://github.com/grafana/app-examples/pull/153) builds the todo
  app on v3 with no app-sdk and no v0, and ran in Grafana nightly unchanged (13% smaller then).
  At `c657b98` it registers admission and conversion handlers with `plugin.Run`, builds its
  clients with `grafanaclient.New` and `resourceclient.NewClientRegistry`, and is 38% smaller than on
  `main` (26.0 MB against 41.8 MB). Its watchers wait for resource events (`TODO(resourcebus)`).
  #153 now also ports example-appsdktest-app (from #154, now closed). At `b3adef7` the todo app is
  26.3 MB against 41.7 MB on `main`, and example-appsdktest-app 27.9 MB against 42.9 MB. Grafana
  (grafana#140672) and grafana-app-sdk (grafana-app-sdk#1780) pin the same commit. At
  `v3.0.0-alpha.1` the sizes are the same, and #153, grafana#140672 and grafana-app-sdk v0.67.0
  all require the tag.
- [x] Serve health checks and metrics to apps: `HealthService` under the go-plugin key
  `v3-diagnostics` (`33e012e`). `CheckHealth` runs the App's `HealthChecks`, then
  `app.HealthCheckHandler`.
- [x] Move app-sdk's CLI into `tools/cmd/grafana-plugin-sdk`, with `generate` and `version` only
  (`73b05f2`). It regenerates the todo app's code byte for byte.
- [x] Write the v0 adapter for apps: `v0adapter.Wrap` serves v2-style `CallResource` and `CheckHealth`
  handlers over v3 (`42f5a89`). [app-examples#154](https://github.com/grafana/app-examples/pull/154)
  ported example-appsdktest-app with its v2 handlers unchanged, 20% smaller. Removed again
  with `PluginContext` (see the decisions). #154 now moves those handlers to a route and
  `Handlers.CheckHealth`. At `c657b98` it also registers admission, its go-restful routes through
  `routes.NewHandler` and two runners with `plugin.Run`, and is 36% smaller than on `main`
  (27.7 MB against 43.0 MB). Its health check and `resources` calls need Grafana changes
  (grafana#140081).
- [x] Remove pluginv2 and v0 instance management. Deleted:
  - `genproto/pluginv2` and `backend/grpcplugin`;
  - the pluginv2 adapters and `convert_*_protobuf.go`;
  - `backend.Serve`, `Manage`, `ServeOpts`, `ServeServer` and `TestStandaloneServe`, and v2 authentication;
  - `datasource.Manage` and `Serve`, and `backend/app`;
  - `backend/instancemgmt` and `internal/automanagement`;
  - `experimental/datasourcetest`, and `experimental/marketplace` except `licensing`;
  - the middlewares that ran only in the v2 default chain: tenant ID, contextual logger, header
    forwarding and HAR capture (with `backend/harcapture` and `backend/querycapture`).

  `ChunkedDataWriter` now writes `pluginproto.QueryChunkedDataResponse`. Until the next item lands, a
  datasource cannot be served on v3.
- [x] Drop client-go, watch and native Kubernetes (`6092d0f`, `6be08fb`). The root module no longer
  requires `k8s.io/client-go`, `k8s.io/api` or `apiextensions-apiserver`; `tools` used
  apiextensions only in tests, until the CRD removal below.
  - The resource and schemaless clients (in `k8s`, now `resourceclient`) send plain HTTP requests to `/apis` through
    `resourceclient.APIClient`: Get, List, Create, Update (with subresources), Patch, Delete and custom routes.
    Discovery is a GET. The package holds only this client.
  - `grafanaclient.New` returns a `grafanaclient` client with token exchange (or the
    deprecated bearer-token fallback). `app.Config.ClientGenerator` replaces `KubeConfig`, and
    `plugin.WithClientGenerator` replaces `WithKubeConfig`.
  - Removed: `operator` (copy it back from app-sdk if needed), `k8s/cache`, `Watch` with
    `WatchOptions`, `WatchResponse` and `WatchEvent`, webhooks and the admission controllers, CRD
    registration (`resource.Manager`), the negotiator, wrappers, stream errors, the dynamic patcher,
    `k8s/token_exchange.go`, `metrics.Provider` and `Exporter`, and `health.Observer`.
  - `simple` serves admission, conversion and routes; its informers, watchers, reconcilers and
    unmanaged kinds are gone. `Converter` and `RawKind` moved from `k8s` to `simple`.
  - `tools/codegen` no longer generates CRDs or operator and app scaffolding. The `genCRDs` CUE field
    was kept, deprecated and ignored, until the CRD removal below.
  - The todo app builds without client-go, with its watchers left unwired (`TODO(resourcebus)`). A
    stripped linux/amd64 build (`-ldflags '-w -s'`) went from 31.2 MB to 26.9 MB (-13.8%).
- [x] Lay out the SDK's own kinds as Grafana's apps are, and remove CRDs and AppManifest v1alpha1.
  - The CUE moved from `app/` to `kinds/` (CUE module `github.com/grafana/grafana-plugin-sdk-go/v3/kinds`,
    with the codegen settings in `config.cue`), and the generated code from `app/appmanifest`,
    `app/manifestdata` and `app/definitions` to `apis/`. `mage kinds` runs the `tools` CLI on `kinds/`. Its
    output matches the moved files except for import paths and the generated `OpenAPIModelName`s, which
    follow the Go package path (the committed files had kept app-sdk's).
  - Removed: AppManifest v1alpha1 (its CUE, package, conversion and tests, and its entries in
    `manifestdata` and the manifest JSON); the CRD JSON files in `app/definitions`; the AppManifest
    app's permission on `apiextensions.k8s.io/customresourcedefinitions`; `openapi.CRDMap`, `CRDSchema`
    and `ResolveCRDSchema`; `app.ParsedCRDSchemaKindName` and the CRD-shaped input that
    `VersionSchema` accepted (a CRD `openAPIV3Schema`, or a kind's fields without the kind); and from
    codegen, `definitions.genCRDs`, `definitions.manifestVersion` and the `--crdmanifest` migration
    hint. Manifest output is always v1alpha2. `tools` no longer requires `apiextensions-apiserver`.
  - The codegen default `goGenPath` changed from `pkg/generated/` to `pkg/apis/`.
  - Removed the RouteBackend kind (its CUE, generated code and manifest entries). Nothing in v3 used it.
    Grafana's `pkg/router` uses app-sdk's RouteBackend, and needs it from elsewhere when it moves to v3.
  - Nothing in the runtime module imports `openapi` now, so the `openapi-package` depguard rule and
    `TestOpenAPIToolingStaysOutOfRuntime` exempt only `openapi` itself.
  - Grafana's app configs set `genCRDs: false`, which the closed `#DefinitionsConfig` now rejects, and
    Grafana calls `AsCRDOpenAPI3` (app-sdk's `CRDSchema`) to validate dashboard preferences, alert rules
    and custom manifests. Both need changing when Grafana moves to the v3 CLI and module.
- [x] Name every generated Go file `*_gen.go`: `constants.go` is now `constants_gen.go`, and
  `<group>_manifest.go` is now `<group>_manifest_gen.go`. Other generated Go files already had the
  suffix, and non-Go output (manifest JSON or YAML, TypeScript) keeps its names. When an app
  regenerates, `grafana-plugin-sdk generate` deletes the old file next to the new one if the old file's
  leading comment says DO NOT EDIT or its content matches the new file. Otherwise it keeps the old file
  and prints a warning, and the app must delete it to avoid duplicate declarations. The check for a
  manifest written to the base generated path accepts both names.

- [x] Add a test app, `testapp/`: a backend-only app with one kind in two versions that uses
  conversion, validation, mutation, a route on the kind, namespaced and cluster routes, named and
  handler health checks, metrics and a named runnable. Its test calls each over the
  `grafana.plugin.v3` services, and the [dev server](devserver.md) runs it
  (`dev --run ./testapp/pkg`). `mage kinds` regenerates its code. Its query parameter showed that
  codegen wrote a route's `…RequestParamsObject` file without formatting it; it is now gofmt'd like
  the other generated files.
- [x] Serve `DataService` over v3. A plugin answers data queries by implementing
  `pluginproto.DataServiceServer` (`QueryChunkedData` on the generated request and stream).
  `RunOpts.Handlers.QueryChunkedData` registers it as `v3-data` in subprocess and server mode;
  an omitted handler answers `Unimplemented`. Like a health check,
  a data request carries the settings object: a verified token needs its API group or the plugin ID
  as its audience, and its namespace is checked as for routes. Metrics carry no settings, so they need
  the plugin ID. Frames go to the stream with `backend.NewChunkedDataWriter`.
  The test app answers queries in chunks, and the dev server streams them to its UI. Grafana's v3
  client does not dispense `v3-data` yet.

To do:

- [ ] Serve datasources over `grafana.plugin.v3` in both subprocess and server mode, with handlers
  on the generated types (Data and Diagnostics are served). Streams need a v3 service first; the
  copy of pluginv2's Stream service was removed until a plugin needs it. The datasource entry point must not
  link `k8s.io/client-go`: a datasource that calls Grafana's APIs uses `grafanaclient`, and
  the SDK does not expose a Kubernetes watch client to datasources.
- [ ] Switch the create-plugin `generate-kinds.mjs` script to the v3 CLI. Either add it as a `tool` in
  the plugin's `go.mod` (its dependencies join the module graph, not the binary), or drop the `replace`
  in `tools/go.mod` so `go run …@version` works.
- [ ] Grafana calls v3 `CheckHealth` (with the settings as parent) and `CollectMetrics` for plugins that
  serve `v3-diagnostics`. Deferred: Grafana's client is app-sdk's, whose generated code has no
  Diagnostics, and before app-sdk v0.67.0 Grafana could not link both protobuf packages. It follows Grafana's move to the v3 module.
- [ ] Grafana forwards app `resources` calls to `CallRoute` for v3-only plugins:
  [grafana#140081](https://github.com/grafana/grafana/pull/140081) (draft). Its responses get the
  same header handling as v2 resource responses. Manifest v3 routes get it from app-sdk's
  `plugin/httpadapter`: [grafana-app-sdk#1766](https://github.com/grafana/grafana-app-sdk/pull/1766).
- [ ] Clean up the app-sdk lint debt in the moved tests (excluded in `.golangci.toml` for now).
- [ ] Fix the timing-sensitive `app` tests, which sometimes fail when the whole suite runs under load,
  and pass on their own (also seen upstream in app-sdk).
- [ ] Give apps resource events, in place of the watchers and reconcilers that were removed with
  client-go. `simple.AppManagedKind` has no `Watcher` or `Reconciler` until then, and the example
  apps leave theirs commented out with `TODO(resourcebus)`. The `resourcebus` package moved from
  app-sdk was removed because nothing could use it yet (no client delivered its events to an app);
  design the events again when an app needs them.
- [ ] Remove the deprecated `GF_API_ACCESS_BEARER_TOKEN` fallback from `grafanaclient.New` once
  Grafana always sets the token exchange variables.
- [x] Rename `k8s`, which holds only the HTTP resource client, to `resourceclient`.
- [x] One metadata accessor. `resource.Accessor(obj)` returns a `resource.Object`, based on Grafana's
  `GrafanaMetaAccessor`, with `ManagerProperties` and `SourceProperties` from `manager.go`; Grafana's
  `GetSourceProperties` bug (found only when the timestamp failed to parse) is fixed. Typed objects are
  `runtime.Object` in every signature (`resourceclient`, `Codec`, `Schema.ZeroValue`, `ListObject` items,
  `AdmissionRequest`, `TypedClient`, `UpdateObject`). Removed: `StaticMetadata`, `CommonMetadata`,
  `Get`/`SetStaticMetadata`, `Get`/`SetCommonMetadata`, `Copy()`, the generated `GetCreatedBy`,
  `GetUpdatedBy`, `GetUpdateTimestamp` and setters, the `grafana.com/` annotation constants,
  `resource.Store`, `TypedStore`, `SimpleStore` and `SubresourceName`. Added: `IdentifierOf`,
  `FullIdentifierOf`, the `AnnoKey…` constants. createdBy, updatedBy and the update timestamp are
  written to `grafana.app/createdBy`, `grafana.app/updatedBy` and `grafana.app/updatedTimestamp`, and
  read from the old `grafana.com/` keys when the new one is missing. The stores had no users; the
  update timestamp they wrote on Update went to a key Grafana's storage overwrites. A generated kind
  is about 170 lines shorter. Downstream: apps regenerate their kinds, and Grafana's 17 non-test uses of
  `GetStaticMetadata()` (16 `.Identifier()`, 1 `.Name`) become `resource.IdentifierOf(obj)` or
  `GetName()` when they move to v3.
- [ ] Run CI on pushes to `v3`: `ci.yml` already runs on every pull request, but on pushes to `main` only.
- [ ] Move to `k8s.io/apimachinery` v0.38.0 when it is released, and drop json-iterator. v0.37 links
  it into every package that uses `metav1` (`runtime` imports structured-merge-diff v6, whose `value`
  package builds json-iterator pools at init). structured-merge-diff v7 uses `encoding/json/v2`, and
  apimachinery `v0.38.0-rc.1` requires it: with it, json-iterator, `modern-go` and eight
  `go-openapi/swag` modules leave both `go.mod` files, and no package or test links json-iterator.
  Then add a test in `internal/optionaldeps` that keeps it out. Grafana is on v0.37.3 and requires
  structured-merge-diff v6 directly, so it moves to v0.38 when it imports v3.
- [x] Tag `v3.0.0-alpha.1` and `tools/v3.0.0-alpha.1`, both at `27ddd57`. Tags only, with no GitHub
  Release (see Branches and releases).

Done when an app plugin built only against `…/v3`, with code generated by `tools/codegen`, runs in Grafana,
both as a subprocess and in server mode.

### Phase 2: settings kinds

- A namespaced kind with resource `app` and kind `Settings` declares the plugin's
  singleton instance settings. Its `spec` is the configuration itself. OpenAPI
  generation uses Grafana's app-settings contract at `app/instance`, with the
  manifest's group/version and typed `SettingsSpec`, health and resource routes.
  It does not generate ordinary collection, status, search or trash operations.
  Other resource names remain ordinary kinds, including those named `Settings`.
  Settings `resources` paths dispatch through `Handlers.CallRoute`, carrying settings
  as the parent. `proxy` paths are handled by Grafana Router and never forwarded
  to the plugin backend. The CUE operation carries the full `plugin.json` proxy
  configuration in `x-grafana-proxy`; its path and method come from the route.
  Grafana Router evaluates the templates and executes the proxy request.
  Publishing proxy OpenAPI does not register a backend route.
  Grafana adoption of this declaration is a follow-up in `docs/openapi.md`.

- [x] Describe app instance settings with the namespaced `app`/`Settings` kind and
  render its singleton OpenAPI with a typed `spec`.
- A namespaced `datasources`/`DataSource` declaration selects Grafana's named
  datasource settings contract, with typed spec and secure values. It keeps
  datasource-specific endpoints rather than generic storage subresources.
- Datasource CUE kinds (`datasources`/`DataSource`) must explicitly declare `query`.
  `query: {}` defaults to `endpoint: true`; false omits the query subresource from
  served OpenAPI. Other kinds cannot declare `query`. The flag survives JSON and embedded Go manifests as `Query.Endpoint`.
- `health` is optional for ordinary CUE kinds, but must be explicitly declared for
  `app`/`Settings` and `datasources`/`DataSource`. `health: {}` is sufficient.
  `endpoint` defaults to true and is
  preserved in JSON and embedded manifests; explicit false suppresses `/health`
  for ordinary kinds. App and datasource settings always have health endpoints;
  missing health or declaring `health.endpoint: false` for either is an error in
  manifest validation as well as CUE codegen. Other kinds may declare health. `details` is its schema.
  It generates a named Go details type
  and a `HealthCheckDetails` component in `Health.Details`, a `*VersionSchema`
  containing the details schema and its references independently of the resource schema. The OpenAPI
  builder adds `/health` with the standard HealthCheckResult envelope
  and a kind-specific details reference. This applies to any kind; app settings
  retain the singleton path. The protobuf API remains CheckHealthResponse, with
  the generated details serialized into JsonDetails. No parallel response API.
- [ ] Wire these declarations and typed health schemas into Grafana.
- [ ] Decide which properties every `DataSource` settings spec shares, with each plugin's own properties on top.
- [ ] Pass the settings object on requests as a `ResourceObject`, as `CheckHealthRequest`,
  `QueryChunkedDataRequest` and `CallRouteRequest` do.

Done when a v3 request can carry its settings object without a `PluginContext`.

### Phase 3: the v3 contracts

- [x] Delete `PluginContext` and the eight v0 request types that carried it (`QueryDataRequest`,
  `QueryChunkedDataRequest`, `CheckHealthRequest`, `CollectMetricsRequest`, `CallResourceRequest`,
  `SubscribeStreamRequest`, `PublishStreamRequest`, `RunStreamRequest`), with their handler
  interfaces, `backend.User`, `backend/datasource` (`QueryTypeMux`), `backend/resource`
  (`httpadapter`) and `backend/v0adapter`. Handlers take the generated types
  (`pluginproto.DataServiceServer`, `HealthServiceServer`) through the app runtime.
  - Namespace becomes an explicit request field; `OrgID` goes.
  - Plugin ID and version become process-level, known at startup.
  - The user comes from the identity in `context.Context` (`types.AuthInfoFrom`), never from request
    headers. The SDK has no names for identity headers such as `X-Grafana-Id`.
  - Settings, and their API version, come from the phase 2 objects.
- [x] Remove the handler middleware chain (`backend.Handler`, `BaseHandler`, `HandlerMiddleware`
  and the logger and error source middlewares). Nothing in v3 built it. Give logging or error source
  a gRPC interceptor only if v3 needs it. Decide this for each middleware: logging,
  tracing, metrics, error source, chunked and alert forwarding. Tenant ID, contextual logger, header
  forwarding and HAR capture were removed with pluginv2; give each an interceptor if v3 needs it.
- [x] Remove `GrafanaConfig` and `UserAgent`: `backend.GrafanaCfg`, `internal/grafanacfg`,
  `backend/useragent` and the context functions for them. The secure socks proxy reads its client
  configuration from `env`, including the `_VAL` certificate contents; the response limit is
  `GF_DATAPROXY_RESPONSE_LIMIT`; the outbound user agent is `Grafana <plugin>/<version>`. The other
  `GrafanaCfg` values (SQL row limit and connection defaults, concurrent query count, user-facing
  default error, live client queue size) get an environment variable when a ported plugin needs one.
- [x] Make serving multi-tenant first: `plugin.RunOpts.ManageInstances` keys resource-backed state
  by namespace and parent identity, API version and revision.
- [ ] Make `QueryChunkedData` the only query call, and drop unary `QueryData` from the v3 handler interfaces.
- [x] Replace the app container with direct setup. Removed `app.Provider`, `app.Config`, `app.App`,
  `simple.App` and `plugin/appadapter`; `plugin.RunOpts.Run` registers generated handlers directly.
- [x] Make `encoding/json/v2` the only JSON codec and remove json-iterator. `backend`, `data` and the
  `v0alpha1` query types no longer link json-iterator. It is still linked by every package that
  uses `metav1`, through `k8s.io/apimachinery/pkg/runtime` and structured-merge-diff v6, until
  apimachinery v0.38 (see the phase 1 to-do). The output is what `encoding/json` writes. It matches what json-iterator wrote byte for byte (`backend/testdata/jsoniter_*.golden.json`), except:
  - exponents -7 to -9: json-iterator wrote `1e-07`, v3 writes `1e-7`;
  - `\b` and `\f` in strings: json-iterator wrote `\u0008` and `\u000c`;
  - output from calling `MarshalJSON` or `FrameToJSON` directly, as the chunked and stream paths do:
    json-iterator kept the whitespace inside `json.RawMessage` values and left `<`, `>`, `&`,
    U+2028 and invalid UTF-8 unescaped in names and labels. v3 writes there what `json.Marshal`
    writes.

  Measured on an M5 Pro against 141fee3 with json-iterator, `-count=6`:
  - `json.Marshal` of a 400-frame `QueryDataResponse` takes 46% less time and allocates 81% fewer
    bytes. `json.NewEncoder(w).Encode` takes 44% less time than json-iterator's encoder and
    allocates 0.3 MB instead of 39 MB.
  - Decoding it with `UnmarshalJSON` takes 15% more time, with half the bytes and 97% fewer
    allocations. `jsonv2.UnmarshalRead` is as fast as `UnmarshalJSON` and streams.
    `json.NewDecoder(r).Decode` is 85% slower than json-iterator's `ReadVal`, so readers of large
    responses should use `jsonv2.UnmarshalRead`.
  - Frame JSON: marshalling takes 41 to 67% less time; unmarshalling 17 to 41% less, except the
    all-types frame (+10%).
  - A small binary that imports `backend` and `data` went from 20.7 MB to 19.5 MB (13.6 MB to 12.7 MB
    stripped).
- [ ] Ship a rewrite tool in `…/tools/v3` for the mechanical part of migration: import paths, moved
  packages and renamed functions. `//go:fix inline` cannot express removing `PluginContext`, so the tool
  does not rely on it. Designed in [the migration tool](migrate-tool.md). Started: `grafana-plugin-sdk
  migrate --from app-sdk --check`. Moving code already on v3 is not a migration: `grafana-plugin-sdk fix`
  applies the aliases that v3's own package moves keep (see the Renames decision).

Done when a datasource written against `…/v3/backend` uses only generated request and response types,
serves the v3 services, and passes its tests against them.

### Phase 4: arrow package

- [x] Move arrow encoding into `…/v3/data/arrow`. Without that import, v3 plugins send JSON frames
  (`fc8ef2f`).
- [x] Measure binary size with and without it: a test binary was 20.4 MB without arrow and 26.7 MB
  with it. Repeat on a real datasource.
- [x] Move the kin-openapi converters from `app/manifest.go` into `…/v3/openapi`. The manifest data
  model keeps its kube-openapi types (`ManifestVersionOpenAPI`, `ManifestVersionRoutes`) in `app`.
  `app`, `plugin`, `simple` and `resource` no longer link kin-openapi: a test binary importing
  `app` and `plugin` went from 24.4 MB to 22.7 MB.

### Phase 5: GA

- [ ] Port the shared libraries that take v0 types: `sqlds`, `grafana-aws-sdk`, `grafana-azure-sdk-go`
  and any others found while listing them.
- [ ] Publish a migration guide. It covers the rewrite tool, the v0 adapter and the manual changes,
  starting with moving handlers from v0's hand-written types and middleware to the generated types
  and interceptors. Started in `docs/migrating/`: guides for agents porting from v0 and from app-sdk,
  which plan first and report missing pieces as issues. `docs/migrating/changes.md` lists the
  changes that break a plugin moving to a newer v3 commit, starting after `c657b98`.
- [ ] Tag `v3.0.0` and `tools/v3.0.0`.
- [ ] Rename `main` to `v0` and make `v3` the default branch.
- [ ] Switch the create-plugin templates to v3.
- [ ] Archive grafana-app-sdk, once nothing that is still needed lives only there.
- [ ] Remove the deprecated `plugin.RunOpts.RegisterGRPCServices`, once no app-sdk plugin needs `plugin.WithAppFunc`.

## Combine and reduce

v3 holds two SDKs' worth of mechanisms for the same jobs. An audit on 2026-12-10, after pluginv2 was
removed, found these. Each one needs one mechanism before GA. Items marked *(client work)* went with the
removal of client-go, `operator` and webhooks (`6be08fb`).

- [x] **Tracing: three setups.**
  - `plugin.Run` runs `internal/serve.SetupTracer` automatically. It is configured by
    Grafana's `GF_INSTANCE_OTLP_*` variables, with the Jaeger remote sampler and Pyroscope span
    linking (`internal/tracerprovider`).
  - `simple.SetTraceProvider(OpenTelemetryConfig)` is app-sdk's explicit host, port and connection
    type OTLP exporter, over an insecure gRPC connection.
  - Package tracers: `k8s.SetTracer` and `GetTracer` (kept by the client rewrite, whose HTTP client
    starts its spans from them), `backend/tracing.DefaultTracer` with its contextual tracer, and the
    `backend.NewTracingMiddleware(tracer)` argument. `operator.SetTracer` went with `operator`.

  Keep the environment-driven setup that `plugin.Run` runs. Delete `simple.SetTraceProvider` and the
  package setters; packages call `otel.Tracer(name)` on the global provider.

  Done: `simple.SetTraceProvider`, the `resourceclient` tracer setters (formerly `k8s`), and
  `backend/tracing.DefaultTracer` with its contextual tracer are gone, and so is
  `backend.NewTracingMiddleware`: the `otelgrpc` stats handler traces each call.
  `httpclient.TracingMiddleware` (outbound requests) takes its tracer from the global provider.
- [x] **Metrics: two registration models.**
  - plugin-sdk registers on `prometheus.DefaultRegisterer`: the `backend` metrics middleware, the gRPC
    server metrics in `internal/serve`, and `experimental/slo`.
  - app-sdk components returned collectors through `metrics.Provider.PrometheusCollectors()`: runners,
    clients and informers.

  Done *(client work)*: everything registers on the default registry through `metrics.Register`, which
  returns the registered collector when the same one is registered twice. `metrics.Provider`,
  `Exporter` and the `PrometheusCollectors` plumbing are gone, and `CollectMetrics` gathers only the
  default gatherer. `metrics.Config` stays for its namespace option.
- [x] **Tracing and metrics ran twice per call.** Handler middleware and the `internal/serve`
  interceptors (`otelgrpc`, `grpc_prometheus`) both instrumented the same call. Done: the tracing,
  metrics and alert-forwarding middlewares are gone, and the interceptors stay. The tracing
  middleware's span attributes (plugin ID, org, datasource name and UID, user, request status,
  error source) are not recorded by `otelgrpc`; if they are needed, add an interceptor that reads
  them from `auth` and the request. Forwarding the alerting header to outbound requests comes back,
  if datasources need it, as an interceptor that marks the context and an `httpclient` middleware
  that reads it.
- [ ] **Process configuration is read in about a dozen places.** Environment variables were read by:
  - `config` (`GrafanaCfg` with `FeatureToggles`) and `experimental/featuretoggles`;
  - `internal/serve` (modes, admin server, profiling, tracing) and `plugin/env.go`;
  - `auth/env.go`, `backend/proxy/env.go` and the `httpclient` response limit;
  - `logging/plugin.go`, `internal/sdkjson`, `experimental/http_logger` and `internal/standalone`.

  Plugins construct their own dependencies. Make one configuration package that lists every
  variable, read once by `plugin.Run` and passed down. This absorbs the phase 3 item that removes
  `GrafanaConfig`.

  Step one is done: package `env` names every variable and is the only package that reads the
  environment. The per-package constants (`auth.EnvVar*`, `auth.GetEnv`, `plugin.EnvVarTarget`,
  `logging.PluginLogLevelEnv`, the `featureflags` and `backend/proxy` names) are gone, and package
  `config` with them. `GrafanaCfg` was removed in phase 3. `GrafanaCfg.AppURL` and
  `PluginAppClientSecret`, with their `GF_APP_URL` and `GF_PLUGIN_APP_CLIENT_SECRET` fallbacks, are
  removed: Grafana's public URL and a per-instance client secret are not multi-tenant values, so v3
  plugins should not depend on them. Left: read the variables once in `plugin.Run` and pass the
  values down.
- [x] **Token exchange: two implementations.** `backend/auth` (`exchange.go`, `transport.go`, used by
  `grafanaclient`) and `k8s/token_exchange.go`. Done *(client work)*:
  `k8s/token_exchange.go` is gone, and the resource clients exchange tokens through `grafanaclient`.
  `backend/auth` moved to the top-level `auth` package, since it serves apps and datasources alike
  and `backend` is the v0-shaped package.
- [x] **Clients for Grafana's APIs: three.** The client-go-based `k8s` client, `plugin/kubeconfig.go`
  with `clientgenerator.go`, and `grafanaclient`. Done *(client work)*: one transport,
  `resourceclient.APIClient`, which `grafanaclient.Client` implements; the `resourceclient` clients build requests on it,
  and `grafanaclient.New` builds it. `backend/httpclient`, for a datasource's own upstream, stays
  separate.
- [x] **Health: process and resource checks.** `Runnable.HealthCheck` and the optional `Healthy`
  callback contribute to `/healthz`; `Ready` controls `/readyz`. `RunOpts.Handlers.CheckHealth` uses
  the generated types for resource checks. The `health.Check` and `Checker` interfaces are removed,
  along with `backend`'s hand-written types and the `v0adapter` mirrors.
- [ ] **Errors: two vocabularies.**
  - plugin-sdk: `backend.ErrorSource` (plugin or downstream) with `backend.Status`.
  - app-sdk: apimachinery `APIStatus`, implemented by `resourceclient.ServerResponseError`.
    The unused `resource.AdmissionError` and admission-controller contracts are removed.

  The app adapter status mapping was removed with `app.App`. Direct handlers return protobuf status
  results or gRPC errors. Pick one error model on the
  wire, a gRPC status with the error source as a detail, and one set of constructors. Grafana's
  `pkg/apimachinery/errutil` is a candidate. It is AGPL in Grafana, and copying it into v3 under
  Apache-2.0 was approved. It was added in `ac22c9e` and removed again until a ported plugin needs it.

  `error_source` stays a string in `QueryChunkedDataResponse` and `CheckHealthResponse`, not an
  enum. Several layers set it, and the values they use are not known when the protobuf is compiled.
- [x] **Handler contracts: one.** `plugin.RunOpts` registers generated service handlers and a
  health-check function. There is no `app.App` contract or app adapter layer.
- [x] **Settings: one request shape.** `httpsettings` consumes `ResourceObject` directly,
  reading `spec.jsonData` and decrypted secure values. `backend.AppInstanceSettings` and
  `DataSourceInstanceSettings` are removed. Phase 2 still defines the complete kind schemas.
- [x] **Runnables: one lifecycle.** `RunOpts.Runnables` is the single runner list.
  `plugin.Run` selects, starts, cancels and joins it. `MultiRunner`, `SingletonRunner` and
  `DynamicMultiRunner` were removed; no production callers needed their separate lifecycle rules.
- [ ] **Resource clients and stores: seven client types and three stores.**
  - Clients in `resource`: `Client`, `SchemalessClient`, `TypedClient`, `NamespacedClient`,
    `CustomRouteClient`, `ClientGenerator` and `DiscoveryClient`.
  - Stores: `Store`, `SimpleStore` and `TypedStore`.

  Reduce to one generic client and one typed client generated per kind, and drop the stores or keep
  one. The client rewrite *(client work)* removed `Watch` and put every client on `resourceclient.APIClient`.
  Typed and namespaced implementations and `UpdateObject` now live in `resourceclient`.
  `ClientGenerator` is removed. The concrete `ClientRegistry` remains to share transport,
  request metrics and discovery state. Generated clients expose `New…ClientFromRegistry`;
  their lower-level constructors still accept `resource.Client` for substitution in tests.
- [x] **JSON: two codecs.** `json_iter.go` and `json_v2.go` in `backend`, switched by
  `GF_PLUGIN_JSON_V2`, plus `internal/sdkjson`. Done with the phase 3 item that makes
  `encoding/json/v2` the only codec.
- [ ] **Loggers.** `logging` is one package, but `backend.NewLoggerMiddleware` and
  `experimental/http_logger` log on their own paths. Fold the first into a server interceptor. Decide
  whether `http_logger` stays.

Kept on purpose: the manifest model in `app` uses kube-openapi, and `openapi` holds the kin-openapi
converters, so that apps do not link kin-openapi.

## Grafana server

This runs alongside phases 1 to 3, in grafana/grafana.

- [ ] Add a v3 client for the `grafana.plugin.v3` services, as its own type rather than the v0 client with
  options.
- [ ] Add adapters in both directions, so Grafana code can call a v0 plugin through the v3 client and a
  v3 plugin through the v0 client. Grafana features can then move to v3 without waiting for every plugin.
- [ ] Decide the first Grafana version that serves the v3 services, and record it here.

## Maintaining two branches

Until GA, every shared fix and dependency update lands twice.

### Upstream review, 2026-12-16

Reviewed plugin-sdk `main` from the branch's merge base `10ac9229` through
[`f259739e`](https://github.com/grafana/grafana-plugin-sdk-go/commit/f259739eef83f02bb4b4b2cd6dcfb4769ca24acd),
and app-sdk from the imported v0.65.0 (`56969c74`) through
[`c4f1fc44`](https://github.com/grafana/grafana-app-sdk/commit/c4f1fc44052e093945f4c8a62ed78a936a5ecae4).

- Ported plugin-sdk #1891: explicit W3C propagation carries baggage, including in a composite
  propagator. Ported #1909's CI action pin and #1910's OpenTelemetry updates.
- Ported app-sdk #1774 to `openapi.KubeDefinitions`: preserve vendor schema extensions on kinds,
  properties and referenced schemas. Vendor metadata does not close an otherwise open map.
- Ported the remaining route metadata fix from app-sdk #1771: both route adapters preserve the
  resource kind. The data and diagnostics services, shared resource metadata and admission namespace
  checks already exist in v3, with its own request-scoping rules.
- Updated dependencies present in v3 from app-sdk #1764, #1775 and #1777 in both modules, including
  Go 1.27.5, authlib, gRPC, apimachinery and kin-openapi. The x/net v0.65.0 update includes
  plugin-sdk #1915's v0.64.0 update. Dependencies of removed packages stay absent.
- Already covered: plugin-sdk #1912 uses go-jose v4, which v3 already requires; app-sdk #1768's
  admission error status is preserved. App-sdk #1772 fixes client-go status reporting; v3's HTTP
  client records the response status before reading or decoding its body.
- Not applicable: plugin-sdk #1897 exports v0 handler middleware; app-sdk #1766 changes the server's
  HTTP adapter, which was not imported; #1767 and #1769 change the removed operator package.

### Ongoing maintenance

- **Fixes** land on the branch where they were found and are cherry-picked to the other. Add a
  `backport v3` label and a bot, so this does not depend on memory. Cherry-picks get harder as v3 diverges,
  so land them soon after merging.
- **Pull requests** target `main` by default. v3 work targets `v3` by hand until GA.
- **CI** runs on both branches. `check-incompatibility` compares each line against its own previous tag.
- **Renovate** covers both base branches; today it only updates the default branch.

## Open questions

- How long is v0 supported after GA, and for which kinds of fixes?
- Which parts of app-sdk do not move into v3, and where do they go instead? So far `k8s/apiserver` and
  `plugin/httpadapter` are left behind.
- Does the build CLI ship at GA, or only the mage targets? (The codegen CLI is `grafana-plugin-sdk`.)
- Which properties does every `DataSourceSettings` share?

### CAP readiness dependency

The permission check uses `authlib/authz.CheckServicePermissions` so wildcard,
list/get and subresource matching follow Grafana. This adds `go-querystring` as an
indirect dependency. A stripped Linux amd64 blank-import comparison measured
11,833,504 bytes for authn and 12,681,376 bytes for authz; no Kubernetes clients or
OpenAPI tooling are added to the runtime.

### Dev server manifest capabilities (2026-12-18)

The dev server reads `src/plugin.api.json` (or `dev --manifest`) on refresh. It uses the served
OpenAPI contract to list endpoints and offers request presets for plugin gRPC capabilities.
CRUD and other host-managed operations are informational; the dev server does not emulate an
API server or Grafana's proxy. Reading the manifest never derives or overwrites it.

### Partial route setup

`LoadManifest`, `ReadManifest` and legacy derivation accept `WithPartialRoutes`, with a required
callback for structured `ManifestRouteProblem` diagnostics. Only route-local errors are
recoverable; the returned manifest contains accepted routes. Strict loading validates modern
routes too. `openapi.BuildOptions.ReportRouteProblem` independently enables partial host route
publication, including route reference errors. Builds and legacy compatibility checks stay
strict. The devserver uses partial setup and displays skipped routes without test controls.
AppManifest types and conversion APIs remain unchanged.

### Request-path audit fixes (2026-12-18)

PluginManifest loading requires an explicit boolean `spec.server` and rejects unknown
PluginManifest fields, including the versioned API envelopes. Standard metadata/status
and the contents of embedded AppManifest specs remain accepted. These checks remain
fatal with partial route loading; AppManifest types are unchanged.

The HTTP route adapter parses each URL once and emits body chunks of at most 64 KiB,
either automatically when full or on an explicit flush. Each sent message owns its
buffer; it is never reused. Status and headers stay on the first chunk. Resource
clients reject responses over 64 MiB and fetch fresh objects for update conflict retries.
Instance idle timers are reused and callbacks check the current idle deadline under
the manager lock. Authentication passes the extracted token directly to its provider;
expiry, signature and key-refresh checks are unchanged.

### Request boundary checks (2026-12-18)

Route validation checks that a parent belongs to the request's group and that a
nonempty parent namespace matches the request namespace, for direct handlers as
well as managed instances. Legacy app-sdk hosts may omit the parent namespace.
Resource clients reject dot segments in identifiers and custom route paths before
sending, including separators that URL escaping would encode. The devserver accepts
only loopback Host names and applies standard-library cross-origin protection to
browser writes; command-line clients remain supported.

For HTTP-adapted routes carrying API metadata, the parsed URL must match the
request's group, version and namespace. Dot segments and repeated separators are
rejected before HTTP routing. The adapter reuses its parsed URL, so this adds no
second URL parse. Calls directly into the adapter without an API group keep their
plain HTTP URLs.

### Generated API group names

Plugin CUE API maps derive default app names from the group after removing
`.ext.grafana.app` or `.grafana.app` and replacing remaining dots with hyphens.
This keeps app and datasource API outputs separate when they share a first label.

### Plugin manifest JSON output

The generate command emits plugin.api.json, with AppManifest documents
embedded for each group. It keeps generated Go AppManifest helpers but no longer
writes separate AppManifest JSON files. With --plugin-dir and one API it also
writes app-sdk-manifest.json (see Build-time plugin manifest). write-openapi accepts plugin.api.json
with --group to select an API, while retaining standalone AppManifest input.

Full API group names identify rendered manifest files and multi-API Go manifest
filenames. Validate group names as DNS subdomains before constructing paths.
Shared short package names fall back to the full group, using the existing Go
package sanitizer, so a plugin ID and its matching extension group coexist.

When generating multiple API groups, TypeScript files use a full group directory
under tsGenPath so identical kind/version names can coexist. Single-group output
keeps its existing paths. Relative imports within each kind stay unchanged.
