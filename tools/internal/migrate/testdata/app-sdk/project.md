# Migration check: grafana-app-sdk to v3

**Ready to port.**

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md

In all: 11 uses with a one-to-one replacement, 52 uses to change by hand, and 5 generated packages to regenerate.

## Modules to replace

These modules import grafana-app-sdk or plugin SDK v0, and only the plugin imports them, so the plugin can do without them.

- `github.com/grafana/grafana/apps/folder@v0.0.0`: It holds the kinds of Grafana's folder app. A plugin generates code only for the kinds it hosts: until the folder app publishes a shared v3 client, call its APIs with `resourceclient.NewSchemalessClient` and `resource.UntypedObject`, and drop the module. Used at pkg/main.go:11.

## Imports

| Package | In v3 | Used at |
| --- | --- | --- |
| `github.com/grafana/grafana-app-sdk/simple` | Build dependencies and handlers in `Configure` and call `plugin.Run(Configure)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#what-changes)) | pkg/wiring/wiring.go:11 |
| `github.com/grafana/grafana-plugin-sdk-go/backend` | v3's `backend` keeps the data responses and error sources, but has no `PluginContext`, settings types or v2 handlers. The names below say where each use goes. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:9 |
| `github.com/grafana/grafana-plugin-sdk-go/backend/auth` | Environment names are in `env`. Declare application settings in CUE or Go and receive them in `Configure`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:10 |
| `github.com/grafana/grafana-app-sdk/app` | `github.com/grafana/grafana-plugin-sdk-go/v3/manifest` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/wiring/wiring.go:8 |
| `github.com/grafana/grafana-app-sdk/plugin` | `github.com/grafana/grafana-plugin-sdk-go/v3/plugin` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/main.go:7, pkg/widgets/widgets.go:5, pkg/widgets/widgets_test.go:6, pkg/wiring/wiring.go:9 |
| `github.com/grafana/grafana-app-sdk/resource` | `github.com/grafana/grafana-plugin-sdk-go/v3/resource` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/main.go:8, pkg/widgets/widgets.go:6, pkg/wiring/wiring.go:10 |
| `github.com/grafana/grafana-plugin-sdk-go/build` | `github.com/grafana/grafana-plugin-sdk-go/tools/v3/build` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | Magefile.go:7 |

## Names

| Name | In v3 | Used at |
| --- | --- | --- |
| `plugin.Option` | **Not in v3.** Not in v3's `plugin` package. See the guide for what replaces it. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/widgets/widgets.go:35, pkg/widgets/widgets.go:42 |
| `app.App` | Build dependencies and handlers in `Configure` and call `plugin.Run(Configure)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/wiring/wiring.go:56 |
| `app.Config` | Build dependencies and handlers in `Configure` and call `plugin.Run(Configure)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/wiring/wiring.go:56 |
| `app.Provider` | Build dependencies and handlers in `Configure` and call `plugin.Run(Configure)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/wiring/wiring.go:51 |
| `plugin.BuildClientGenerator` | Call `grafanaclient.New`, then `resourceclient.NewClientRegistry`. `migrate` does this for `x := plugin.BuildClientGenerator(…)` in a function that returns an error, and keeps `x` only for the uses that must stay app-sdk's. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#resource-clients)) | pkg/widgets/widgets.go:29, pkg/widgets/widgets.go:43, pkg/widgets/widgets.go:60, pkg/widgets/widgets_test.go:10, pkg/wiring/wiring.go:59 |
| `plugin.Run` | Call `plugin.Run(Configure)`, where `Configure` takes a generated or hand-written config struct or `plugin.StandardConfig` and returns `(plugin.RunOpts, error)`. Set `RunOpts.Manifest` from `manifestdata.PluginManifest()` or load the JSON manifest. Use `WithPartialRoutes(report)` when loading to omit invalid routes with diagnostics. Set Server true for handlers and match Runnables to the declared tasks. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#what-changes)) | pkg/main.go:20 |
| `plugin.WithClientGenerator` | Call `grafanaclient.New`, then `resourceclient.NewClientRegistry`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/widgets/widgets.go:36, pkg/widgets/widgets.go:55 |
| `plugin.WithPluginID` | Set the required ID in `RunOpts.Manifest` (`manifest.PluginManifest`). Use `manifestdata.PluginManifest()` or load plugin.api.json with `manifestio.Load` or `manifestio.Read`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#background-work-and-health)) | pkg/main.go:20 |
| `resource.ClientGenerator` | Removed: build a `resourceclient.ClientRegistry`, and regenerate clients to use their `FromRegistry` constructors. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#resource-clients)) | pkg/widgets/widgets.go:14, pkg/widgets/widgets.go:19, pkg/widgets/widgets.go:35, pkg/widgets/widgets.go:65 |
| `resource.ClusterScope` | Use the generated `<Kind>Kind()` or a `resource.Kind` literal with explicit `Resource`, `NewObject` and `NewList`. Set `ClusterScoped: true` for cluster resources. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/main.go:28, pkg/main.go:29 |
| `resource.NamespacedScope` | Use the generated `<Kind>Kind()` or a `resource.Kind` literal with explicit `Resource`, `NewObject` and `NewList`. Set `ClusterScoped: true` for cluster resources. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/main.go:28 |
| `resource.NewSimpleSchema` | Use the generated `<Kind>Kind()` or a `resource.Kind` literal with explicit `Resource`, `NewObject` and `NewList`. Set `ClusterScoped: true` for cluster resources. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/main.go:29 |
| `resource.SimpleSchemaOption` | Use the generated `<Kind>Kind()` or a `resource.Kind` literal with explicit `Resource`, `NewObject` and `NewList`. Set `ClusterScoped: true` for cluster resources. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/main.go:28 |
| `resource.WithKind` | Use the generated `<Kind>Kind()` or a `resource.Kind` literal with explicit `Resource`, `NewObject` and `NewList`. Set `ClusterScoped: true` for cluster resources. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/main.go:29 |
| `resource.WithScope` | Use the generated `<Kind>Kind()` or a `resource.Kind` literal with explicit `Resource`, `NewObject` and `NewList`. Set `ClusterScoped: true` for cluster resources. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/main.go:28, pkg/main.go:29 |
| `simple.AppConfig.VersionedCustomRoutes` | Add the map to an `http.ServeMux` with `appadapter.HandleVersionedRoutes(mux, group, routes)`, and set `RunOpts.Handlers.CallRoute` to `routes.NewHandler(mux)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#routes-and-admission)) | pkg/wiring/wiring.go:76 |
| `simple.AppManagedKind.CustomRoutes` | Add the map to an `http.ServeMux` with `appadapter.HandleKindRoutes(mux, kind, routes)`, and set `RunOpts.Handlers.CallRoute` to `routes.NewHandler(mux)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#routes-and-admission)) | pkg/wiring/wiring.go:73 |
| `simple.AppManagedKind.Mutator` | Move its `MutateFunc` to the kind's `appadapter.KindAdmission`. Move a check or default that depends only on the object to a Risor rule in the kind's `hooks` (`mutation`, `validation`), which Grafana runs without calling the plugin. Serve the rest with `appadapter.NewKindAdmissionAdapter`, a `KindAdmission` per kind with its `ValidateFunc` and `MutateFunc`, in `RunOpts.Handlers.Admission`; or implement `pluginproto.AdmissionServiceServer` with the generated requests and responses. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#routes-and-admission)) | pkg/wiring/wiring.go:72 |
| `simple.AppManagedKind.Validator` | Move its `ValidateFunc` to the kind's `appadapter.KindAdmission`. Move a check or default that depends only on the object to a Risor rule in the kind's `hooks` (`mutation`, `validation`), which Grafana runs without calling the plugin. Serve the rest with `appadapter.NewKindAdmissionAdapter`, a `KindAdmission` per kind with its `ValidateFunc` and `MutateFunc`, in `RunOpts.Handlers.Admission`; or implement `pluginproto.AdmissionServiceServer` with the generated requests and responses. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#routes-and-admission)) | pkg/wiring/wiring.go:68, pkg/wiring/wiring.go:71 |
| `simple.KindMutator` | Set the `Mutate` method as the `MutateFunc` of the kind's `appadapter.KindAdmission`. Move a check or default that depends only on the object to a Risor rule in the kind's `hooks` (`mutation`, `validation`), which Grafana runs without calling the plugin. Serve the rest with `appadapter.NewKindAdmissionAdapter`, a `KindAdmission` per kind with its `ValidateFunc` and `MutateFunc`, in `RunOpts.Handlers.Admission`; or implement `pluginproto.AdmissionServiceServer` with the generated requests and responses. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#routes-and-admission)) | pkg/wiring/wiring.go:29 |
| `simple.Validator` | Set its `ValidateFunc` in the kind's `appadapter.KindAdmission`. Move a check or default that depends only on the object to a Risor rule in the kind's `hooks` (`mutation`, `validation`), which Grafana runs without calling the plugin. Serve the rest with `appadapter.NewKindAdmissionAdapter`, a `KindAdmission` per kind with its `ValidateFunc` and `MutateFunc`, in `RunOpts.Handlers.Admission`; or implement `pluginproto.AdmissionServiceServer` with the generated requests and responses. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#routes-and-admission)) | pkg/wiring/wiring.go:71 |
| `backend.CheckHealthResult` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/main.go:23 |
| `backend.HealthStatusOk` (v0) | Set `RunOpts.Handlers.CheckHealth`. `plugin.CheckHealthHandlerFunc` adapts a function. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#apps-move-the-v2-handlers)) | pkg/main.go:23 |
| `backend/auth.GetEnv` (v0) | Declare application settings in CUE or Go and receive them in `Configure`. SDK clients load shared settings automatically. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:24 |
| `obj.GetStaticMetadata().Name` | `obj.GetName()` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/wiring/wiring.go:48 |
| `backend/auth.EnvVarAPIAccessRouterURL` (v0) | `github.com/grafana/grafana-plugin-sdk-go/v3/env.APIAccessRouterURL` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#where-things-moved)) | pkg/main.go:24 |

