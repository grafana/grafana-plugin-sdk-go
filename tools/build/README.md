# Reusable Mage build tools

This package includes standard mage targets useful in the build.

See: https://magefile.org/magefiles/.

These targets can be used in your plugin project by creating `Magefile.go` in the root of your project like the following:

```go
//+build mage

package main

import (
	// mage:import
	build "github.com/grafana/grafana-plugin-sdk-go/tools/v3/build"
)

// Default configures the default target.
var Default = build.BuildAll
```

https://magefile.org/importing/

Run `mage generate:kinds` before building. This runs `grafana-plugin-sdk generate --source kinds
--plugin-dir src` for apps using the version of the tools module in the plugin's `go.mod`.
It checks the CUE PluginManifest against `plugin.json` and writes `src/plugin.api.json`.
`Config.KindsPath` and `Config.PluginJSONPath` select other directories.

App backend builds validate the existing `plugin.api.json` before compilation.
To migrate an app without CUE, run `grafana-plugin-sdk manifest --plugin-dir src`,
adding `--app-manifest src/app-sdk-manifest.json` to import additional APIs.
For hosts that require an AppManifest, run `grafana-plugin-sdk manifest --plugin-dir src
--export-app-manifest` after generation and before bundling.
