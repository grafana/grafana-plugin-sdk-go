# Changes between v3 versions

For code already on v3 that moves to a newer tag or commit. Porting from grafana-app-sdk or plugin
SDK v0? Skip this page: [the guides](README.md) describe v3 as it is now.

v3 is tagged as alphas, `v3.0.0-alpha.N`. A plugin requires an alpha tag, or a commit of the `v3`
branch for changes not tagged yet. This page lists the changes since `v3.0.0-alpha.6` that break a
plugin built on it: what to change in the plugin's code, and the commit that made the change. The
newest changes are first. When the next alpha is tagged, the list starts again from it. For a plugin
on `v3.0.0-alpha.5`, the changes up to `v3.0.0-alpha.6` are on
[this page as tagged](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3.0.0-alpha.6/docs/migrating/changes.md),
which links to the pages for earlier alphas.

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
| `apis/app/v1alpha1`: `PluginManifest`, `KindDefinition`, `NewKindDefinition`, `APIGroup`, `GroupVersion` and the rest | `apis/apps/v1alpha1`, with the same names. *fix* | [#2016](https://github.com/grafana/grafana-plugin-sdk-go/pull/2016) |
| `manifest.KindDefinition.Plural`, CUE `pluralName`, `codegen.VersionedKind.PluralName` and `PluralMachineName` | Use `Resource` for paths. Keep any explicit `resource` or set it to the lowercased old plural if it differs from the lowercase kind plus `s`. Move display text to `capabilities.ui.labelPlural`. Remove the old fields and regenerate Go and JSON. Adapters exporting a legacy AppManifest should use `Resource` for both names. | [#2013](https://github.com/grafana/grafana-plugin-sdk-go/pull/2013) |
| `authz.subresource`, `codegen.CustomRouteAuthz.Subresource`, `manifest.OpenAPIExtensionAuthzSubresource`, `routes.ExtensionAuthzSubresource` | Remove these declarations and regenerate. Declared checks use only the resource and verb. A role grant of `Kind/<subresource>` that only a declared subresource matched fails validation: grant the kind's verbs instead, such as `{kind: "Widget", verbs: ["get"]}`. | [#2012](https://github.com/grafana/grafana-plugin-sdk-go/pull/2012) |
| `v1alpha1.PluginManifestVersionedKindDefinition.Schemas` of type `PluginManifestRawSchema` | `*PluginManifestRawSchema`, nil when the version has no schemas | [#2006](https://github.com/grafana/grafana-plugin-sdk-go/pull/2006) |

## Behavior changes

| Change | What to do | Commit |
| --- | --- | --- |
| Query and health use declaration presence. `Health.Details` is a `RawSchema` map. | Remove `endpoint: true`, keeping the enclosing object. Omit disabled declarations. Settings and DataSource still require health. Pass details by value and regenerate the manifest. | [#2034](https://github.com/grafana/grafana-plugin-sdk-go/pull/2034) |
| Data source `/query` now describes each query and the frames and errors in `results`. | Regenerate clients. Send at least one query and read results by `refId`. Plugin fields still belong on each query. | [#2034](https://github.com/grafana/grafana-plugin-sdk-go/pull/2034) |
| Generated DataSource versions included `schemas.DataSource` and `schemas.spec` | Update manifest readers before regenerating. Read plugin configuration from `schemas.DataSourceJsonData` (omitted for an unconstrained object) and use `openapi.Build` for the full object. The SDK still reads the earlier format. | [#2032](https://github.com/grafana/grafana-plugin-sdk-go/pull/2032) |
| `manifest.ValidatePluginID`, and so `manifestio.Read` and `generate`, take the names Grafana stores: an app's ID is a DNS label of at most 63 characters, with no dots, as its settings group; a group with kinds is at most 128 characters; a kind's `resource` has 3 to 40 characters and starts with a letter. | Nothing for names Grafana could already serve. Rename an app whose ID has dots or more than 63 characters, a kind whose resource has fewer than 3 or more than 40 characters or starts with a digit, and a group with kinds over 128 characters. | [#2029](https://github.com/grafana/grafana-plugin-sdk-go/pull/2029) |
| `generate` accepts any API group that is a DNS subdomain of at most 253 characters. It no longer limits a kind and its group together to 65 characters, a limit that came from CRDs, so a data source ID can be longer than 31 characters. A data source's ID is now at most 63 characters: `manifest.ValidatePluginID`, and so `manifestio.Read` and `generate`, reject a longer one. | Nothing, unless a data source's ID is longer than 63 characters, which Grafana cannot store: it tells data sources apart by a label whose value is the ID. | [#2027](https://github.com/grafana/grafana-plugin-sdk-go/pull/2027) |
| PluginManifest readers accept both `app.grafana.app/v1alpha1` and `apps.grafana.app/v1alpha1` and ignore optional `plural`. PluginManifest and discovery output temporarily include `plural` with the first letter of `resource` capitalized. | Keep using `resource` for paths. Update readers that reject `plural` before regenerating manifests. | [#2026](https://github.com/grafana/grafana-plugin-sdk-go/pull/2026) |
| `httpsettings.Options`, `ProxyOptions` and `ProxyClient` read an app's settings from the `spec` of its Settings, where Grafana keeps them, not from `spec.jsonData`. Data sources still use `spec.jsonData`. | Nothing for settings that Grafana stores. A test that builds an app's settings object with HTTP settings under `spec.jsonData` moves them into `spec`. | [#2019](https://github.com/grafana/grafana-plugin-sdk-go/pull/2019) |
| PluginManifest and KindDefinition moved to the `apps.grafana.app` API group, which AppManifest uses: `plugin.api.json` and discovery responses have `apiVersion: apps.grafana.app/v1alpha1`. | Regenerate the kind code to rewrite `plugin.api.json`. Update hosts and tests that write or compare the old `apiVersion`. | [#2016](https://github.com/grafana/grafana-plugin-sdk-go/pull/2016) |
| A kind version may leave out `schemas`. It then has `manifest.DefaultSchema`: the standard metadata and a required spec that holds any JSON object. The OpenAPI document shows that, not `Unstructured`. The generator and `manifestio.Write` leave out a schema that matches it, the AppManifest export writes it, and a kind with no spec gets a `map[string]any` spec type. A declared kind schema must be an object with a `spec` property: `manifestio.Read` and `Validate` reject others. | Add a `spec` property to a kind schema without one, or remove the schema. To read a version's schema, call `SchemaOrDefault(kind)` instead of reading `Schema`, which is nil for the default. Regenerate the kind code. | [#2006](https://github.com/grafana/grafana-plugin-sdk-go/pull/2006) |
