# Migration check: plugin SDK v0 to v3

**Blocked** (see Blockers). The plugin uses what v3 does not support yet: it can move once v3 does.

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md

In all: 4 uses with a one-to-one replacement, 26 uses to change by hand, and 0 generated packages to regenerate.

## Blockers

- `backend.RunStreamRequest` (v0): No v3 service for streams yet: report the dependency. The plugin can move once v3 serves streams, or without them. Used at pkg/plugin/datasource.go:79.
- `backend.StreamSender` (v0): No v3 service for streams yet: report the dependency. The plugin can move once v3 serves streams, or without them. Used at pkg/plugin/datasource.go:79.

## Imports

| Package | In v3 | Used at |
| --- | --- | --- |
| `github.com/grafana/grafana-plugin-sdk-go/backend/datasource` | `datasource.Manage` becomes `plugin.Run(Configure)`, with `RunOpts.Handlers.QueryChunkedData` and `RunOpts.Handlers.CheckHealth`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:9 |
| `github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt` | Call `opts.ManageInstances(groupResource, factory)` to cache handlers by parent revision. Set optional cache defaults with `opts.InstanceDefaults = plugin.InstanceConfig{...}`. Wire instance cleanup with `Instance.Close`: v3 does not call `Dispose()`, and migrate sets `Close` where a factory returns a value that has it. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:10, pkg/plugin/datasource.go:12 |
| `github.com/grafana/grafana-plugin-sdk-go/backend` | `github.com/grafana/grafana-plugin-sdk-go/v3/backend` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/datasource.go:10 |
| `github.com/grafana/grafana-plugin-sdk-go/backend/httpclient` | `github.com/grafana/grafana-plugin-sdk-go/v3/backend/httpclient` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/datasource.go:11 |
| `github.com/grafana/grafana-plugin-sdk-go/backend/log` | `github.com/grafana/grafana-plugin-sdk-go/v3/logging` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:11 |
| `github.com/grafana/grafana-plugin-sdk-go/data` | `github.com/grafana/grafana-plugin-sdk-go/v3/data` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/datasource.go:13 |

## Names

| Name | In v3 | Used at |
| --- | --- | --- |
| `backend.CheckHealthRequest` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/plugin/datasource.go:71 |
| `backend.CheckHealthResult` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/plugin/datasource.go:71, pkg/plugin/datasource.go:73, pkg/plugin/datasource.go:75 |
| `backend.DataSourceInstanceSettings` (v0) | Removed: settings are a versioned object sent with each request (`GetResource()`). `httpsettings` reads its `jsonData` and decrypted secure values. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:18, pkg/plugin/datasource.go:28, pkg/plugin/datasource.go:46 |
| `backend.DataSourceInstanceSettings.DecryptedSecureJSONData` (v0) | The settings object is the request's resource (`GetResource()`): read what v0 called `JSONData` with `backend.SettingsJSONData`, and the decrypted secure values with `GetDecryptedSecureValues()`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/datasource.go:41 |
| `backend.DataSourceInstanceSettings.HTTPClientOptions` (v0) | Use `httpsettings.Options(obj)` with the settings object: it reads the HTTP settings from an app's Settings `spec` or a data source's `spec.jsonData`, and the decrypted secure values. migrate without --check rewrites the calls on the settings parameter of a factory, or of a function of the plugin that takes the settings. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/datasource.go:33 |
| `backend.DataSourceInstanceSettings.JSONData` (v0) | Read it with `backend.SettingsJSONData(obj)`: an app's settings are the spec of its Settings object, and a data source's the `spec.jsonData` of its DataSource. migrate without --check rewrites the reads on the settings parameter of a factory, or of a function of the plugin that takes the settings. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/datasource.go:47, pkg/plugin/datasource.go:49, pkg/plugin/datasource.go:52, pkg/plugin/datasource.go:53 |
| `backend.HealthStatusError` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/plugin/datasource.go:73 |
| `backend.HealthStatusOk` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/plugin/datasource.go:75 |
| `backend.QueryDataRequest` (v0) | Set `RunOpts.Handlers.QueryChunkedData` to a `pluginproto.DataServiceServer`, or use `plugin.QueryChunkedDataHandlerFunc`. Rewrite unary QueryData to stream chunks. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/datasource.go:61 |
| `backend.SetupPluginEnvironment` (v0) | Remove the call: `plugin.Run` sets up the plugin's environment. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:16 |
| `backend/datasource.Manage` (v0) | Use `plugin.Run(Configure)`, and register the factory for the data source's settings with `opts.ManageInstances`. migrate without --check does this for a call without options, with a factory that is a function or a function literal. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:22 |
| `backend/instancemgmt.Instance` (v0) | Use `plugin.InstanceFactoryFunc`, which takes the settings object and returns a `plugin.Instance` with the handlers and `Close`. migrate without --check rewrites the functions that return `(instancemgmt.Instance, error)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#startup-and-instance-cleanup)) | pkg/main.go:18, pkg/plugin/datasource.go:28 |

## Project files

| File | In v3 | Used at |
| --- | --- | --- |
| Requirements in go.mod | Require `github.com/grafana/grafana-plugin-sdk-go/v3` and `…/tools/v3` at the same version. Once nothing imports these modules, `go mod tidy` drops them; then check that the binary links none of them. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/README.md#4-check-the-result)) | go.mod:5 |
| Plugin kinds | Without `--check`, migrate writes `kinds/example-app/plugin.cue` with the app's `Settings` kind, in the group named by its ID, and the routes plugin.json declares. Describe the settings in its schema, then run `go tool grafana-plugin-sdk generate --source kinds/example-app`, which writes `pkg/apis/example-app/` and `src/plugin.api.json`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#plugin-kinds)) | src/plugin.json:1 |
| Plugin kinds | Without `--check`, migrate writes `kinds/plugin.cue` with the data source's `DataSource` kind, in `example-datasource.datasource.grafana.app`, and the routes plugin.json declares. Describe the settings in its schema, then run `go tool grafana-plugin-sdk generate --source kinds`, which writes `pkg/apis/` and `src/datasource/plugin.api.json`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#plugin-kinds)) | src/datasource/plugin.json:1 |
