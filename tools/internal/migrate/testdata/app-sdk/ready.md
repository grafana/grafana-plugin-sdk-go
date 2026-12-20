# Migration check: grafana-app-sdk to v3

**Ready to port.**

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md

In all: 8 uses with a one-to-one replacement, 8 uses to change by hand, and 0 generated packages to regenerate.

## Imports

| Package | In v3 | Used at |
| --- | --- | --- |
| `github.com/grafana/grafana-app-sdk/k8s` | `github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#resource-clients)) | pkg/app/app.go:5 |
| `github.com/grafana/grafana-app-sdk/plugin` | `github.com/grafana/grafana-plugin-sdk-go/v3/plugin` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/app/app.go:6 |
| `github.com/grafana/grafana-app-sdk/resource` | `github.com/grafana/grafana-plugin-sdk-go/v3/resource` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:7, pkg/app/app_test.go:6 |

## Names

| Name | In v3 | Used at |
| --- | --- | --- |
| `obj.GetStaticMetadata` | Use the `metav1.Object` methods, `resource.IdentifierOf` or `resource.FullIdentifierOf`, or `resource.Accessor(obj)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:18 |
| `k8s.NewClientRegistry` | Pass the client from `grafanaclient.New`: `resourceclient.NewClientRegistry(client, resourceclient.DefaultClientConfig())`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#resource-clients)) | pkg/app/app.go:12 |
| `plugin.Run` | Call `plugin.Run(Configure)`, where `Configure` takes a generated or hand-written config struct or `plugin.StandardConfig` and returns `(plugin.RunOpts, error)`. Set `RunOpts.Manifest` from `manifestdata.LocalPluginManifest()` or load the JSON manifest. Use `WithPartialRoutes(report)` when loading to omit invalid routes with diagnostics. Set Server true for handlers and match Runnables to the declared tasks. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#what-changes)) | pkg/app/app.go:21 |
| `plugin.WithKubeConfig` | Call `grafanaclient.New`, then `resourceclient.NewClientRegistry`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/app/app.go:21 |
| `resource.Kind.Read` | Objects are always JSON: use `resource.ReadJSON` and `resource.WriteJSON`. `resource.Kind` has only its `Schema`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:14 |
| `resource.KindEncodingJSON` | Objects are always JSON: use `resource.ReadJSON` and `resource.WriteJSON`. `resource.Kind` has only its `Schema`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:14 |
| `resource.Store` | Use the generated `<Kind>Client` or `resourceclient.Client`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app_test.go:10 |
| `obj.GetStaticMetadata().Identifier()` | `resource.IdentifierOf(obj)` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:20 |
| `obj.GetStaticMetadata().Identifier().Namespace` | `obj.GetNamespace()` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:19 |
| `obj.GetStaticMetadata().Name` | `obj.GetName()` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:19 |
| `resource.NewTypedClient` | `github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient.NewTypedClient` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#resource-clients)) | pkg/app/app.go:13 |

## Project files

| File | In v3 | Used at |
| --- | --- | --- |
| Requirements in go.mod | Require `github.com/grafana/grafana-plugin-sdk-go/v3` and `…/tools/v3` at the same version. Once nothing imports these modules, `go mod tidy` drops them; then check that the binary links none of them. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/README.md#4-check-the-result)) | go.mod:5 |
