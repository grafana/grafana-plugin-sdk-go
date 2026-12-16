# codegen

The `codegen` package (and its child packages) is responsible for all app-sdk code generation.

> Copied from [grafana-app-sdk](https://github.com/grafana/grafana-app-sdk) v0.65.0 (`codegen/`, without `codegen/config`).
> It still imports the app-sdk runtime packages (`app`, `resource`, `k8s`, ...), and the templates still emit
> app-sdk import paths, until those packages move into the v4 module. The CUE module path in `cuekind`
> (`github.com/grafana/grafana-app-sdk/codegen/cuekind`) is kept as is, so existing manifests keep loading.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/grafana/grafana-app-sdk/v0.63.7/docs/diagrams/codegen_dark.png">
  <source media="(prefers-color-scheme: light)" srcset="https://raw.githubusercontent.com/grafana/grafana-app-sdk/v0.63.7/docs/diagrams/codegen_light.png">
  <img alt="A diagram of how aspects of a kind are encapsulated" src="https://raw.githubusercontent.com/grafana/grafana-app-sdk/v0.63.7/docs/diagrams/codegen_light.png">
</picture>

To add new codegen functionality, you will need to add a jenny in `codegen/jennies`, and then add that jenny to a generator function for each source type (right now, only [cuekind/generators.go](cuekind/generators.go)).
If you create a new generator function, you will want to add usage of that function in the CLI in the `cmd/grafana-app-sdk` package.

To add a new available source type, create a package for that type and have it provide a `Parser` for `Kind` and `AppManifest`, as well as functions to return `JennyList` items for usage with the `Generator` type.
You can reference the `cuekind` package as an example.

## Full served OpenAPI

After generating the AppManifest, use `grafana-plugin-sdk write-openapi <manifest.json>
--api-version v1 -o openapi.json` to generate the complete served API for client generation.
This includes Grafana's built-in resource and generic routes, not just kind schemas.
See [OpenAPI generation](../../docs/openapi.md).
