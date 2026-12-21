# Plugin code generation

Run `grafana-plugin-sdk generate --source kinds --plugin-dir src` for an app.
The [plugin manifest guide](../../docs/plugin-manifest.md) describes the CUE layout. The CLI reads one `plugin` root per CUE package. Each API group and
version gets a Go package under `<goGenPath>/<shortGroup>/<version>`. Kinds in
the same package use distinct names such as `WidgetSpec` and `SettingsSpec`.

[cuekind](cuekind) loads the CUE module, applies [the definitions](cuekind/def.cue)
and resolves each kind across the versions of its API group. Set `operatorState: true`
on a kind to include operator status in every version. The default is off.

The [generators](cuekind/generators.go) select code generators from [jennies](jennies).
The [CLI](../cmd/grafana-plugin-sdk/generate.go) writes their output, including the
`manifestdata` Go package. Use `manifest` for explicit AppManifest import or export.
