# Migration check: grafana-app-sdk to v3

**Port only if the app can do without what v3 does not have yet** (see What the app loses). Alternatively retain the configured app-sdk watcher runner with `appadapter.Runnable` in `RunOpts.Runnables`; that compatibility path keeps app-sdk dependencies.

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md

In all: 1 use with a one-to-one replacement, 4 uses to change by hand, and 0 generated packages to regenerate.

## What the app loses

- `operator`: Watchers and reconcilers: Native v3 delivers no resource events yet. Retain existing watchers with app-sdk plugin.Run, or appadapter.Runnable around the configured App runner in v3 RunOpts.Runnables. This keeps app-sdk dependencies and watch clients. For a fully native port, leave it unwired with TODO(resourcebus) and record what the app loses. Used at pkg/app/app.go:5.
- `resource.Client.Watch`: The clients have no `Watch`. Native v3 delivers no resource events yet. Retain existing watchers with app-sdk plugin.Run, or appadapter.Runnable around the configured App runner in v3 RunOpts.Runnables. This keeps app-sdk dependencies and watch clients. For a fully native port, leave it unwired with TODO(resourcebus) and record what the app loses. Used at pkg/app/app.go:13.
- `simple.AppManagedKind.Watcher`: Native v3 delivers no resource events yet. Retain existing watchers with app-sdk plugin.Run, or appadapter.Runnable around the configured App runner in v3 RunOpts.Runnables. This keeps app-sdk dependencies and watch clients. For a fully native port, leave it unwired with TODO(resourcebus) and record what the app loses. Used at pkg/app/app.go:17.

## Imports

| Package | In v3 | Used at |
| --- | --- | --- |
| `github.com/grafana/grafana-app-sdk/simple` | There is no `app.App` in v3: construct the dependencies and handlers, then call `plugin.Run`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#what-changes)) | pkg/app/app.go:7 |
| `k8s.io/client-go/rest` | Build the client for Grafana with `grafanaclient.New`: v3 needs no `rest.Config`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/app/app.go:8 |
| `github.com/grafana/grafana-app-sdk/resource` | `github.com/grafana/grafana-plugin-sdk-go/v3/resource` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:6 |

## Project files

| File | In v3 | Used at |
| --- | --- | --- |
| Requirements in go.mod | Require `github.com/grafana/grafana-plugin-sdk-go/v3` and `…/tools/v3` at the same version. Once nothing imports these modules, `go mod tidy` drops them; then check that the binary links none of them. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/README.md#4-check-the-result)) | go.mod:6, go.mod:7 |
