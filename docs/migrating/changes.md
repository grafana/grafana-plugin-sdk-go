# Changes between v3 commits

For code already on v3 that moves to a newer tag or commit. Porting from grafana-app-sdk or plugin
SDK v0? Skip this page: [the guides](README.md) describe v3 as it is now.

v3 is tagged as alphas, `v3.0.0-alpha.N`, starting with `v3.0.0-alpha.1` at `27ddd57`. A plugin
requires an alpha tag, or a commit of the `v3` branch for changes not tagged yet. This page lists the
changes that break a plugin built on an earlier tag or commit: what to change in the plugin's code,
and the commit that made the change. The newest changes are first. Every change listed up to
`27ddd57` is in `v3.0.0-alpha.1`, up to `973668d8` in `v3.0.0-alpha.2`, and up to `9b89f5f9` in
`v3.0.0-alpha.3`. The rest are not tagged yet.

The list starts after `c657b98` (16 December 2026). Changes before it are not listed.

## Moving to a newer version

1. Require the runtime and tools modules at the same alpha tag or commit. `go tool
   grafana-plugin-sdk` runs the CLI from the tools module, so generated code matches the library
   only when both match:

   ```sh
   go get github.com/grafana/grafana-plugin-sdk-go/v3@<version> \
     github.com/grafana/grafana-plugin-sdk-go/tools/v3@<version>
   go mod tidy
   ```

2. Regenerate the kind code: `mage generate:kinds`, or `go tool grafana-plugin-sdk generate --source
   kinds --plugin-dir src` for an app without a Magefile. The generator deletes the generated files
   it no longer writes in each kind's directory, such as the old `*_codec_gen.go` files, and writes
   the complete CUE PluginManifest to `src/plugin.api.json` after checking plugin.json compatibility.
   For a plugin with one API it also writes that API's AppManifest to `src/app-sdk-manifest.json`,
   which Grafana reads until it loads `plugin.api.json`.
   Before tools at `da4b72e0`, it did neither: delete those files by hand. Generate code only for the
   kinds the plugin hosts. For an API it only calls, such as Grafana's folders, delete any copied
   kind code and use `resourceclient.NewSchemalessClient` with `resource.UntypedObject` until the
   hosting app publishes a shared client.
3. Work through the tables below for every commit after the tag or commit you required before, and
   change the code for each row not marked *fix*.
4. Move the code off old names: `go tool grafana-plugin-sdk fix ./...`. It rewrites what the rows
   marked *fix* below cover, and runs until every fix is applied. It needs code that type-checks, so
   run it after steps 2 and 3: until then it prints the type errors and changes nothing. Plain `go
   fix -inline ./...` does the same, but in Go 1.27 it leaves a file unchanged when two of its fixes
   overlap, as in `apiclient.NewClientRegistry(api, apiclient.DefaultClientConfig())`.
5. Build, vet and test. Then check that the plugin links neither plugin SDK v0 nor grafana-app-sdk
   (see [the checks every port runs](README.md)).

## Renamed and removed APIs

Rows marked *fix* are package moves that keep the old path as an alias until the second alpha tag
after the change, so the plugin builds unchanged and step 4 moves it. Other rows have no alias:
change the code by hand. Variables, such as `pluginv3.RouteService_ServiceDesc`,
are kept but not moved: replace them by hand.

The aliases of the *fix* rows predating `a00c91d9` were in `v3.0.0-alpha.1` and `v3.0.0-alpha.2`, and are removed
at `a00c91d9`. Code that still uses the old names moves in two steps: require both modules at
`v3.0.0-alpha.2` and run step 4, then require the newer version.