## Project files

| File | In v3 | Used at |
| --- | --- | --- |
| Requirements in go.mod | Require `github.com/grafana/grafana-plugin-sdk-go/v3` and `…/tools/v3` at the same version. Once nothing imports these modules, `go mod tidy` drops them; then check that the binary links none of them. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/README.md#4-check-the-result)) | go.mod:6, go.mod:7 |
| `manifestVersion` in the codegen config | Remove it: v3's codegen config is closed, so the field is an error. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:5 |
| `genCRDs` in the codegen config | Remove it: v3's codegen config is closed, so the field is an error. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:7 |
| `manifestFileName` in the codegen config | Replace it with `pluginManifestPath`, the path of plugin.api.json. Use `manifest --export-app-manifest` only for hosts that need app-sdk-manifest.json. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:8 |
| `goGenPath` in the codegen config | Not set: v3 writes Go code to `pkg/apis/` by default, where grafana-app-sdk wrote to `pkg/generated/`. Set `goGenPath: "pkg/generated/"` to keep the layout. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:10 |
| TypeScript types in the codegen config | Not set: grafana-app-sdk generated TypeScript types for each kind, and v3 generates them only with `tsEnabled: true`. With the Settings group, they go under a folder per group: update imports such as `generated/<kind>/<version>/` to `generated/<group>/<kind>/<version>/`. Set `tsEnabled: true` to keep the frontend's types. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:10 |
| Route `name` | Rename it to `operationId`. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/manifest.cue:21 |
| `scope` in a kind | Replace it with `clusterScoped: {}`. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/manifest.cue:30 |
| The kinds script in package.json | It runs the grafana-app-sdk CLI, which writes app-sdk imports. Run `go tool grafana-plugin-sdk generate --source kinds` instead. Use plugin.cue with a plugin root: move the API declarations into an apis map keyed by group, add id and server, and keep generation settings in config.cue. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | package.json:5 |
| Plugin API manifest | Legacy declarations can produce 1 API group. Run `grafana-plugin-sdk manifest --plugin-dir "src"` to create src/plugin.api.json, preserving the source files. This does not port Go handlers or CUE declarations. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#api-definitions-and-legacy-manifests)) | src/plugin.json:1 |
| The `manifest` root in CUE | v3 generates from a `plugin` root, with the plugin ID and the API group. migrate without --check writes plugin.cue, which refers to `manifest` for the kinds and access. Set `operatorState: true` on each kind that needs `status.operatorStates`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/plugin.cue:1 |

## Generated code

Regenerate these packages with `go tool grafana-plugin-sdk generate --source kinds`, after the codegen config changes above. Their uses of the source SDK are not listed.

- pkg/generated/gizmo/v1
- pkg/generated/manifestdata
- pkg/generated/widget/v1

These packages are generated from kinds the plugin does not define: they are outside the codegen config's `goGenPath`. A plugin generates code only for the kinds it hosts: delete them, and until the hosting app publishes a shared client, call those APIs with `resourceclient.NewSchemalessClient` and `resource.UntypedObject`. Their uses of the source SDK are not listed.

- pkg/copied
- pkg/other/v1

Delete these files after regenerating: v3 codegen does not write them. It writes `constants_gen.go` and `<app>_manifest_gen.go` in place of `constants.go` and `<app>_manifest.go`, and no codecs or `types.metadata.gen.ts`.

- pkg/generated/widget/v1/constants.go
- pkg/generated/widget/v1/widget_codec_gen.go
- src/generated/widget/v1/types.metadata.gen.ts
