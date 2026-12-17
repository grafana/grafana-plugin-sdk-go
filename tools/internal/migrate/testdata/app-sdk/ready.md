# Migration check: grafana-app-sdk to v3

**Ready to port**, with 5 uses to change by hand.

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md

## Imports

| Package | In v3 | Used at |
| --- | --- | --- |
| `github.com/grafana/grafana-app-sdk/k8s` | `github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#resource-clients)) | pkg/app/app.go:5 |
| `github.com/grafana/grafana-app-sdk/plugin` | `github.com/grafana/grafana-plugin-sdk-go/v3/plugin` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/app/app.go:6 |
| `github.com/grafana/grafana-app-sdk/resource` | `github.com/grafana/grafana-plugin-sdk-go/v3/resource` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:7, pkg/app/app_test.go:6 |

## Names

| Name | In v3 | Used at |
| --- | --- | --- |
| `GetStaticMetadata (any type)` | Use the `metav1.Object` methods, `resource.IdentifierOf` or `resource.FullIdentifierOf`, or `resource.Accessor(obj)`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:18 |
| `plugin.WithKubeConfig` | Call `grafanaclient.New`, then `resourceclient.NewClientRegistry`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#imports)) | pkg/app/app.go:19 |
| `resource.Kind.Read` | Objects are always JSON: use `resource.ReadJSON` and `resource.WriteJSON`. `resource.Kind` has only its `Schema`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:14 |
| `resource.KindEncodingJSON` | Objects are always JSON: use `resource.ReadJSON` and `resource.WriteJSON`. `resource.Kind` has only its `Schema`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app.go:14 |
| `resource.Store` | Use the generated `<Kind>Client` or `resourceclient.Client`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#objects-and-metadata)) | pkg/app/app_test.go:10 |
| `resource.NewTypedClient` | `github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient.NewTypedClient` ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#resource-clients)) | pkg/app/app.go:13 |