| Before | Now | Commit |
| --- | --- | --- |
| Repeated legacy AppManifest generation | Exports now use stable JSON key ordering, so unchanged declarations produce identical `app-sdk-manifest.json` files. | Pending |
| Legacy manifest conversion with unknown fields or conflicting permissionSet/verbs | Import now reports an error instead of discarding these declarations. Fix them before migration. Rewrite aliases are skipped when defaulting the preferred version, and operation extension numbers retain their JSON type. | Pending |
| Public `appold`, `apis/appmanifest/v1alpha2`, and legacy `app.Permissions`, `ManifestRole`, `ManifestRoleKind` | Use the migration CLI for legacy JSON, or app-sdk `app/pluginmanifest` for public conversion. Native access and roles live on `app.PluginManifest`. | Pending |
| Legacy manifest updates accumulated role kind grants | Updating a group replaces that group’s role grants and removes obsolete bindings. Grants for other groups are preserved. Root external access remains the process-wide union. | `4be82a93` |
| Mixed native kind routes and OpenAPI paths | Both are retained; explicit OpenAPI paths override matching kind paths only. Partial loading reports and omits grants that depend on dropped routes, while retaining grants supported by another version. | `4be82a93` |
| CUE route `name` | Rejected, including when `operationId` is also present. Use `operationId`. | Pending |
| `conversionWebhookProps` / `ConversionWebhookProperties` | Removed from CUE and codegen types. Use kind `conversion` and the plugin gRPC conversion handler. | Pending |
| `DefinitionsConfig.ManifestFileName` | Removed. Use `PluginManifestPath` (`definitions.pluginManifestPath` in CUE). | Pending |
| CUE `DataSource` kinds with custom naming or cluster scope | Generation requires `pluralName: "DataSources"`, `resource: "datasources"`, and `namespaced: true`. Omitted fields use these defaults. `Settings` with resource `app` also requires `namespaced: true`. Both require explicit health; DataSource also requires query. | Pending |
| Plugin display `name` / `PluginManifest.Name` | Rename CUE/JSON `plugin.name` to `plugin.title` and Go `PluginManifest.Name` to `Title`; `Description` is optional and maps from legacy `plugin.json` `info.description`. Regenerate manifests and Go code. | Pending |
| Omitted CUE role bindings | Generation supplies cumulative viewer→reader, editor→reader/editor, admin→reader/editor/admin bindings for declared conventional roles. Explicit bindings (including `{}`) suppress defaults. Regenerate manifests. | Pending |
| `app.ManifestVersionRoutes` and `ManifestVersion.Routes` | Removed. Runtime paths and reusable schemas live in `ManifestVersion.OpenAPI`. CUE retains `routes.namespaced` and `routes.cluster`; generation folds them into OpenAPI. Native JSON rejects version `routes`; legacy AppManifest import normalizes it. | Pending |
| Plugin IDs without a type suffix | IDs must be DNS subdomains ending in `-app` or `-datasource`, in CUE and runtime validation. SDK core generation uses a valid suffixed ID with `codegen.typesOnly: true` and emits no plugin manifest. | Pending |
| GroupDefinition `AppName` / `AppDisplayName` | Removed. Identity and display name belong to PluginManifest; groups use `Group`. Supply `openapi.BuildOptions.PluginID` explicitly. Legacy export fills its names from plugin properties. | Pending |
| Native kind `scope: "Namespaced"` / `"Cluster"` | Use `namespaced: true` / `false`. CUE defaults to true; JSON requires an explicit boolean. Regenerate manifests. Legacy AppManifest conversion preserves its string `scope` format. | Pending |
| GroupDefinition `operator`, `dryRunKinds`, CUE `operatorURL`, and `app.ManifestOperator*` | Removed native operator deployment metadata and generator support. Configure admission and conversion through plugin gRPC handlers. Legacy AppManifest import omits these fields. | Pending |
| SDK `apis/manifestdata` and legacy AppManifest CUE schema | Removed the SDK’s legacy resource registration. Compatibility Go types remain in `apis/appmanifest/v1alpha2`; use `appold` for temporary import/export and your plugin’s generated `LocalPluginManifest()` for its declaration. `mage kinds` generates only native SDK kinds and the test app. | Pending |
| `app.ManifestRole.Routes` | Native roles grant kind permissions. Routes declare `authz` resource/subresource/verb requirements. Legacy AppManifest import rejects populated role route lists; migrate them to matching kind grants. | Pending |
| `app.ManifestRoleBindings.Additional` | Native bindings support only viewer, editor and admin. Legacy AppManifest import rejects populated additional bindings. Additional groups may be supported later once host behavior is defined. | Pending |
| Unqualified role names in CUE `plugin.roles.declare` | Generation prefixes role names and all binding references without `:` with `<pluginID>:`. Qualified names stay unchanged. Remove duplicate short/qualified declarations that resolve to the same role. Regenerate JSON and Go. | Pending |
| API-group `Roles`, `RoleBindings`, `ExtraPermissions`, and plugin-level `Permissions` | Move roles to `PluginManifest.Roles.Declare` and bindings to `.Roles.Bindings` (`plugin.roles.declare` and `.bindings` in CUE). Requested kind grants go in `Access.Kinds` and `Access.Delegated` (`access.kinds` and `.delegated`). Use `app.Role` with group-qualified kind grants, and put IAM grants in `Access.Permissions`. Generation infers unique owned groups; external groups are required. Access is version-independent. Regenerate JSON/Go; `TokenExchangeAudiences` now takes the whole plugin manifest. Legacy AppManifest conversion promotes/projects these grants. | Pending |
| `app.ManifestData`, `app.Manifest`, `app.NewEmbeddedManifest`, generated `LocalManifest()` | Use `app.GroupDefinition` in `app.PluginManifest.APIs`. Load the whole plugin manifest or use generated `LocalPluginManifest()`; per-group wrappers and public helpers are removed. | `803100ad`, `e40b97be` |
| `plugin.Manifest`, `plugin.ManifestRunnable`, `plugin.Permission` | `app.PluginManifest`, `app.Runnable`, `app.Permission`. Regenerate `LocalPluginManifest()`. | `e40b97be` |
| `plugin.LoadManifest`, `plugin.ReadManifest`, `Manifest.ValidatePluginJSON` | `plugin.LoadPluginManifest`, `plugin.ReadPluginManifest`, `plugin.ValidatePluginJSON(manifest, reader)`. | `803100ad`, `e40b97be` |
| PluginManifest APIs were AppManifest documents. | Regenerate PluginManifest and embedded GroupDefinition documents as `app.grafana.app/v1alpha1`. Native loading rejects embedded AppManifests. Use temporary `appold.ImportAppManifests` and `appold.ExportAppManifests` for explicit legacy conversion, and `plugin.WritePluginManifest` for native output. | `e40b97be` |
| `apis/plugins/pluginmanifest/v1alpha1`, `apis/plugins/manifestdata` | Update wire-type imports to `apis/app/pluginmanifest/v1alpha1`. SDK core manifest registration data is removed; use your plugin’s generated manifest data. Group wire types live in `apis/app/groupdefinition/v1alpha1`; nested types are unprefixed (`Spec`, `ManifestVersion`, etc.). Regenerate consumers. No aliases are supplied by this refactor. | `e40b97be` |
| `codegen.AppManifest` and `codegen.AppManifestProperties*` | `codegen.GroupDefinition` and `codegen.GroupDefinitionProperties*`. Move requested permissions to `app.PluginAccess` using `app.KindPermission`. | `e40b97be` |
| TypeScript output from multiple API groups shared kind directories. | Regenerate and update imports to `<tsGenPath>/<full-group>/<kind>/<version>/`. Single-group output paths are unchanged. Remove obsolete generated files from the old locations. | `07991895` |
| Multi-API Go manifest filenames used shortened group names. | Regenerate; filenames now retain the full API group. Remove the old generated manifest files. When short package names collide, package paths use the full group with punctuation replaced by underscores. | `07991895` |
| Separate AppManifest JSON files from `generate` | Use `plugin.api.json`; API documents are embedded in it. Remove old generated AppManifest JSON files; `src/app-sdk-manifest.json` is still written (step 2). For OpenAPI export, pass `plugin.api.json --group <group>`. Replace `definitions.manifestFileName` with `definitions.pluginManifestPath`. | `07991895` |
| Plugin API group names defaulted to their first DNS label. | Defaults retain all labels before `.ext.grafana.app` or `.grafana.app`, joined with hyphens. Regenerate and update imports for multi-label groups. `<pluginID>.datasource.grafana.app` is now an allowed owned group. | `07991895` |
| Generated manifest helpers | Regenerate to add `LocalPluginManifest() plugin.Manifest` (no error return or JSON parsing) alongside `LocalManifest()`. Both accessors now return independent data; multiple APIs use group-qualified `LocalManifest<Group>()` names. CUE versions may declare `rewrite`; aliases emit only `name` and `rewrite`, generate no types, and require an SDK with the additive AppManifest rewrite field. Runtime rewriting remains unsupported. | `07991895` |
| AppManifest CUE roots passed to `generate` | Use `plugin.cue` with a `plugin` root (the new default selector). Each selected root now declares a plugin: `id`, `server`, `apis` and optional runnables. Move API declarations into an `apis` map keyed by group (values can list versions directly) and keep generation settings in `config.cue`. The generator adds the versioned PluginManifest envelope and writes `plugin.api.json` with embedded AppManifest documents. | `07991895` |
| `resourceclient.ParseKubernetesError` | `resourceclient.ParseAPIError`. The old single-name API has no alias. | `07991895` |
| Resource client telemetry named `kubernetes-*` / `*_kubernetes_client_*` | Span names use `resource-*`; metric subsystems use `resource_client`. Update trace filters and metric queries. | `07991895` |
| The aliases of the *fix* rows below: packages `apiclient`, `genproto/pluginv3` and `backend/status`, and `plugin.HealthCheckHandler` | Removed. Run `go tool grafana-plugin-sdk fix ./...` at `v3.0.0-alpha.2` first (see above). `backend/status.IsCancelledError` had no new name: use `errors.Is(err, context.Canceled) \|\| status.Code(err) == codes.Canceled`, with gRPC's `status` and `codes`. | `a00c91d9` |
| HTTP route URLs inconsistent with request metadata | When an API group is supplied, `routes.NewHandler` requires a full `/apis/{group}/{version}` URL with the matching namespace and no dot or repeated-separator segments. Invalid URLs return HTTP 400 before the handler runs. | `7d1e1fbd` |
| Route requests with conflicting parent metadata | Parent group and any nonempty parent namespace must match the route before direct handlers run or clients exchange tokens. Legacy hosts may still omit the parent namespace. | `7d1e1fbd` |
| Resource identifiers and custom route paths containing `.` or `..` segments | Resource clients reject these before sending instead of allowing a server to normalize them to another path. | `7d1e1fbd` |
| Devserver requests from other browser origins or non-loopback Host names | Rejected. Use the local UI or call its loopback address from a command-line client. | `7d1e1fbd` |
| `plugin.api.json` with an omitted/null `spec.server` or unknown PluginManifest fields | Set `spec.server` explicitly to `true` or `false` and correct unknown field names. These structural errors are fatal even with `WithPartialRoutes`. Embedded AppManifest specs retain their existing decoder. | `7d1e1fbd` |
| HTTP route adapter buffering until explicit flush or handler return | `routes.NewHandler` also flushes at 64 KiB. Hosts must concatenate streamed body chunks; only the first carries status and headers. A send failure can now surface during `Write`. | `7d1e1fbd` |
| Resource client responses larger than 64 MiB | Return an explicit size-limit error instead of silently returning truncated custom-route data. | `7d1e1fbd` |
| `resourceclient.UpdateObject` conflict retries | Fetch a fresh object on each retry, preserving concurrent field deletions. Custom `resource.Client` implementations must support repeated `Get` calls. | `7d1e1fbd` |
| Manifest route failures | Loading remains strict by default and now validates modern route declarations. Opt into `plugin.WithPartialRoutes(report)` to load accepted routes with diagnostics. Hosts can set `openapi.BuildOptions.ReportRouteProblem` for partial publication. Structural and runtime configuration errors remain fatal; build preparation stays strict. | `85ec620e` |
| Runnable manifest `name` / `ManifestRunnable.Name` | Use `target` / `ManifestRunnable.Target`, matching each configured `Runnable.Target()` exactly. Missing or undeclared implementations fail startup, including when only a subset is launched. | `85ec620e` |
| `RunOpts.Runners`, `RunOpts.Targets` | Rename the implementation list to `RunOpts.Runnables`. Pass target selection at launch: `plugin.Run(configure, plugin.WithTargets("worker"))` or `opts.Run(plugin.WithTargets("worker"))`. Without an option, `GF_APP_TARGET` still defaults to `all`; `WithTargets()` explicitly selects all. | `85ec620e` |
| Implicit gRPC server and undeclared runners | Set `Manifest.Server` / `spec.server` true when registering handlers. Declare each runner’s target and description in `Manifest.Runnables` / `spec.runnable`; names must match implementations and use 1–15 lowercase letters, digits or hyphens, starting and ending with a letter or digit. `all` and `none` are reserved. A false server flag runs background tasks only. | `85ec620e` |
| `dev` without manifest capabilities | `dev` reads `src/plugin.api.json` for its capabilities panel. Use `--manifest` for another path; missing manifests do not prevent debugging. | `85ec620e` |
| Mage app builds | Before compilation, create missing plugin.api.json or validate the existing file against plugin.json. Existing invalid/incompatible files fail the build. Set Config.AppManifestFiles for additional APIs on initial creation; keep generating app-sdk-manifest.json for older consumers. | `85ec620e` |
| Legacy plugin.json proxy conversion | Literal and parameter routes include trailing-slash aliases. Compatible wildcards and overlaps use `routes.MatchProxyPath` at forwarding time; proxy hosts must adopt it or equivalent legacy matching. Explicit HEAD routes override GET fallback; OPTIONS is published. `DeriveManifestFromPluginJSON(reader)` is the sole temporary legacy conversion helper; append additional AppManifest data manually. Callers must prefer plugin.api.json when available. | `85ec620e` |
| Deprecated routes in embedded AppManifest documents | `LoadManifest`/`ReadManifest` now moves these into OpenAPI paths and clears the deprecated fields. Existing OpenAPI paths win; otherwise existing component schemas win over legacy schemas. | `85ec620e` |
| `RunOpts.PluginID`, `RunOpts.Manifests` | Set `RunOpts.Manifest` to `plugin.Manifest{ID: id, APIs: []app.ManifestData{...}}`, or load `plugin.api.json` with `plugin.LoadManifest`/`plugin.ReadManifest`. ID is required; groups must equal it or end in `.ext.grafana.app`. Duplicate groups fail. There is no build-info fallback. The test app now uses `testapp.ext.grafana.app`. See [Plugin manifests](../plugin-manifest.md). | `85ec620e` |
| `pluginproto.QueryChunkedDataServer`, `QueryChunkedDataClient` and their generated helpers (since `8a935d00`) | `DataServiceServer`, `DataServiceClient` and their helpers again. The RPC path is `/grafana.plugin.v3.DataService/QueryChunkedData` again, as Grafana and grafana-app-sdk call it. `Handlers.QueryChunkedData` and `plugin.QueryChunkedDataHandlerFunc` keep their names. | `709af964` |
| `pluginproto.DataServiceServer`, `DataServiceClient` and their generated helpers | `QueryChunkedDataServer`, `QueryChunkedDataClient` and corresponding helpers. The RPC path is now `/grafana.plugin.v3.QueryChunkedData/QueryChunkedData`; update hosts and plugins together. Message fields and the `v3-data` key are unchanged. | `8a935d00` |
| `plugin.Handlers.QueryData`, `plugin.Instance.QueryData` | `QueryChunkedData`, matching the generated streaming method. `plugin.QueryChunkedDataHandlerFunc` and `plugin.CallRouteHandlerFunc` adapt streaming functions. | `8a935d00` |
| `plugin.WithInstanceCapacity` | `plugin.WithInstanceCacheCapacity`; the cached-entry limit is unchanged. | `8a935d00` |
| `plugin.Config`, `plugin.RunConfig(config)` | `plugin.RunOpts` and `opts.Run()`. `plugin.Run` takes a `func() (plugin.RunOpts, error)`. | `a10303f5` |
| `plugin.ServeOpts`, `plugin.Serve(opts)` (aliases kept since `27ddd57`) | Removed: `plugin.RunOpts` and `opts.Run()` | `a10303f5` |
| `plugin.Config.Manifest` | `RunOpts.Manifest.APIs` | `a10303f5` |
| `plugin.Config.RegisterServices` (deprecated) | `RunOpts.RegisterGRPCServices`, still deprecated | `a10303f5` |
| `Handlers.DataQuery`, `Handlers.Health`, `Handlers.RouteHandler`, and the same fields of `plugin.ResourceRuntime` | `QueryData`, `CheckHealth` and `CallRoute`, plugin SDK v0's handler names without the suffix | `a10303f5` |
| `plugin.HealthCheckFunc` | `plugin.CheckHealthHandlerFunc` | `a10303f5` |
| `plugin.ResourceRuntime`, `ResourceRuntimeFactory`, `ResourceRuntimeOption`, `Config.WithResourceRuntime`, `WithResourceRuntimeCapacity`, `WithResourceRuntimeTTL`, `WithResourceRuntimeIdleTimeout` | `plugin.Instance`, `InstanceFactoryFunc`, `InstanceOption`, `RunOpts.ManageInstances`, `WithInstanceCapacity`, `WithInstanceTTL`, `WithInstanceIdleTimeout`. The metrics `plugins_resource_runtime_*` are now `plugins_instance_*`, and the guide is [Instances](../instances.md). | `a10303f5` |
| `routes.NewRouteHandler` | `routes.NewHandler` | `a10303f5` |
| Generated `GoTypeAssociator`, `NewGoTypeAssociator`, `ManifestGoTypeAssociator` and `ManifestCustomRoute*Associator` | Removed. Regenerate the kinds. Use `LocalManifest()` for registration and generated `Kind()` helpers and route types directly. Grafana Router does not need Go type associations. | `9f806669` |
| `plugin.WithResourceRuntime(direct, resource, factory, options...)` | Initialize `config := plugin.Config{Handlers: direct}`, then call `config.WithResourceRuntime(resource, factory, options...)`. Register each group+resource once. Each registration preserves existing handlers and cleanup; configure custom `Close` first. Errors leave the config unchanged. | `77750903` |
| `plugin.NewInstanceManager`, `InstanceManager`, `ResourceHandlers`, `InstanceFactory`, `InstanceOption`, `WithInstanceCapacity`, `WithInstanceTTL` | `ResourceRuntime` replaces `ResourceHandlers` as the factory result. Call `config.WithResourceRuntime(schema.GroupResource{Group: group, Resource: resource}, factory, options...)` on a `plugin.Config` scoped to the exact API group and plural resource name for routes, data and health together; other resource types use direct handlers. The manager and its adapters are private. Use `ResourceRuntimeFactory`, `ResourceRuntimeOption`, `WithResourceRuntimeCapacity` and `WithResourceRuntimeTTL`. No aliases. See the lifecycle changes below. | `77750903` |
| `resourceclient.ClientConfig.CustomMetadataIsAnyType` (also `apiclient.ClientConfig`) | Removed: kinds have no custom metadata fields. Delete the field from the config. | `221ff10` |
| `GetSubresource(name)` and `SetSubresource(name, value)` on generated kinds and hand-written resource types | Removed. Read or assign fields directly, or use `resource.Accessor(obj)` with `GetStatus()` and `SetStatus(value)`. Regenerate the kinds. | `77750903` |
| `GetSubresources()`, `GetSubresource(name)`, `SetSubresource(name, v)` on `resource.Object` (what `resource.Accessor` returns) | Removed. Use `GetStatus()` and `SetStatus(v)` for the status. For other subresources, use the typed object's fields. | `221ff10` |
| `GetSubresources()` on generated kinds and on `resource.TypedObject`, `TypedSpecObject`, `TypedSpecStatusObject`, `UntypedObject`, `UnstructuredWrapper` and `WrappedObject` | Removed. Read the fields, such as `obj.Status`. Regenerate the kinds. | `221ff10` |
| `resource.Codec`, `resource.KindEncoding` (`KindEncodingJSON`, `KindEncodingYAML`, `KindEncodingUnknown`), `resource.Kind.Codecs`, `Kind.Codec` | Removed: objects are always JSON. `resource.Kind` has only its `Schema`; build one as `resource.Kind{Schema: s}`. Regenerate the kinds: the generated `<Kind>JSONCodec` types are gone, so delete the old `*_codec_gen.go` files. | `221ff10` |
| `resource.JSONCodec`, `resource.NewJSONCodec()`, `resource.PassthroughJSONCodec`, `resource.NewPassthroughJSONCodec()` | `resource.ReadJSON(r, obj)` and `resource.WriteJSON(w, obj)`. `WriteJSON` marshals the object as it is, as `PassthroughJSONCodec` did, and writes secure create values as plaintext; `json.Marshal` still redacts them. | `221ff10` |
| `MarshalJSON()` on `resource.TypedObject`, `UntypedObject` and `WrappedObject` | `MarshalJSONTo(*jsontext.Encoder)`, so that `WriteJSON`'s options reach them. `json.Marshal(obj)` works as before; replace direct calls to `obj.MarshalJSON()` with it. | `221ff10` |
| `kind.Read(r, resource.KindEncodingJSON)`, `kind.Write(obj, w, resource.KindEncodingJSON)` | `obj := kind.ZeroValue()` and `resource.ReadJSON(r, obj)`; `resource.WriteJSON(w, obj)` | `221ff10` |
| `resourceclient.NewSchemalessClientWithCodec`, `apiclient.NewSchemalessClientWithCodec` | `NewSchemalessClient`, which reads and writes with `resource.ReadJSON` and `resource.WriteJSON` | `221ff10` |
| `resource.FullIdentifier.Plural` (JSON `plural`) | `FullIdentifier.Resource` (JSON `resource`), the resource in the API path. Without it, `SchemalessClient` uses the lowercased kind plus "s". | `a3ad5e7` |
| `resource.Schema.Plural()`, `SimpleSchema.Plural()`, `resource.WithPlural` | Removed. Use `Resource()`, and set it with `resource.WithResource("<resource>")`: without it, `Resource()` is the lowercased kind plus "s". Generated schemas always set it. Regenerate the kinds. | `a3ad5e7` |
| `resource.Schema.Scope()`, `resource.SchemaScope`, `resource.NamespacedScope`, `resource.ClusterScope`, `resource.WithScope` | `Namespaced() bool` and `resource.WithNamespaced(bool)`. A `SimpleSchema` is namespaced unless `WithNamespaced(false)` is passed. Regenerate the kinds. | `a3ad5e7` |
| Generated `types.metadata.gen.ts` (`Metadata`, `defaultMetadata`) for each kind version | Not generated. Use the `Metadata` type in `<kind>_object_gen.ts`, which has the Kubernetes metadata fields. Delete the old file and its re-exports after regenerating. | `a3ad5e7` |
| Custom fields in a kind's `metadata` (`metadata: { myField: string }`), their generated `Get<Field>` and `Set<Field>` methods, and the `grafana.com/<field>` annotations they used | Removed. A kind's metadata is `metav1.ObjectMeta`, and CUE rejects other fields. Keep the value in `spec`, or in an annotation under the plugin's own key. Regenerate the kinds. | `a3ad5e7` |
| A `resource.PatchRequest` path `/metadata/<field>` for a field that is not in `metav1.ObjectMeta` (written to a `grafana.com/<field>` annotation) | Returns an error. Patch `/metadata/annotations/<key>`. `/metadata/createdBy`, `/metadata/updatedBy` and `/metadata/updateTimestamp` still go to Grafana's annotations. | `a3ad5e7` |
| `resourceclient.AnnotationPrefix` (`grafana.com/`) | Removed. | `a3ad5e7` |
| The `grafana-app-sdk-resource-version` label that clients added on create and update | Not added. | `a3ad5e7` |
| `/metadata/extraFields/<field>` in a `resource.PatchRequest` (app-sdk's `CommonMetadata.ExtraFields`) | `/metadata/<field>`. A path under `extraFields` now returns an error. | `d822392` |
| Module paths `github.com/grafana/grafana-plugin-sdk-go/v4` and `…/tools/v4` | `github.com/grafana/grafana-plugin-sdk-go/v3` and `…/tools/v3`, the version of the protocol. Rewrite the imports and the `go.mod` requirements. | `fbf2d92` |
| `apiclient`: `NewClientRegistry`, `ClientRegistry`, `APIClient`, `TypedClient`, `DefaultClientConfig` and the rest | `resourceclient`, with the same names. Generated `New…ClientFromRegistry` constructors take a `*resourceclient.ClientRegistry`. *fix* | `b299ac1` |
| `apiclient.ValidateNamespace` | Removed. The clients check names and namespaces themselves (see below). | `3e18191` |
| `live`: `Channel`, `ParseChannel`, the scope constants | Removed, with no replacement. | `b299ac1` |
| `backend/status`: `Source`, `ErrorWithSource` and their helpers | The same names in `backend`: `backend.ErrorSource`, `backend.ErrorSourcePlugin`, `backend.ErrorSourceDownstream`, `backend.ErrorWithSource`, `backend.NewErrorWithSource`, `backend.ErrorSourceFromError`. The context functions are `backend.InitErrorSource`, `WithErrorSource`, `WithDownstreamErrorSource`, `ErrorSourceFromContext` and `ErrorSourceFromHTTPStatus`. `IsCancelledError` has no replacement. *fix* | `f89a6f3` |
| `resource.RouteRequestInfo`, `resource.RouteRequestInfoFrom`, `resource.WithRouteRequestInfo` | `routes.RequestFromContext(ctx)` returns the original `CallRouteRequest`. Read the group, version and namespace from it, and the parent object and its decrypted secure values from `GetResource()`. Treat it as read-only. In tests, call the handler with `plugintest.NewRouteRequest` and `plugintest.CallRoute`. | `3e18191` |
| `resource.SchemaGroup`, `resource.SimpleSchemaGroup`, `resource.NewSimpleSchemaGroup` | A slice of `resource.Kind`. | `3e18191` |
| `plugin.Handlers.IsZero` | Removed. | `3e18191` |
| `plugin.Serve(plugin.ServeOpts{...})` | `plugin.Run(New)`, where `New` is a `func() (plugin.Config, error)`; or `plugin.RunConfig(plugin.Config{...})`. `Config` has the fields `ServeOpts` had, and `Close`, which `Run` calls on every exit. *fix* moves `Serve` to `RunConfig`. | `b29b774` |
| `plugin.HealthCheckHandler` | `pluginproto.HealthServiceServer`, from `genproto/v3/plugin`. `plugin.HealthCheckFunc` still adapts a function. *fix* | `aca4cdf` |
| `genproto/pluginv3` | `genproto/v3/plugin`, Go package name `pluginproto`. The types and the wire package, `grafana.plugin.v3`, are unchanged. A plugin can keep its old alias: `pluginv3 "…/v3/genproto/v3/plugin"`. *fix*, except for variables | `a21910f` |

## Behavior changes

| Change | What to do | Commit |
| --- | --- | --- |
| `grafana-plugin-sdk migrate --from app-sdk` (without `--check`) also changes the CUE sources: kind `scope` to `namespaced`, route `name` to `operationId`, the removed codegen config fields, a missing `goGenPath`, and a new `plugin.cue` beside an app-sdk `manifest` root. It renames `New<X>ClientFromGenerator` to `…FromRegistry` and `resource.WithScope` calls to `WithNamespaced`. CLI errors from CUE now include the file, line and value. | Review the CUE diff with the Go diff. An existing `plugin.cue` is never replaced. | Pending |
| `grafana-plugin-sdk generate` deletes the files named `*_gen.go`, `*_gen.ts` or `*.gen.ts` with a `DO NOT EDIT` header that it no longer writes, in the directories of the kind versions it writes. It prints each file it deletes. | Nothing, unless the plugin keeps a generated file there that the generator no longer writes: move it out of the kind's directory. | `da4b72e0` |
| Resource clients give list items without `apiVersion` or `kind` the list's, with the kind `<Kind>List` less `List`, before parsing them. Kubernetes omits them from the items of typed lists, and `resource.UntypedObject` failed to read such items with "error reading apiVersion: unexpected end of JSON input". | Nothing. Remove workarounds that skipped decoding list items, such as a custom codec. | `90c35fe0` |
| `auth.NewAuthenticatorFromEnv` rejects access tokens without an expiry (`exp`). Keys from `GF_JWKS_URL` are fetched again in the background once they are five minutes old, and are not used once they are ten minutes old, even while fetches fail: a key removed from the set stops working within ten minutes, and if the keys server is down for longer than that, tokens are rejected until a fetch succeeds. The fetch follows redirects only within the URL's origin. | Nothing, for tokens Grafana issues, which have an expiry. Tests that sign their own tokens must set `exp`. Serve the keys from the origin of `GF_JWKS_URL`. | `2d99e73d` |
| Resource runtimes retire the previous entry when a different RV or API version arrives for the same namespace/group/resource/name. Existing requests drain before cleanup, even if replacement construction fails. Late older revisions replace the current entry again. | Keep factory inputs stable for each revision. Use `WithResourceRuntimeIdleTimeout` to close unused entries after the last request finishes; zero disables it. TTL remains a separate maximum age. Lifecycle metrics are exported on the default registry. | `77750903` |
| Server mode readiness requires the CAP policy to cover every configured manifest's extra permissions. `/readyz` and gRPC health stay unready until policy checks and `Config.Ready` pass. | Set `GF_API_ACCESS_CAP_TOKEN` and `GF_API_ACCESS_TOKEN_EXCHANGE_URL` and grant the requested access/delegated permissions. A manifest requesting none needs no CAP. `Config.Ready` is polled with a five-second deadline and must honor cancellation. | `ed5b9a8`, `13aa10e` |
| Every admission, conversion and route call, and every parent object, needs a group and version; queries need a parent. Calls without them fail with `InvalidArgument` before the handler runs, and host clients refuse to send them. | Nothing, for calls from Grafana. Tests that build requests by hand must set the group and version, also on the parent `ResourceObject`. The `plugintest` helpers build complete requests. | `c32df9b` |
| `DiagnosticsService` (`v3-diagnostics`) is split into `HealthService` (`v3-health`) and `MetricsService` (`v3-metrics`). | Nothing in a plugin. A host calls the two services under their new keys; `grpcplugin`'s client treats them as optional. | `aca4cdf` |
| `Update` uses the object's own `resourceVersion` as the precondition when `UpdateOptions.ResourceVersion` is empty, in typed and schemaless clients. | An update from a stale copy now fails with a conflict instead of overwriting newer changes. Read the object again before updating, or clear its `resourceVersion` to write over the stored object. | `73b5d36` |
| Client item calls need a name. A namespaced kind needs a namespace, a cluster-scoped kind takes none, and a namespaced custom route needs a namespace. Each check fails before a request is sent. | Pass the name and namespace the kind needs. | `2196df9` |
| Generated route clients send optional query parameters and encode path parameters, and `Update<Subresource>` sends `DryRun`. Generated `DeepCopyInto` copies route parameters. | Regenerate. | `a33df56`, `9589f17` |
| The SDK registers its command-line flags when `plugin.Run` starts, not when the package is imported. | Nothing, unless the plugin reads the SDK's flags before calling `Run`. | `ece918e` |
