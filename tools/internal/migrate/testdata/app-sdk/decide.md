# Migration check: grafana-app-sdk to v3

**Port only if the plugin can do without what v3 does not have yet** (see What the plugin loses). Alternatively retain the configured app-sdk watcher runner with `appadapter.Runnable` in `RunOpts.Runnables`; that compatibility path keeps app-sdk dependencies.

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md

In all: 2 uses with a one-to-one replacement, 7 uses to change by hand, and 0 generated packages to regenerate.

## What the plugin loses

- `operator`: Watchers and reconcilers: Native v3 delivers no resource events yet. Retain existing watchers with app-sdk plugin.Run, or appadapter.Runnable around the configured App runner in v3 RunOpts.Runnables. This keeps app-sdk dependencies and watch clients. For a fully native port, leave it unwired with TODO(resourcebus) and record what the app loses. Used at pkg/app/app.go:6.
- `resource.Client.Watch`: The clients have no `Watch`. Native v3 delivers no resource events yet. Retain existing watchers with app-sdk plugin.Run, or appadapter.Runnable around the configured App runner in v3 RunOpts.Runnables. This keeps app-sdk dependencies and watch clients. For a fully native port, leave it unwired with TODO(resourcebus) and record what the app loses. Used at pkg/app/app.go:14.
- `simple.AppManagedKind.Watcher`: Native v3 delivers no resource events yet. Retain existing watchers with app-sdk plugin.Run, or appadapter.Runnable around the configured App runner in v3 RunOpts.Runnables. This keeps app-sdk dependencies and watch clients. For a fully native port, leave it unwired with TODO(resourcebus) and record what the app loses. Used at pkg/app/app.go:18, pkg/app/app.go:28.

## Imports

| Package | In v3 | Used at |
| --- | --- | --- |
| `github.com/grafana/grafana-app-sdk/simple` | Build dependencies and handlers in `Configure` and call `plugin.Run(Configure)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#what-changes)) | pkg/app/app.go:8 |
| `k8s.io/client-go/rest` | Build the client for Grafana with `grafanaclient.New`: v3 needs no `rest.Config`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/app/app.go:9 |
| `github.com/grafana/grafana-app-sdk/app` | `github.com/grafana/grafana-plugin-sdk-go/v3/manifest` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/app/app.go:5 |
| `github.com/grafana/grafana-app-sdk/resource` | `github.com/grafana/grafana-plugin-sdk-go/v3/resource` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:7 |

## Names

| Name | In v3 | Used at |
| --- | --- | --- |
| `app.App` | Build dependencies and handlers in `Configure` and call `plugin.Run(Configure)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/app/app.go:24 |
| `simple.AppManagedKind.Validator` | Move its `ValidateFunc` to the kind's `appadapter.KindAdmission`. Move a check or default that depends only on the object to a Risor rule in the kind's `hooks` (`mutation`, `validation`), which Grafana runs without calling the plugin. Serve the rest with `appadapter.NewKindAdmissionAdapter`, a `KindAdmission` per kind with its `ValidateFunc` and `MutateFunc`, in `RunOpts.Handlers.Admission`; or implement `pluginproto.AdmissionServiceServer` with the generated requests and responses. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#routes-and-admission)) | pkg/app/app.go:29 |
| `simple.Validator` | Set its `ValidateFunc` in the kind's `appadapter.KindAdmission`. Move a check or default that depends only on the object to a Risor rule in the kind's `hooks` (`mutation`, `validation`), which Grafana runs without calling the plugin. Serve the rest with `appadapter.NewKindAdmissionAdapter`, a `KindAdmission` per kind with its `ValidateFunc` and `MutateFunc`, in `RunOpts.Handlers.Admission`; or implement `pluginproto.AdmissionServiceServer` with the generated requests and responses. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#routes-and-admission)) | pkg/app/app.go:29 |

## Project files

| File | In v3 | Used at |
| --- | --- | --- |
| Requirements in go.mod | Require `github.com/grafana/grafana-plugin-sdk-go/v3` and `…/tools/v3` at the same version. Once nothing imports these modules, `go mod tidy` drops them; then check that the binary links none of them. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/README.md#4-check-the-result)) | go.mod:6, go.mod:7 |
