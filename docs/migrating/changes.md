# Changes between v3 versions

For code already on v3 that moves to a newer tag or commit. Porting from grafana-app-sdk or plugin
SDK v0? Skip this page: [the guides](README.md) describe v3 as it is now.

v3 is tagged as alphas, `v3.0.0-alpha.N`. A plugin requires an alpha tag, or a commit of the `v3`
branch for changes not tagged yet. This page lists the changes since `v3.0.0-alpha.4` that break a
plugin built on it: what to change in the plugin's code, and the commit that made the change. The
newest changes are first. When the next alpha is tagged, the list starts again from it.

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
   it no longer writes, writes the complete PluginManifest to `src/plugin.api.json`, and, for a
   plugin with one API, that API's AppManifest to `src/app-sdk-manifest.json`, which Grafana reads
   until it loads `plugin.api.json`.
3. Work through the tables below and change the code for each row. A row marked *fix* is a package
   move that keeps the old path as an alias: `go tool grafana-plugin-sdk fix ./...` moves the code
   once it type-checks.
4. Build, vet and test. Then check that the plugin links neither plugin SDK v0 nor grafana-app-sdk
   (see [the checks every port runs](README.md)).

## Renamed and removed APIs

| Before | Now | Commit |
| --- | --- | --- |
| `apis/app/groupdefinition/v1alpha1` and standalone `ManifestGenerator` | Generate the full document with `Parser.PluginManifestJSON`. Read groups from `manifest.PluginManifest.APIs`. The wire type is `pluginmanifest/v1alpha1.GroupDefinition`. | `c38ba918` |
| `ManifestVersionKindHealth`, `ManifestVersionKindQuery` and other prefixed declarations | Regenerate Go manifests. Use `manifest.Health`, `manifest.Query`, `manifest.SearchField`, `manifest.ResourceEmbed`, `manifest.RoleBindings`, `manifest.OpenAPIComponents` and `manifest.OwnerNamingStrategy`. | `c38ba918` |
| `…/v3/app` | Import `…/v3/manifest` for plugin and API declarations: the `app` package and its aliases are gone. Regenerate Go manifests. Use `plugin.ReadPluginManifest` and `plugin.WritePluginManifest` for versioned JSON. | `c38ba918`, `433e617d` |
| `app.VersionSchema` and `app.VersionSchemaFromMap` | Use `manifest.RawSchema` and `manifest.RawSchemaFromMap` for OpenAPI schemas. | `c38ba918` |
| GroupDefinition `Status.ObservedGeneration`, `Status.Resources` and `StatusApplyStatus` types | Remove uses of these apply status fields. The plugin manifest declares the group and its kinds without tracking controller progress. | `c38ba918` |
| `app.ResolvedKind` and `GroupDefinition.ResolveKinds(v)` | Iterate `group.KindNamesForVersion(v.Name)`. Read `kind := group.Kinds[name]` and `entry := kind.Versions[v.Name]`. The stored subresource helper was removed. Routes expose `route.KindName` and `route.Kind` (`*manifest.KindDefinition`). | `c38ba918` |
| `KindDefinition.Namespaced` and `UserReadable` | Omit `clusterScoped` for namespaced kinds. Use `clusterScoped: {}` for cluster-wide kinds and set `clusterScoped.userReadable` to allow reads. In Go, set `KindDefinition.ClusterScoped` to `&manifest.ClusterScopedKind{UserReadable: true}` for a readable cluster-wide kind. | `bc245172` |
| `VersionedKindDefinition.Capabilities()`, `ManifestVersionKindExtensions` and `GroupDefinition.Embed` | Use `KindDefinition.Capabilities` for `Search`, `Storage`, `Provisioning`, `UI` and `Embed.ReembedVersion`. Call endpoint helpers on that value. Move CUE settings to `kinds.<Kind>.capabilities`. Keep `selectableFields`, `searchFields` and `embed.fields` on each version. Regenerate Go and JSON. | `bc245172` |
| `VersionDefinition.Kinds` and CUE `versions.<version>.kinds` | Put schemas and field mappings in `kinds.<Kind>.versions.<version>` and regenerate JSON and Go manifests. Use `group.Kinds["Widget"].Versions["v1"]` in Go. Keep group versions for serving settings and routes. | `bc245172` |
| `plugin.api.json` and the generated PluginManifest `API` type | Regenerate the manifest. Each `spec.apis` entry contains `group`, `versions` and other group fields directly. The outer PluginManifest selects the format for all entries. | `bc245172` |
| `app.ManifestVersion`, `app.ManifestVersionKind`, `app.ManifestVersionOpenAPI` | Use `manifest.VersionDefinition`, `manifest.VersionedKindDefinition` and `manifest.VersionOpenAPI`, respectively. Regenerate Go manifests. The GroupDefinition v1alpha1 Go types use the same names. | `bc245172` |
| CUE API groups with version keys directly under the group | Move version keys under `versions`, including rewrite aliases. Replace a version’s `preferred: true` with `preferredVersion: "v1"` on the group, using the selected version name. Shared properties can go under `kinds.<Kind>` alongside `versions`. See [CUE authoring](../plugin-manifest.md). | `bc245172` |
| CUE `plugin.conversions` and `codegen.GroupDefinitionProperties.Conversions` | Move each kind’s rules to `plugin.apis.<group>.kinds.<Kind>.hooks.conversions`. In Go, use `GroupDefinitionProperties.Hooks[kind].Conversions`. | `bc245172` |
| `KindDefinition.Admission` and `KindDefinition.Conversions` | Regenerate plugin.api.json and Go manifests. Use `KindDefinition.Hooks` for `Mutation`, `Validation` and `Conversions`. Existing kind operations generate plugin callbacks. See [admission hooks](../specs/router-admission.md) for local rules. | `faa46d00` |
| Multi-version kinds with missing conversion paths | Generation fails for uncovered directions. Declare direct rules, chains or a plugin default. Use `engine: "noop"` to change only the version. | `d35754dd` |
| Version pairs without an exact conversion rule | The converter now follows the shortest declared chain toward the target before using a plugin default or automatic conversion. Declare an exact rule to override a chain. Scripts now work without OpenAPI definitions. Use `conversiontest` to verify field types and round trips. | `d35754dd` |
| `GroupDefinition.Kinds`, `ManifestVersion.Kinds`, `ManifestKind` and `ManifestKindVersion` | Regenerate manifests. Both maps use kind names as keys. Move shared properties to `manifest.KindDefinition`. Pass `routes.Options{Kinds: group.Kinds}` to `routes.Parse`. | `6b2e78b1` |
| Kind `conversion` flag, `ManifestVersionKind.Conversion` and `ManifestKind.Conversion` | Remove the flag and regenerate. For `true`, declare `plugin: apis: "my-app": kinds: Widget: hooks: conversions: default: engine: "plugin"` once per kind. Version pairs use `source` and `target` in CUE and JSON, and `Source` and `Target` in Go. Generated JSON puts shared fields and conversions in `spec.kinds`. In Go, use [KindDefinition.Hooks.Conversions](../specs/router-conversions.md) on `GroupDefinition.Kinds`. | `6b2e78b1` |
| Generated `LocalPluginManifest()` | Regenerate `plugin_manifest_gen.go` and change callers to `manifestdata.PluginManifest()`. The return type remains `manifest.PluginManifest`. | `35aa5919` |
| Installed app settings | Use `plugin.DeriveSettingsFromPluginJSON(reader, paths)` instead of `routes.FillLegacySettingsOperationIDs`. Regenerate clients for proxy routes whose positional parameters now use the names in `plugin.json`. | `c3ea3a43` |
| Settings conversion and schema collisions | Set operation IDs during manifest conversion and remove `BuildOptions.LegacyAppSettings`. Rename custom schemas that would shadow app settings schemas. | `c3ea3a43` |
| Generated resource and proxy IDs from `plugin.json` | Regenerate the manifest and any clients that use operation IDs. IDs now use the subresource, HTTP method and path, such as `resourcesGetPath`. | `c3ea3a43` |
| Custom operations without `operationId` | Set a nonempty `operationId` on each method. OpenAPI builds reject missing IDs or report and skip the method in partial builds. | `c3ea3a43` |

