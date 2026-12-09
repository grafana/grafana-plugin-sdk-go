// Package tools is the root of the v3 build tooling module,
// github.com/grafana/grafana-plugin-sdk-go/tools/v3.
//
// Plugins use this module from their magefiles (or a CLI), never from plugin code, so build
// tooling stays out of a plugin binary's module graph. It holds:
//
//   - build: the standard mage targets for building plugins.
//   - e2e/mage: the mage targets for end-to-end test fixtures.
//   - codegen: kind and app manifest code generation from CUE (codegen/cuekind), copied
//     from grafana-app-sdk v0.65.0.
//
// The plugin CLI from grafana-app-sdk moves here too.
package tools
