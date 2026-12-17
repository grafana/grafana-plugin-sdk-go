# Migration check: grafana-app-sdk to v3

**Stay on grafana-app-sdk.** The plugin uses what v3 does not have (see Blockers). Port it only if it can do without them.

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md

## Blockers

- `k8s.io/client-go/kubernetes`: v3 has no Kubernetes client: calls to Grafana go through `resourceclient` over plain HTTP. Used at pkg/app/app.go:8.
- `operator.New`: The app runs its own operator or informers, which v3 does not have. Used at pkg/app/app.go:14.
- `operator.Operator`: The app runs its own operator or informers, which v3 does not have. Used at pkg/app/app.go:12.
- Module `example.com/sharedlib@v0.0.0` imports `github.com/grafana/grafana-app-sdk/resource`. Move it to v3 first, or replace it.

## What the app loses

- `operator`: Watchers and reconcilers: v3 delivers no resource events yet. Port only if the app can do without it: leave it unwired with a `TODO(resourcebus)` comment, and say in the plan what the app loses. Used at pkg/app/app.go:7.

## Generated files

These use the source SDK. Regenerate them with `grafana-plugin-sdk generate` from the v3 tools module, and delete the files it no longer writes:

- pkg/apis/widget_gen.go
