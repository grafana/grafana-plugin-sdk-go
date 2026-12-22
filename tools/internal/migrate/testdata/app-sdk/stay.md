# Migration check: grafana-app-sdk to v3

**Stay on grafana-app-sdk.** The plugin uses what v3 does not have (see Blockers). Port it only if it can do without them.

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md

In all: 0 uses with a one-to-one replacement, 2 uses to change by hand, and 1 generated package to regenerate.

## Blockers

- `k8s.io/client-go/kubernetes`: v3 has no Kubernetes client: calls to Grafana go through `resourceclient` over plain HTTP. Used at pkg/app/app.go:8.
- `operator.New`: The app runs its own operator or informers, which v3 does not have. Used at pkg/app/app.go:14.
- `operator.Operator`: The app runs its own operator or informers, which v3 does not have. Used at pkg/app/app.go:12.
- Module `example.com/sharedlib@v0.0.0` imports `github.com/grafana/grafana-app-sdk/resource`. Move it to v3 first, or replace it. Used at pkg/app/app.go:5.

## What the plugin loses

- `operator`: Watchers and reconcilers: Native v3 delivers no resource events yet. Retain existing watchers with app-sdk plugin.Run, or appadapter.Runnable around the configured App runner in v3 RunOpts.Runnables. This keeps app-sdk dependencies and watch clients. For a fully native port, leave it unwired with TODO(resourcebus) and record what the app loses. Used at pkg/app/app.go:7.

## Project files

| File | In v3 | Used at |
| --- | --- | --- |
| Requirements in go.mod | Require `github.com/grafana/grafana-plugin-sdk-go/v3` and `…/tools/v3` at the same version. Once nothing imports these modules, `go mod tidy` drops them; then check that the binary links none of them. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/README.md#4-check-the-result)) | go.mod:7, go.mod:8 |

## Generated code

Regenerate these packages with `go tool grafana-plugin-sdk generate --source kinds`, after the codegen config changes above. Their uses of the source SDK are not listed.

- pkg/apis
