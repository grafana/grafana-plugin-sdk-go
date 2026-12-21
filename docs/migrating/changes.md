# Changes between v3 versions

For code already on v3 that moves to a newer tag or commit. Porting from grafana-app-sdk or plugin
SDK v0? Skip this page: [the guides](README.md) describe v3 as it is now.

v3 is tagged as alphas, `v3.0.0-alpha.N`. A plugin requires an alpha tag, or a commit of the `v3`
branch for changes not tagged yet. This page lists the changes since `v3.0.0-alpha.5` that break a
plugin built on it: what to change in the plugin's code, and the commit that made the change. The
newest changes are first. When the next alpha is tagged, the list starts again from it. For a plugin
on `v3.0.0-alpha.4`, the changes up to `v3.0.0-alpha.5` are on
[this page as tagged](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3.0.0-alpha.5/docs/migrating/changes.md).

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
   kinds --plugin-dir src` for an app without a Magefile. The generator writes the complete PluginManifest
   to `src/plugin.api.json`. For hosts that read AppManifest, also run
   `go tool grafana-plugin-sdk manifest --plugin-dir src --export-app-manifest`.
3. Work through the tables below and change the code for each row. A row marked *fix* is a package
   move that keeps the old path as an alias: `go tool grafana-plugin-sdk fix ./...` moves the code
   once it type-checks.
4. Build, vet and test. Then check that the plugin links neither plugin SDK v0 nor grafana-app-sdk
   (see [the checks every port runs](README.md)).

## Renamed and removed APIs

| Before | Now | Commit |
| --- | --- | --- |
| Generated route constructors that only returned `&T{}` | Regenerate and replace calls such as `NewGetHelloResponse()` with `&GetHelloResponse{}`. Constructors that initialize collections or defaults remain. | `f224d4a6` |
| Generated `<Operation>RequestParamsObject` and implicit response metadata | Regenerate and use `<Operation>RequestParams` directly. Set fields on `<Operation>Response` instead of its embedded `<Operation>Body`. To keep `apiVersion`, `kind` and runtime object methods, set `responseMetadata: typeMeta: true` on the route. Plain Go route types no longer have `OpenAPIModelName`. | `4d8a415c` |
| `GetInto`, `CreateInto`, `UpdateInto`, `PatchInto` and `ListInto` on `resource.Client` and `*resourceclient.Client` | Use `Get`, `Create`, `Update`, `Patch` and `List` without a destination. Use the returned object or list. `UpdateObject` returns the fresh server response. | `4c1b3fe1` |
| Custom routes with Go names that hide client methods or embedded fields | Give the route a distinct `operationId` and regenerate. For example, use `describeWidget` instead of `get` on a kind client. | `67787a4f` |
| `backend.StatusResult` | Use `pluginproto.StatusResult` and `resource.StatusResult(err)` or `resource.StatusError(result)`. Handler failures now carry their source in gRPC status details. An admission handler returning `Unimplemented` reports a failure. Only a missing service defaults to allow. | `8514a82e` |
| `plugin.LoadPluginManifest`, `ReadPluginManifest` and `WritePluginManifest` | Import `manifest/manifestio` and use `manifestio.Load(path)`, `Read(reader)` and `Write(writer, manifest)`. Move load options to `manifestio` and use `Option` and `RouteProblem`. | `8514a82e` |
| `plugin.DeriveManifestFromPluginJSON`, `DeriveSettingsFromPluginJSON` and `ValidatePluginJSON` | Use `manifestio.FromPluginJSON`, `SettingsFromPluginJSON` and `ValidatePluginJSON`. | `8514a82e` |
| Dev server conversion tester always called the plugin | Declared conversions use the same rules and chains as saved objects. The tester calls the plugin directly when the kind has no conversion rules. | `a6690e19` |
| `resource.Schema`, `SimpleSchema`, `NewSimpleSchema`, schema options and generated `WidgetSchema()` | Regenerate kinds. Use `WidgetKind()` or construct `resource.Kind` with explicit `Group`, `Version`, `Kind`, `Resource`, `NewObject` and `NewList`. OpenAPI schemas remain in `group.Kinds["Widget"].Versions["v1"].Schema`. | `e2bbd142` |
| `kind.Group()`, `Version()`, `Kind()`, `Resource()`, `SelectableFields()`, `Namespaced()`, `ZeroValue()` and `ZeroListValue()` | Read the fields directly. Use `!kind.ClusterScoped`, `kind.NewObject()` and `kind.NewList()`. | `e2bbd142` |
| `resource.TypedObject`, `WrappedObject` and `UnstructuredWrapper` | Use a generated type, `TypedSpecObject` or `TypedSpecStatusObject`. Pass native objects directly to `resource.Accessor`. | `e2bbd142` |
| `jennies.SchemaGenerator`, `templates.WriteSchema`, `SchemaMetadata` and `SchemaMetadataSelectableField` | Use `KindGenerator`, `WriteKind`, `KindMetadata` and `KindSelectableField`. Set `ClusterScoped` to the inverse of `Namespaced`. | `e2bbd142` |
| `resource.WireFormat` and its constants | Use `resource.ReadJSON` and `resource.WriteJSON`. | `e2bbd142` |
| `routes.Parse(version, routes.Options{Kinds: group.Kinds})` | Pass `routes.Parse(group, version.Name, routes.Options{})` to include the group's kind routes. | `2bb08c2c` |
| `Route.VersionPath()` and `Route.Path` | Use `route.Declared` for the version-relative path with a leading slash. Use `route.RequestPath()` for the pattern relative to the namespace or object. | `2bb08c2c` |
| Route parent namespace | Omit the field to inherit the request namespace. An explicitly empty namespace is valid only for cluster routes. | `2bb08c2c` |
| Dev server `CallRouteRequest.Path` | Declared routes receive the pattern. Read `GetUrl()` for the concrete path and query. | tools pin for `2bb08c2c` |
| `templates.ManifestGoFileMetadata.OpenAPIVersions` | Remove the field. Generated Go uses the same JSON encoding for all kind routes. | `ff139d04` |
| Kind routes copied into `VersionDefinition.OpenAPI.Paths` | Regenerate Go manifests and `plugin.api.json` together. Keep object routes only on `VersionedKindDefinition.Routes`. Use `version.ResolvedPaths(group.Kinds)` for the combined paths. Duplicate owners and duplicate imported operations fail validation. | `ff139d04` |
| `apis/app/v1alpha1` custom JSON decoders and `KindDefinitionFields` | Use `plugin.ReadPluginManifest` for strict validation. Direct JSON decoding now follows the caller’s options. Use `json.RejectUnknownMembers(true)` for individual types. Discovery embeds `PluginManifestKindDefinition` directly. | `ff139d04` |
| `apis/app/kinddefinition/v1alpha1` | Import `apis/app/v1alpha1` and use `NewKindDefinition`, `KindDefinitionSpec` and `PluginManifestKindDefinition` in place of `New`, `Spec` and `Fields`. | `c23a201e` |
| `apis/app/pluginmanifest/v1alpha1` | Move to `apis/app/v1alpha1`. Generated names include the kind prefix, such as `PluginManifestSpec` and `PluginManifestGroupDefinition`. | `c23a201e` |
| `codegen.Generator` and parser wrappers | Use `cuekind.Parser.ParsePlugin` or `ParseTypes` and pass the returned groups to the generator’s `Generate` method. | `c23a201e` |
| `codegen.SimpleManifest`, `SimpleVersion` and the group and version property wrappers | Generators take `*codegen.GroupDefinition` and `*codegen.Version`. Read fields directly, including `group.Versions["v1"].Kinds` and `version.Routes`. Use `group.SortedVersions()` for ordered iteration. | `c23a201e` |
| `pluginmanifest/v1alpha1.PluginManifestClient` and its constructors | Load configuration with `plugin.LoadPluginManifest` or use the generated `manifestdata.PluginManifest()`. The SDK generates types only for its own manifest. | `3e00ac45` |
| `codegen.Kind`, `KindVersion`, `KindProperties`, `AnyKind` and `SimpleManifest.Kinds` | Read `VersionedKind` entries from each group version. Use `CustomRoute.OperationID` and `CustomRouteRequest.Parameters` for routes. | `3e00ac45` |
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

## Behavior changes

| Change | What to do | Commit |
| --- | --- | --- |
| Generation reads one `plugin` root and produces one Go package per group and version. | Remove `config.kinds`, `config.manifestSelectors` and `config.codegen.enableK8sPostProcessing`. Regenerate, update imports and use kind-prefixed names. See the [migration guide](from-app-sdk.md#kinds-and-code-generation). | `c23a201e` |
| App builds require `plugin.api.json`. | Generate it before building. Replace `build.Config.AppManifestFiles` with explicit `manifest --app-manifest <file>` imports. Pass `plugin.api.json` to `write-openapi` and select a group with `--group`. | `3e00ac45` |
| Codegen uses one kind and route model. | Remove `definitions.encoding`. Use `request.parameters` with `in: "query"` and `operationId`. Import generated manifests from `manifestdata`. | `3e00ac45` |
| Operator state generation is opt-in per kind. | Remove `config.codegen.enableOperatorStatusGeneration` and set `operatorState: true` on each kind that needs the [generated fields](from-app-sdk.md#operator-state). Use `cuekind.NewParser(source)` in Go. | `3e00ac45` |
| TypeScript resource generation now defaults to disabled. | Set `config.codegen.tsEnabled: true` to generate resource types. RTK clients are enabled separately with `config.codegen.rtkGenPath`. | `7a98ecf1` |
| The `plugin.cue` that `grafana-plugin-sdk migrate --from app-sdk` writes turns a kind's app-sdk `validation` and `mutation` into plugin hooks, with upper-case operations, and declares no conversion for a kind's `conversion` flag, so `generate` names each direction that needs a rule. Its notes for converters and admission functions recommend Risor or `noop` rules, which Grafana runs without calling the plugin. | Rerun `migrate` on code not yet ported. Declare a conversion rule for each direction `generate` names (see [Conversions](from-app-sdk.md#conversions)). | `c5fe87d4` |
