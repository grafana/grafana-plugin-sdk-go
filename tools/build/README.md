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

`mage generate:kinds` generates the code for the kinds in `kinds` and, for an app plugin, writes the CUE
PluginManifest to `src/plugin.api.json`, checking it against plugin.json first, and for a plugin with one
API also `src/app-sdk-manifest.json`, which Grafana reads until it loads `plugin.api.json`. It runs `grafana-plugin-sdk generate --source kinds
--plugin-dir src` at the version of the tools module in the plugin's `go.mod`.
`Config.KindsPath` and `Config.PluginJSONPath` select other directories.

App backend builds create a missing `src/plugin.api.json` or validate an existing
one against `src/plugin.json` before compilation. Builds never rewrite an
existing file; `mage generate:kinds` does. `Config.PluginJSONPath` selects a different directory.

Set `Config.AppManifestFiles` in your before-build callback to append generated
AppManifest files during initial creation, for example
`[]string{"src/app-sdk-manifest.json"}`. Generate those files first. They remain
on disk for older consumers.

For frontend packaging, run `grafana-plugin-sdk manifest --plugin-dir src`
before bundling, adding `--app-manifest src/app-sdk-manifest.json` when needed.
This uses the same step as the Mage targets. Derivation currently supports app
plugins only; other plugin types retain their existing build behavior.
