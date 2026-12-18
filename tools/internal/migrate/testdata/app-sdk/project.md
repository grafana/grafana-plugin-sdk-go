# Migration check: grafana-app-sdk to v3

**Ready to port.**

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md

In all: 3 uses with a one-to-one replacement, 11 uses to change by hand, and 2 generated packages to regenerate.

## Modules to replace

These modules import grafana-app-sdk or plugin SDK v0, and only the plugin imports them, so the plugin can do without them.

- `github.com/grafana/grafana/apps/folder@v0.0.0`: It holds the kinds of Grafana's folder app. A plugin generates code only for the kinds it hosts: until the folder app publishes a shared v3 client, call its APIs with `resourceclient.NewSchemalessClient` and `resource.UntypedObject`, and drop the module. Used at pkg/main.go:9.

## Imports

| Package | In v3 | Used at |
| --- | --- | --- |
| `github.com/grafana/grafana-plugin-sdk-go/backend` | v3's `backend` keeps the data responses and error sources, but has no `PluginContext`, settings types or v2 handlers. The names below say where each use goes. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:7 |
| `github.com/grafana/grafana-plugin-sdk-go/backend/auth` | The environment variable names and `GetEnv` are in `env`; the rest is in `auth`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:8 |
| `github.com/grafana/grafana-plugin-sdk-go/build` | `github.com/grafana/grafana-plugin-sdk-go/tools/v3/build` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | Magefile.go:7 |

## Names

| Name | In v3 | Used at |
| --- | --- | --- |
| `backend.CheckHealthResult` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/main.go:16 |
| `backend.HealthStatusOk` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/main.go:16 |
| `backend/auth.EnvVarAPIAccessRouterURL` (v0) | `github.com/grafana/grafana-plugin-sdk-go/v3/env.APIAccessRouterURL` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:17 |
| `backend/auth.GetEnv` (v0) | `github.com/grafana/grafana-plugin-sdk-go/v3/env.Get` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:17 |

## Project files

| File | In v3 | Used at |
| --- | --- | --- |
| Requirements in go.mod | Require `github.com/grafana/grafana-plugin-sdk-go/v3` and `…/tools/v3` at the same version. Once nothing imports these modules, `go mod tidy` drops them; then check that the binary links none of them. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/README.md#4-check-the-result)) | go.mod:6, go.mod:7 |
| `manifestVersion` in the codegen config | Remove it: v3's codegen config is closed, so the field is an error. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:5 |
| `genCRDs` in the codegen config | Remove it: v3's codegen config is closed, so the field is an error. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:7 |
| The kinds script in package.json | It runs the grafana-app-sdk CLI, which writes app-sdk imports. Run `go tool grafana-plugin-sdk generate --source kinds` instead. Use plugin.cue with a plugin root: move the API declarations into an apis map keyed by group, add id and server, and keep generation settings in config.cue. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | package.json:5 |
| `goGenPath` in the codegen config | Not set: v3 writes Go code to `pkg/apis/` by default, where grafana-app-sdk wrote to `pkg/generated/`. Set `goGenPath: "pkg/generated/"` to keep the layout. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:9 |

## Generated code

Regenerate these packages with `go tool grafana-plugin-sdk generate --source kinds`, after the codegen config changes above. Their uses of the source SDK are not listed.

- pkg/generated/widget/v1

These packages are generated from kinds the plugin does not define: they are outside the codegen config's `goGenPath`. A plugin generates code only for the kinds it hosts: delete them, and until the hosting app publishes a shared client, call those APIs with `resourceclient.NewSchemalessClient` and `resource.UntypedObject`. Their uses of the source SDK are not listed.

- pkg/other/v1

Delete these files after regenerating: v3 codegen does not write them. It writes `constants_gen.go` and `<app>_manifest_gen.go` in place of `constants.go` and `<app>_manifest.go`, and no codecs or `types.metadata.gen.ts`.

- pkg/generated/widget/v1/constants.go
- pkg/generated/widget/v1/widget_codec_gen.go
- src/generated/widget/v1/types.metadata.gen.ts
