# grafana.plugin.v3 protobuf

> [!WARNING]
> Plugin protocol v3 is a work in progress. Its APIs and wire format may change
> or be removed without notice.

This is the wire protocol for v3 plugins. It is a separate buf module from the
pluginv2 contract in [`../backend.proto`](../backend.proto), which v3 still
serves for older Grafana hosts. Generated Go code is checked in under
[`genproto/pluginv3`](../../genproto/pluginv3).

| File | Service | Source |
| --- | --- | --- |
| `admission.proto` | `AdmissionService` | grafana-app-sdk |
| `conversion.proto` | `ConversionService` | grafana-app-sdk |
| `route.proto` | `RouteService` (replaces `CallResource`) | grafana-app-sdk |
| `common.proto`, `status.proto` | shared messages | grafana-app-sdk |
| `diagnostics.proto` | `DiagnosticsService`: `CheckHealth`, `CollectMetrics` | pluginv2 `Diagnostics` |
| `data.proto` | `DataService`: `QueryChunkedData`, the only query call | pluginv2 `Data` |
| `stream.proto` | `StreamService`: `SubscribeStream`, `RunStream`, `PublishStream` | pluginv2 `Stream` |

The services copied from pluginv2 have no `PluginContext`. Each request names
its tenant with `namespace` instead. They also follow buf's STANDARD lint
rules, unlike pluginv2:

- Field names are snake_case. Their JSON names, such as `refId`, are unchanged.
- Each enum's zero value is `*_UNSPECIFIED`, so the other values are numbered from 1.
- pluginv2's `StreamPacket` is `RunStreamResponse`.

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
buf lint proto/plugin
buf generate proto/plugin --template ./proto/plugin/buf.gen.yaml
```

`mage protobuf:generate` runs this together with the pluginv2 generation. Do
not edit the generated `*.pb.go` files by hand.
