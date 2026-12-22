# Migration check: a frontend plugin to v3

**Ready to port.**

The plugin has no Go module and no CUE sources: only the APIs its plugin.json declares move, to plugin.api.json (see Project files).

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/README.md

In all: 0 uses with a one-to-one replacement, 2 uses to change by hand, and 0 generated packages to regenerate.

## Project files

| File | In v3 | Used at |
| --- | --- | --- |
| Plugin API manifest | Legacy declarations can produce 1 API group. Run `grafana-plugin-sdk manifest --plugin-dir "src"` to create src/plugin.api.json, preserving the source files. This does not port Go handlers or CUE declarations. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#api-definitions-and-legacy-manifests)) | src/plugin.json:1 |
| Included data source | `src/example-datasource/plugin.json` is a data source plugin of its own, and `manifest` converts only an app's plugin.json. Declare its DataSource kind, with its routes, in CUE, and generate its plugin.api.json. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#datasource-settings)) | src/example-datasource/plugin.json:1 |
