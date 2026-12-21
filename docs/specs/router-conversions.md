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

Generation requires a conversion path in **both directions** between every
pair of concrete versions of a kind, including versions no longer served.
A direct rule, a chain or a plugin default provides coverage. Rewrite aliases
and versions that omit the kind do not participate. For a direction that
only changes the version, use `noop` without a script.

```cue
plugin: conversions: "one.ext.grafana.app": Widget: {
    source: v1: target: v2: engine: "noop"
    source: v2: target: v1: engine: "noop"
}
```

Each `noop` changes only `apiVersion` and preserves large integers. It can
override a plugin default or form part of a chain. A chain containing Risor
still has the script engine’s numeric limits.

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
3. Find the shortest chain of declared rules moving toward the target.
4. Use the kind's plugin default if there is no such path.
5. For older objects outside the declared versions, the runtime fallback changes only `apiVersion`.

For example, declaring `v0 → v1` and `v1 → v2` also covers `v0 → v2`.
Downgrades need their own rules. A chain never changes direction, groups or
kinds. Versions sort by numeric major, then alpha, beta and stable, with
numeric prerelease suffixes. Equal-length paths use the earliest intermediate
version in that order. A direct plugin rule still wins over a longer script path.

The converter builds paths once per group. Local scripts pass decoded objects
between steps. Each step sets its target version. A failed step
stops the conversion. `ConvertObjects` batches plugin calls by path and step,
preserves input order and warnings, and echoes the request UID. The dev server
uses this for saved objects. Its direct RPC tester still calls the backend.

Both versions must declare the kind. Each pair and each default must be
unique. Only `plugin` allows a default. A plugin pair such as
`source: v2: target: v1: engine: "plugin"` selects the callback for that direction alone.
Set `server: true` and register `RunOpts.Handlers.Conversion` for callbacks.
Plugin and noop rules forbid scripts. Risor requires a script and both versions.
The CLI compiles scripts even when `definitions.manifestSchemas` is false.
A plugin using only Risor needs no backend for conversions.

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

### Round trips

Use `conversion/conversiontest` with the same converter the router runs.
Each fixture is a `map[string]any` with JSON values. Use `int64` for integers.
Construct fixtures in Go as in the
[Widget test](../../testapp/pkg/testapp/conversion_test.go), or load JSON files.

```go
c, err := conversion.New(group, nil)
require.NoError(t, err)

alpha := conversiontest.Load(t, "testdata/conversions/v1alpha1.json")
beta := conversiontest.Load(t, "testdata/conversions/v1beta1.json")
stable := conversiontest.Load(t, "testdata/conversions/v1.json")

conversiontest.RoundTrip(t, c, alpha, beta, stable)
conversiontest.RoundTrip(t, c, alpha, stable) // discover both chains
```

The first test checks alpha → beta → stable → beta → alpha. Each step
uses the previous result and compares the complete object with its fixture.
The second test requests only the endpoints. Both must return the exact
starting object. Failures report the step and a diff with secure values hidden.
Use fake references in fixtures.

For intentional loss, `Check` follows the supplied sequence once. The Widget
size 42 cm converts to medium, which converts back to 50 cm.

```go
conversiontest.Check(t, c, fortyTwo, medium, fifty)
```

The [Connection test](../../tools/codegen/cuekind/conversion_roundtrip_test.go)
compiles [these CUE rules](../../tools/codegen/cuekind/testdata/conversions/plugin.cue)
and checks the generated manifest against JSON fixtures.

| Direction | Expected change |
| --- | --- |
| v1alpha1 → v1beta1 | Rename `title` to `displayName` and add `enabled: true`. |
| v1beta1 → v1 | Rename `secure.token` to `secure.apiToken`. Preserve the certificate reference and an absent secure section. |
| v1 → v2 | Default missing retries to 3, preserve zero, set a label, and remove the API token reference. |

Removing a reference from the converted object does not delete a stored secret.
The harness checks script output. Grafana's serializer currently restores stored
metadata and clears `managedFields`, so a label set by a script is discarded there.

## Contract

- Compile once per group revision. A bad rule rejects the set. A nil backend is valid
  until a conversion needs to call the plugin. Reverse conversions must be declared explicitly.
- Scripts receive and return a `map[string]any`. The SDK checks the source
  group, version and kind, then sets the target identity on each result.
  The compiler checks the expression and its object result type. Test the
  actual fields with fixtures. Grafana owns full resource validation.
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

Grafana's `DecodeBatch` already has decoded objects. For a single object,
`converted, warnings, err := c.Convert(ctx, obj.Object, "v2")` runs local rules
without encoding or decoding JSON. The result is independent of the input.
Wrap the returned map with `&unstructured.Unstructured{Object: converted}`.
Use `ConvertObjects` to batch requests involving a plugin callback.

## Benchmark

Run `go test ./testapp/pkg/testapp -run TestWidgetConversions -bench BenchmarkWidgetConversion -benchmem -count=3`.

Median times per batch on an Apple M5 Pro, Go 1.27.5, darwin/arm64.

| Path | 1 Widget | 100 Widgets |
| --- | ---: | ---: |
| SDK conversion on decoded maps | 2.52 µs | 314 µs |
| SDK ConvertObjects | 6.35 µs | 736 µs |
| Direct backend handler | 4.88 µs | 480 µs |
| Backend over loopback TCP gRPC | 54.4 µs | 543 µs |

All paths decode stored v1alpha1 Widgets as unstructured objects. The JSON
paths also decode the converted result. Each path restores stored metadata.
Local conversion checks types and copies the output. The benchmark excludes installation, storage,
router dispatch and full resource validation.
