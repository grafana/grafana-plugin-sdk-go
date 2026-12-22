# Migration check: plugin SDK v0 to v3

**Ready to port.**

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md

In all: 9 uses with a one-to-one replacement, 26 uses to change by hand, and 0 generated packages to regenerate.

## Imports

| Package | In v3 | Used at |
| --- | --- | --- |
| `github.com/grafana/grafana-plugin-sdk-go/backend/app` | `app.Manage` becomes `plugin.Run(Configure)`, and the v2 handlers become routes and a health check. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/main.go:7 |
| `github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt` | Call `opts.ManageInstances(groupResource, factory)` to cache handlers by parent revision. Set optional cache defaults with `opts.InstanceDefaults = plugin.InstanceConfig{...}`. Wire instance cleanup explicitly with `Instance.Close`; a handler's `Dispose()` is not discovered. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/app.go:10 |
| `github.com/grafana/grafana-plugin-sdk-go/backend/resource/httpadapter` | Serve the `http.Handler` as a route with `routes.NewHandler`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/plugin/app.go:12 |
| `github.com/grafana/grafana-plugin-sdk-go/backend` | `github.com/grafana/grafana-plugin-sdk-go/v3/backend` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/app.go:9, pkg/plugin/app_test.go:7, pkg/plugin/routes.go:7 |
| `github.com/grafana/grafana-plugin-sdk-go/backend/log` | `github.com/grafana/grafana-plugin-sdk-go/v3/logging` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:8, pkg/plugin/app.go:11, pkg/plugin/app_test.go:8, pkg/plugin/routes.go:8 |

## Names

| Name | In v3 | Used at |
| --- | --- | --- |
| `backend.AppInstanceSettings` (v0) | Removed: settings are a versioned object sent with each request (`GetResource()`). `httpsettings` reads its `jsonData` and decrypted secure values. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/app.go:29, pkg/plugin/app.go:33, pkg/plugin/app_test.go:23 |
| `backend.AppInstanceSettings.DecryptedSecureJSONData` (v0) | The settings object is the request's resource (`GetResource()`): `spec.jsonData`, with the decrypted secure values in `decrypted_secure_values` on route calls. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/app.go:38 |
| `backend.AppInstanceSettings.JSONData` (v0) | The settings object is the request's resource (`GetResource()`): `spec.jsonData`, with the decrypted secure values in `decrypted_secure_values` on route calls. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/app.go:35, pkg/plugin/app_test.go:23 |
| `backend.CallResourceHandler` (v0) | Serve it as a route: set `RunOpts.Handlers.CallRoute`, often with `routes.NewHandler(http.Handler)`, or use `plugin.CallRouteHandlerFunc` with the generated streaming signature. To describe the routes in plugin.api.json, declare them in CUE, where `config.codegen.goServerEnabled` generates typed handlers for them, or build them as go-restful services and name their package in the version's `goRestful`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/plugin/app.go:21 |
| `backend.CheckHealthRequest` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/plugin/app.go:52, pkg/plugin/app_test.go:27 |
| `backend.CheckHealthResult` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/plugin/app.go:52, pkg/plugin/app.go:54, pkg/plugin/app.go:56 |
| `backend.HealthStatusError` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/plugin/app.go:54 |
| `backend.HealthStatusOk` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/plugin/app.go:56, pkg/plugin/app_test.go:28 |
| `backend.PluginConfigFromContext` (v0) | Removed: the request carries the namespace and the settings object. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/routes.go:13 |
| `backend.PluginContext.OrgID` (v0) | Removed: the request's namespace names the tenant. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/routes.go:20 |
| `backend.PluginContext.User` (v0) | The caller is `types.AuthInfoFrom(ctx)`, with its UID, name and groups. v3 has no email or org role for the caller yet: report it if the plugin needs them. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/routes.go:21, pkg/plugin/routes.go:22 |
| `backend/app.Manage` (v0) | Use `plugin.Run(Configure)`, and register the factory for the app's settings with `opts.ManageInstances`. migrate without --check does this for a call without options, with a factory that is a function or a function literal. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/main.go:12 |
| `backend/instancemgmt.Instance` (v0) | Use `plugin.InstanceFactoryFunc`, which takes the settings object and returns a `plugin.Instance` with the handlers and `Close`. migrate without --check rewrites the functions that return `(instancemgmt.Instance, error)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#startup-and-instance-cleanup)) | pkg/plugin/app.go:29, pkg/plugin/app.go:33 |
| `backend/log.Logger.FromContext` (v0) | `WithContext` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/plugin/routes.go:26 |
| `backend/resource/httpadapter.New` (v0) | `github.com/grafana/grafana-plugin-sdk-go/v3/routes.NewHandler` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/plugin/app.go:41 |

## Project files

| File | In v3 | Used at |
| --- | --- | --- |
| Requirements in go.mod | Require `github.com/grafana/grafana-plugin-sdk-go/v3` and `…/tools/v3` at the same version. Once nothing imports these modules, `go mod tidy` drops them; then check that the binary links none of them. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/README.md#4-check-the-result)) | go.mod:5 |
