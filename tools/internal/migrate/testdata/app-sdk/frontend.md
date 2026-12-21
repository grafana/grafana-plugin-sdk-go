# Migration check: grafana-app-sdk to v3

**Ready to port.**

The app has no Go module: only its CUE sources and build scripts move. Generate with `go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> generate --source kinds`.

Follow the guide: https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md

In all: 0 uses with a one-to-one replacement, 7 uses to change by hand, and 0 generated packages to regenerate.

## Project files

| File | In v3 | Used at |
| --- | --- | --- |
| `manifestVersion` in the codegen config | Remove it: v3's codegen config is closed, so the field is an error. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:5 |
| `genCRDs` in the codegen config | Remove it: v3's codegen config is closed, so the field is an error. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:7 |
| `manifestFileName` in the codegen config | Replace it with `pluginManifestPath`, the path of plugin.api.json. Use `manifest --export-app-manifest` only for hosts that need app-sdk-manifest.json. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:8 |
| TypeScript types in the codegen config | Not set: grafana-app-sdk generated TypeScript types for each kind, and v3 generates them only with `tsEnabled: true`. With the Settings group, they go under a folder per group: update imports such as `generated/<kind>/<version>/` to `generated/<group>/<kind>/<version>/`. Set `tsEnabled: true` to keep the frontend's types. migrate without --check does this. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/config.cue:10 |
| The kinds script in package.json | It runs the grafana-app-sdk CLI, which writes app-sdk imports. Run `go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version> generate --source kinds` instead. Use plugin.cue with a plugin root: move the API declarations into an apis map keyed by group, add id and server, and keep generation settings in config.cue. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | package.json:4 |
| Plugin API manifest | Legacy declarations can produce 1 API group. Run `grafana-plugin-sdk manifest --plugin-dir "src"` to create src/plugin.api.json, preserving the source files. This does not port Go handlers or CUE declarations. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#api-definitions-and-legacy-manifests)) | src/plugin.json:1 |
| The `manifest` root in CUE | v3 generates from a `plugin` root, with the plugin ID and the API group. migrate without --check writes plugin.cue, which refers to `manifest` for the kinds and access. Set `operatorState: true` on each kind that needs `status.operatorStates`. ([guide](https://github.com/grafana/grafana-plugin-sdk-go/blob/v3/docs/migrating/from-app-sdk.md#kinds-and-code-generation)) | kinds/plugin.cue:1 |