## Behavior changes

| Change | What to do | Commit |
| --- | --- | --- |
| The `plugin.cue` that `grafana-plugin-sdk migrate --from app-sdk` writes turns a kind's app-sdk `validation` and `mutation` into plugin hooks, with upper-case operations, and declares no conversion for a kind's `conversion` flag, so `generate` names each direction that needs a rule. Its notes for converters and admission functions recommend Risor or `noop` rules, which Grafana runs without calling the plugin. | Rerun `migrate` on code not yet ported. Declare a conversion rule for each direction `generate` names (see [Conversions](from-app-sdk.md#conversions)). | Pending |
| `grafana-plugin-sdk migrate --from app-sdk` rewrites a function with the results `(app.App, error)` that returns the app made by `simple.NewApp(simple.AppConfig{…})` to return `plugin.RunOpts`. Validators and mutators become `appadapter.KindAdmission` entries, routes go on a mux served with `routes.NewHandler`, runnables become `appadapter.Runnable` values, and watchers, reconcilers and converters are kept unused with a TODO. It deletes `var _ simple.KindValidator = …` and `KindMutator` assertions, and formats imports as goimports does. | Rerun `migrate` on code not yet ported, then call the function from the configure function passed to `plugin.Run` (see [App wiring](from-app-sdk.md#app-wiring)). | `0f3e07a6` |
| `grafana-plugin-sdk migrate --from app-sdk` builds a client registry where the app made its generator: it replaces `x := plugin.BuildClientGenerator(…)` with `grafanaclient.New` and `resourceclient.NewClientRegistry`, or, when some uses of `x` must stay app-sdk's, adds the registry beside it for the others. | Rerun `migrate` on code not yet ported. Give calls made outside a request a request namespace (see [Resource clients](from-app-sdk.md#resource-clients)). | `da3b7bf1` |
| A backend app's `/resources` and `/resources/{path:*}` from plugin.json conversion are one GET operation each, with `x-grafana-any-method: true`, in place of seven operations. `routes.Parse` serves it for every method, and the published OpenAPI has only GET: the `resourcesPostPath` and other method IDs are gone. A CUE route with the method `"*"` now generates the same declaration, where generation failed before. | Nothing for requests: they reach the plugin as before. Hosts must use a plugin SDK with this `routes.Parse` before serving a `plugin.api.json` that declares `"*"` routes. To pass `generate --plugin-dir` for a backend app, declare `"/resources": "*"` and `"/resources/{path:*}": "*"` on the Settings kind (see [Routes for every method](../plugin-manifest.md#routes-for-every-method)). | `d59cbbd3` |
| `grafana-plugin-sdk dev` traces each request it makes on the plugin. The environment it prints, and sets with `--run`, now includes `GF_INSTANCE_OTLP_ADDRESS` (the dev server, `localhost:7703`), a `const` sampler of 0 and `OTEL_BSP_SCHEDULE_DELAY=100`, so the plugin sends the spans of those requests to the dev server, and `GF_PLUGIN_ADMIN_PPROF=true`, for each request's CPU profile. `devserver.PluginEnv` takes the trace address. | To keep the plugin's own tracing setup under `dev`, pass `--trace-address ""`. | `5d9d0ac2` |
| `grafana-plugin-sdk generate` also deletes the files named `*_manifest_gen.go` with a `DO NOT EDIT` header that it no longer writes, in the directory where it writes `plugin_manifest_gen.go`. One named after the app, as earlier v3 commits wrote it, declared `app.ManifestData`, which is gone, so the package did not build. | Nothing, unless the plugin keeps a generated `*_manifest_gen.go` there that the generator no longer writes: move it out of the manifest's directory. | `ddae33cd` |
| The dev server runs requests as Grafana's HTTP API does: a file in `testdata/requests/http` is an HTTP request on `/apis/…`, and the objects it names are files in `testdata/resources` (`--resources`). `/apis` on the dev server answers as Grafana would. The `health`, `query` and `route` request folders, and `POST /api/query` and `/api/route`, are gone; `POST /api/health` checks the plugin as a whole, with no resource. `admission` and `conversion` files are unchanged. | Save each object a request used as `testdata/resources/<group>/namespaces/<namespace>/<resource>/<name>.json`, with `~<variant>` before `.json` for another version of the same object, and rewrite each request as `{"method", "path", "body"}`. A query's body is Grafana's, `{"from", "to", "queries": [{"refId", …model}]}`. Give a secure value's decrypted value as `"__decrypted"` in the object's `secure` map. | `45c08823` |
| The dev server checks that a saved object's kind matches the requested resource, keeps trailing slashes in route paths, and updates the default revision when a decrypted template is edited. | Match the saved kind to the requested resource. | `d0dda894` |
| Direct launches outside go-plugin write slog text at info level. | Set `GF_PLUGIN_LOG_LEVEL=debug` for debug logs. Use `logging.FormatPlugin` with `logging.InitializerDefaultLogger` if a consumer needs plugin JSON. | `6b319aee` |
| OpenAPI export includes every served version; before, it could skip a preferred version in the middle of the list. | Regenerate the OpenAPI documents. | `c3ea3a43` |
| `grafana-plugin-sdk migrate --from app-sdk` replaces a `meta := obj.GetStaticMetadata()` variable that is only read for its fields with those fields' replacements, renames `Schema.Plural()` to `Resource()`, and moves `resource.AdmissionRequest` and `MutatingResponse` to app-sdk's `plugin/appadapter`. It keeps app-sdk route handlers and admission names that `appadapter` serves on v3 and lists them as *Keep* (see [Routes and admission](from-app-sdk.md#routes-and-admission)). For a backend app, the Settings kind it writes declares the `"*"` resources routes, so `generate --plugin-dir` passes. | Rerun `migrate` on code not yet ported. The `appadapter` names need the app-sdk version that adds them. | `35aa5919`, `d59cbbd3` |
