# Declarative object conversions

Grafana and plugin tests can use the SDK's [conversion package](../../conversion)
to run the same [Risor v3](https://github.com/deepnoodle-ai/risor/tree/6826b6a9a615/go)
expressions. Import the package in plugin tests to keep Risor out of the plugin binary.
Grafana dispatch is pending.

## Declare conversions in CUE

Declare rules by group and kind. A plugin default sends unmatched version
pairs to the backend. For example, rename a Widget field locally for one
direction and use the backend for the reverse direction.

```cue
plugin: conversions: "one.ext.grafana.app": Widget: {
    default: engine: "plugin"
    source: v1: target: v2: {
        description: "Rename title"
        engine:      "risor"
        script: """
            const {title, ...rest} = object.spec;
            {...object, spec: {...rest, displayName: title}}
            """
    }
}
```

Run `grafana-plugin-sdk generate` to validate and emit the rules. In
`plugin.api.json`, each GroupDefinition lists `spec.kinds` after `versions`.
Both maps use the kind name as the key. Each version supplies its own schema
and capabilities in `versions[i].kinds`. In Go, `app.GroupDefinition.Kinds` holds the shared definitions.
Read Widget rules with `group.Kinds["Widget"].Conversions`. A rule can only change versions
within that group and kind.

```json
{
  "kinds": {
    "Widget": {
      "plural": "Widgets",
      "resource": "widgets",
      "namespaced": true,
      "conversions": [
        {"engine": "plugin"},
        {
          "source": "v1",
          "target": "v2",
          "description": "Rename title",
          "engine": "risor",
          "script": "const {title, ...rest} = object.spec;\n{...object, spec: {...rest, displayName: title}}"
        }
      ]
    }
  }
}
```

## Resolution

1. Skip objects already at the target version.
2. Use the exact kind, source and target rule if present.
3. Otherwise use the kind's default, if any.
4. With no matching rule, use automatic conversion.

Order has no effect. A failed script fails the conversion. `ConvertObjects`
processes local rules and sends all plugin-selected objects to the backend
in one call. It restores input order, keeps each object's warnings and echoes
the request UID. The dev server uses this for saved objects. Its direct RPC
tester still calls the backend.

Both versions must declare the kind. Each pair and each default must be
unique. Only `plugin` allows a default. A plugin pair such as
`source: v2: target: v1: engine: "plugin"` selects the callback for that direction alone.
Set `server: true` and register `RunOpts.Handlers.Conversion` for callbacks.
Plugin rules forbid scripts. Risor requires a script, both versions, and
`definitions.manifestSchemas` enabled (the default). A plugin using only
Risor needs no backend for conversions.

## Test a conversion

The script receives the decoded resource as `object` and returns a resource.
Use `...object` to retain fields you want to carry forward.

The script can also read metadata and change multiple fields in one step.
This [tested example](../../conversion/conversion_test.go) uses optional
access for objects that might lack metadata or status.

```js
{
    ...object,
    spec: {values: [object?.metadata?.generation ?? 0]},
    status: {count: (object?.status?.count ?? 0) + 1}
}
```

The [Widget test](../../testapp/pkg/testapp/conversion_test.go) compiles the
generated group in Go and compares both directions
with the backend handler. Downgrading drops v1 tags and status. The size
class maps to 5, 50 or 500 centimeters.

```go
c, err := conversion.New(group, nil)
require.NoError(t, err)
target := v1.GroupVersion.WithKind("Widget")
rsp, err := plugintest.Convert(t.Context(), c, target, raw)
require.NoError(t, err)
require.Nil(t, rsp.GetError())
require.Len(t, rsp.GetConverted(), 1)
```

## Contract

- Compile once per group revision. A bad rule rejects the set. A nil backend is valid
  until a conversion needs to call the plugin. There is no chaining or implicit reverse conversion.
- The SDK imports the kind schema and its OpenAPI components for each version
  and adds the standard resource fields. The SDK checks the source GVK, runs
  the script and sets the target GVK on the result. Both objects must match
  their imported Risor types. Grafana owns full resource validation and
  decides which metadata changes to retain.
- Scripts receive decoded JSON maps and slices. Treat request bytes as read-only.
  The SDK restores integer fields as int64. Risor rejects integers outside
  ±(2^53 − 1). Use backend conversion for kinds that need wider integers.
- The evaluator limits expression length, steps, allocations, result depth and
  value count. The host supplies the request context and enforces byte limits
  and aggregate batch limits.

## Integration work

1. In Grafana's `pkg/services/pluginsintegration/pluginroute/manifest.go`,
   compile the group during installation. Legacy AppManifest export maps a
   plugin default to the kind flag. It cannot represent local scripts or
   individual callbacks without a kind-wide backend implementation.
2. Pass the converter returned by `conversion.New(group, pluginClient)` to the serializer
   in `pkg/services/apiserver/kindstore/serializer.go`. It implements Grafana's
   `ConversionClient` interface. Keep target GVK validation, warning delivery,
   metadata restoration and managed field cleanup in the serializer.

### Avoiding a JSON round trip

`DecodeBatch` already has decoded objects. For local conversions, Grafana could
pass those objects directly to the compiled transform and consume the result
in memory. This would skip decoding the input again in the converter, encoding
the local result, and decoding it again in the serializer. The current
`ConvertObjects` interface carries JSON bytes, so that optimization would
need an in-process entry point. Plugin callbacks still need serialized objects.

## Benchmark

Run `go test ./testapp/pkg/testapp -run TestWidgetConversions -bench BenchmarkWidgetConversion -benchmem -count=3`.

Median times per batch on an Apple M5 Pro, Go 1.27.5, darwin/arm64.

| Path | 1 Widget | 100 Widgets |
| --- | ---: | ---: |
| SDK conversion | 6.08 µs | 603 µs |
| Direct backend handler | 3.38 µs | 315 µs |
| Backend over loopback TCP gRPC | 71.0 µs | 412 µs |

All paths decode the same small v1alpha1 Widgets. Local conversion checks
types and copies the output. All paths reuse a prepared request and
decode the result of one call per batch. This excludes installation, storage,
router dispatch and full resource validation.
