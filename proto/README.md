# grafana.plugin.v3 protobuf

> [!WARNING]
> Plugin protocol v3 is a work in progress. Its APIs and wire format may change
> or be removed without notice.

This is the wire protocol for v4 plugins, in the `grafana.plugin.v3` package under
[`plugin/v3`](plugin/v3). Generated Go code is checked in under
[`genproto/v3/plugin`](../genproto/v3/plugin).

The protocol has its own version: SDK v4 speaks plugin protocol v3, as plugins built with
grafana-app-sdk do, so Grafana calls both the same way.

v4 does not include the pluginv2 contract. Its source is `proto/backend.proto`
on `main`, and the services marked pluginv2 below were copied from it.

| File | Service | Source |
| --- | --- | --- |
| `admission.proto` | `AdmissionService` | grafana-app-sdk |
| `conversion.proto` | `ConversionService` | grafana-app-sdk |
| `route.proto` | `RouteService` (replaces `CallResource`) | grafana-app-sdk |
| `common.proto`, `status.proto` | shared messages | grafana-app-sdk |
| `health.proto` | `HealthService`: `CheckHealth` | pluginv2 `Diagnostics` |
| `metrics.proto` | `MetricsService`: `CollectMetrics` (SDK-owned) | pluginv2 `Diagnostics` |
| `data.proto` | `DataService`: `QueryChunkedData`, the only query call | pluginv2 `Data` |

The services copied from pluginv2 have no `PluginContext`. Each request has
`resource` instead: the object it is for, such as the plugin's settings, as a
`ResourceObject`, whose `namespace` names the tenant. They also follow buf's STANDARD lint
rules, unlike pluginv2:

- Field names are snake_case. Their JSON names, such as `refId`, are unchanged.
- Each enum's zero value is `*_UNSPECIFIED`, so the other values are numbered from 1.

`CallRouteRequest.resource` is a `ResourceObject` too. Its fields 1 to 5 match grafana-app-sdk's
`RouteResource`, so hosts that use app-sdk's client stay compatible on the wire.

## Regenerating Go code

Install `buf`, `protoc-gen-go` and `protoc-gen-go-grpc`, at the versions
recorded at the top of the generated files:

```sh
go install github.com/bufbuild/buf/cmd/buf@latest
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
```

Then, from the repository root:

```sh
buf lint proto
buf generate proto --template ./proto/buf.gen.yaml
```

`mage protobuf:generate` runs the generation, and `mage protobuf:validate`
runs the lint. Do not edit the generated `*.pb.go` files by hand.

The go-plugin keys are `v3-admit`, `v3-convert`, `v3-route`, `v3-data`,
`v3-health` and `v3-metrics`. Health and metrics have separate registrations;
hosts must use the split services instead of `v3-diagnostics`.
