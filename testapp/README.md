# Test app

A backend-only app plugin that uses each feature of the v3 SDK once, in the simplest way that
works. Use it to try the SDK, to try changes to it, and as a reference when porting an app.

## Run it

With the dev server, from the root of the repository:

```sh
go -C tools run ./cmd/grafana-plugin-sdk dev --run ./testapp/pkg
```

Then open http://localhost:7700. To debug the app instead, run `dev` without `--run`, and start
`./testapp/pkg` from your editor with the environment `dev` prints.

The app has no Grafana to talk to under the dev server, so its runnable does not start (see below).
Everything else answers.

## What it has

One kind, `Widget`, in group `testapp.grafana.app`, in two versions:

| Version | Spec |
| --- | --- |
| `v1alpha1` | `title`, and `size` in centimetres |
| `v1` | `title`, `size` (`small`, `medium` or `large`) and `tags` |

| Feature | Where | What it does |
| --- | --- | --- |
| Kinds and codegen | [kinds/](kinds/), [pkg/apis/](pkg/apis/) | The CUE kinds and manifest, and the Go types, clients and manifest generated from them. |
| Conversion | [conversion.go](pkg/testapp/conversion.go) | Converts widgets between `v1alpha1` and `v1`. |
| Mutation | [admission.go](pkg/testapp/admission.go) | Trims a `v1` widget's title, sorts and deduplicates its tags, and labels it with its size. |
| Validation | [admission.go](pkg/testapp/admission.go) | Rejects a `v1` widget without a title or with more than five tags. |
| Route on a kind | [routes.go](pkg/testapp/routes.go) | `GET …/namespaces/{ns}/widgets/{name}/describe` describes the widget the host passes as the parent. |
| Namespaced route | [routes.go](pkg/testapp/routes.go) | `GET /apis/testapp.grafana.app/v1/namespaces/{ns}/hello?name=` greets the name, or the caller from the access token. |
| Cluster route | [routes.go](pkg/testapp/routes.go) | `POST /apis/testapp.grafana.app/v1/echo` returns the message in the body. |
| Health checks | [app.go](pkg/testapp/app.go) | A named check (`conversion`) and a `CheckHealth` handler that reports the namespace and the caller. |
| Data queries | [query.go](pkg/testapp/query.go) | `QueryChunkedData` answers each query with a sine wave over its time range, sent as one frame in several chunks with a delay between them. The query model is `{"chunks": 5, "rows": 10, "delayMs": 500, "error": ""}`; every field is optional, and `error` is sent as the query's error after its chunks. Queries run at the same time, so their chunks interleave. |
| Metrics | [metrics.go](pkg/testapp/metrics.go) | Counters on the default Prometheus registry, served by `CollectMetrics`. |
| Runnable | [ticker.go](pkg/testapp/ticker.go) | A named runnable, `ticker`. `plugin.Run` starts runnables only when the app can reach Grafana's API (`GF_API_ACCESS_*`); `GF_APP_TARGET=ticker` runs only it. |
| Entry point | [main.go](pkg/main.go) | `plugin.Run(testapp.Provider())`. |

Not in it yet, because v3 does not have them yet: streams (the Stream service), settings objects,
and resource events (resourcebus).

In the dev server, try:

- a query with `"json": {"chunks": 10, "delayMs": 1000}`, to watch the chunks arrive;
- the route `hello` in namespace `default`, with the query string `name=Bob`;
- admission of a `v1` widget, to see the mutation as a diff, or with an empty title to see the
  422:

  ```json
  {"operation": "CREATE",
   "object": {"apiVersion": "testapp.grafana.app/v1", "kind": "Widget",
              "metadata": {"name": "w1", "namespace": "default"},
              "spec": {"title": "  Gizmo  ", "size": "large", "tags": ["b", "a", "b"]}}}
  ```

- conversion of a `v1alpha1` widget to `v1`, then "Convert these back":

  ```json
  {"target": {"version": "v1"},
   "objects": [{"apiVersion": "testapp.grafana.app/v1alpha1", "kind": "Widget",
                "metadata": {"name": "w1", "namespace": "default"},
                "spec": {"title": "Gizmo", "size": 42}}]}
  ```

## Change it

Edit the CUE in [kinds/](kinds/), then regenerate from the root of the repository:

```sh
mage kinds
```

[app_test.go](pkg/testapp/app_test.go) and [query_test.go](pkg/testapp/query_test.go) call each feature over the `grafana.plugin.v3` services, as
Grafana and the dev server do. Keep them passing, and add to them with each new feature.
