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

## Behavior changes

| Change | What to do | Commit |
| --- | --- | --- |
