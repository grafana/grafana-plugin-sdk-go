# Migration check: a frontend plugin to v3

**Ready to port.**

The plugin has no Go module and no CUE sources: only the APIs its plugin.json declares move, to plugin.api.json (see Project files).

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/README.md

In all: 0 uses with a one-to-one replacement, 3 uses to change by hand, and 0 generated packages to regenerate.

## Project files

| File | In v3 | Used at |
| --- | --- | --- |
| Proxy route with no URL | Grafana forwards a route with no `url` nowhere, and checks its `reqRole` and `reqAction` for no other call, such as the plugin's resources. migrate leaves it out of plugin.cue. Declare the route it stands for, or remove it from plugin.json. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#plugin-kinds)) | src/example-datasource/plugin.json:7 |
| Plugin kinds | Without `--check`, migrate writes `kinds/plugin.cue` with the app's `Settings` kind, in the group named by its ID, and the routes plugin.json declares. Describe the settings in its schema, then run `go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> generate --source kinds`, which writes `src/plugin.api.json`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#plugin-kinds)) | src/plugin.json:1 |
| Plugin kinds | Without `--check`, migrate writes `kinds/example-frontend-datasource/plugin.cue` with the data source's `DataSource` kind, in `example-frontend-datasource.datasource.grafana.app`, and the routes plugin.json declares. Describe the settings in its schema, then run `go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> generate --source kinds/example-frontend-datasource`, which writes `src/example-datasource/plugin.api.json`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-plugin-sdk-v0.md#plugin-kinds)) | src/example-datasource/plugin.json:1 |
