# Declarative admission hooks

The SDK, code generator and dev server support admission hooks. Grafana
[router integration](kindstore-hooks.md) is pending. For a working example see the
[test app](../../testapp/kinds/widget_hooks.cue).

Declare one optional mutation and an ordered list of validation rules.
Each uses the same `AdmissionHook` configuration. Every matching rule must
pass. Only an allowed mutation may return a replacement object.
Prefer a local expression when the decision depends on the request alone.
Use `engine: "plugin"` when the handler needs backend state or services.

Mutation and validation scripts have Risor's core functions and the
`json`, `time`, `math` and `base64` groups available by default. Each script
run is limited to 10,000 steps and one second. An earlier request deadline
still applies.

## Example

Widget v1 defaults a missing slug to the resource name. Validation checks
the resulting slug. The older v1alpha1 version has an `id` field instead.
A second rule requires a title in every version, including v1alpha1.

```cue
plugin: apis: "one.ext.grafana.app": kinds: Widget: hooks: {
    mutation: {
        operations: ["CREATE", "UPDATE"]
        versions: v1: {
            engine: "risor"
            script: """
                {...object, spec: {...object.spec, slug: object.spec.slug ?? object.metadata.name}}
                """
        }
    }
    validation: [{
        operations: ["CREATE", "UPDATE"]
        default: {
            engine:  "risor"
            script:  #"(object.spec.slug ?? "") == object.metadata.name"#
            field:   "spec.slug"
            message: "spec.slug must equal metadata.name"
        }
        versions: v1alpha1: {
            engine:  "risor"
            script:  #"(object.spec.id ?? "") == "widget-" + object.metadata.name"#
            field:   "spec.id"
            message: "spec.id must equal widget- followed by metadata.name"
        }
    }, {
        operations: ["CREATE", "UPDATE"]
        default: {
            engine:  "risor"
            script:  "(object.spec.title ?? \"\") != \"\""
            field:   "spec.title"
            message: "spec.title is required"
        }
    }]
}
```

Validation requires a boolean. Mutation accepts a boolean or a complete
resource. Risor limits each expression to 16 KiB and enforces step and
allocation budgets. Local admission shares conversion's safe integer
range of ±(2^53 − 1).

## Kind configuration

Generation writes `spec.kinds.Widget.hooks` in the GroupDefinition.
In Go, use [KindHooks](../../app/hooks.go) on
`group.Kinds["Widget"].Hooks`. Existing CUE declarations of mutation and
validation operations on the kind generate plugin callbacks. Move both
phases to `plugin.apis.<group>.kinds.<Kind>.hooks` before adding local rules.
Declare `conversions` alongside `mutation` and `validation`. The group's `kinds`
map sits beside `versions`. The shorthand with version names directly
under the group also accepts `kinds`. Each version still lists its own
kind schemas. See [plugin.cue](../../testapp/kinds/plugin.cue) and
[widget_hooks.cue](../../testapp/kinds/widget_hooks.cue).

Resolve the mutation and each validation rule independently. Check the
operation, then select the exact version or use the default. An override
replaces the entire handler.
Skip a rule with no match. A default also covers versions added later.
For example, `versions: v1alpha1: engine: "plugin"` delegates just that
version of that rule. A script failure never triggers a fallback.

## Execution

Expose the full `object` and `oldObject` as maps, plus `operation` and
`version`. CREATE has no old object. DELETE has only the old object.
Treat inputs as read-only. Run mutation first and stop on denial or error.
Restore protected identity fields before passing the result to validation.
Keep `oldObject` unchanged. All matching validation rules see the same
post-mutation object. An empty list adds no validation.

Evaluate local rules in declaration order. Collect all false results into
one denial with one [StatusCause](../../proto/plugin/v3/status.proto) per
failed rule, in order. Pair each user-facing `message` with its optional
`field`, a JSON field path relative to the resource root. Omit `field` for
object-wide failures. For example, a v1alpha1 Widget with a mismatched ID
and a missing title reports separate causes for `spec.id` and `spec.title`.
Stop on an evaluation error.

Use the existing [AdmissionReviewResponse](../../proto/plugin/v3/admission.proto)
for both phases. Preserve warnings and distinguish denial from evaluation
failure. For scripts, `true` allows without changes and `false` denies with
the configured message. A mutation can also return the complete resource
as in [conversions](router-conversions.md). Reject a body from validation
or DELETE. An invalid result or evaluation error fails the request.

The plugin RPC combines both phases and has no rule identifier. Reject
overlapping plugin validation rules during generation. When the plugin
also handles mutation, call it once during mutation and run local rules
on the allowed result. Otherwise call the plugin only after all local
rules pass. A validation-only callback must leave `object_bytes` empty.

## Try it in the dev server

In the test app’s Admission editor, load `local-widget.json` and choose
**Review**. Risor supplies a size of 50 and checks that it is positive.
Load `invalid-local-widget.json` to see both field errors. Neither request
calls the plugin.

To benchmark a precompiled slug check, run
`go test ./admission -bench BenchmarkValidation -benchmem`. The benchmark
includes decoding the request and building the response.

## Test a group

Run `grafana-plugin-sdk generate` to check the handlers. Generation compiles
every script, including defaults with version overrides. A plugin callback
requires `server: true`. Use CREATE, UPDATE or DELETE. The wildcard `*`
selects all three operations.

Import [admission](../../admission) in a plugin test to run the same hooks
as the dev server. Generated Go manifests store the declarations. Hosts can [check scripts when loading JSON](../plugin-manifest.md#hook-script-validation) without adding Risor to plugin binaries.

```go
reviewer, err := admission.New(group, nil)
require.NoError(t, err)
response, err := reviewer.AdmissionReview(t.Context(), request)
require.NoError(t, err)
require.True(t, response.GetAllowed(), response.GetError().GetMessage())
```

Pass a `pluginproto.AdmissionServiceServer` as the second argument to
exercise plugin callbacks. Reuse the reviewer across requests for the
same group revision. See the [test app test](../../testapp/pkg/testapp/admission_hooks_test.go)
for a request and assertions on individual fields.
