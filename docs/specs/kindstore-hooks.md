# Installing SDK hooks in Grafana kindstore

One installed API group revision owns one reviewer and one converter. All of
its versioned stores can use them concurrently. Grafana still needs to wire
these into the router.

## Loading and replacing a group

Grafana's [manifest loader](https://github.com/grafana/grafana/blob/3e6a36d5f4ff55e40dea1fbcebe3246d54eb1579/pkg/plugins/definition/loader.go#L204)
needs the updated SDK and must retain the SDK `manifest.GroupDefinition`.
The JSON bridge to app-sdk v0.68.1 expects an array under each version's
`kinds` and cannot carry the shared hook declarations. Use
`group.KindNamesForVersion(v.Name)` to enumerate kinds. Read hooks from
`group.Kinds[name].Hooks` and schemas from `group.Kinds[name].Versions[v.Name].Schema`.
Keep the existing path for legacy manifests.

Include the group and its hooks in `pluginManifestKeyData`. Unchanged
groups can keep serving through the same handler. When the key changes,
compile the replacement before publishing it. Report compilation errors
through the router's load failure path so the previous handler can keep
serving. A first install with invalid hooks should fail.

Use structural manifest loading during discovery. The optional
`manifestcheck.Scripts` check compiles and discards programs, so running it
on every poll would repeat work. Codegen always checks scripts.

## Installing stores

In [UpdateAPIGroupInfo](https://github.com/grafana/grafana/blob/3e6a36d5f4ff55e40dea1fbcebe3246d54eb1579/pkg/services/pluginsintegration/pluginroute/manifest.go#L125),
compile before the loop over versions. Pass the authenticated plugin
client as the backend. A nil client works for fully declarative groups.
Check for a missing backend at installation if any kind has
`!kind.Hooks.Declarative()`.

```go
reviewer, err := admission.New(group, b.clientV3)
if err != nil {
    return err
}
converter, err := conversion.New(group, b.clientV3)
if err != nil {
    return err
}
if err := converter.ValidateCoverage(); err != nil {
    return err
}
```

Pass the shared clients to `kindstore.New` for the relevant stores.
Leave unused client interfaces nil. Local rules need these clients even
when there is no plugin process.

- **AdmissionClient** uses the reviewer. For each store version, select
  the mutation and each validation rule with `Handler(version)`. Build
  separate operation sets for mutation and validation, taking the union
  of all matching validation operations. Expand `*` to create, update and
  delete. Preserve the store's single review for operations that mutate
  and validate. The reviewer runs validation on the mutated object.
- **ConversionClient** uses the converter for kinds with conversion rules.
  Keep batch ordering, warning delivery, target GVK checks, stored metadata
  restoration and managed field cleanup in the serializer. See the
  [decoded map path](router-conversions.md#avoiding-a-json-round-trip).

The store's `applyMutation` currently decodes into `map[string]any` with
`encoding/json`, turning integers into `float64`. Use
`unstructured.Unstructured.UnmarshalJSON` there to preserve integers as
the conversion serializer does. Retain the existing identity checks.

The [SDK test](../../testapp/pkg/testapp/kindstore_hooks_test.go) exercises
concurrent requests through both client interfaces after the source rules
change. Run it with `go test -race ./testapp/pkg/testapp -run TestKindStoreHooks`.
