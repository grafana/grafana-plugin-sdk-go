// Package v0adapter serves a plugin's existing v0 handlers through v3 ServeOpts, so a plugin
// can switch its entry point to v3 first and rewrite its handlers later.
//
// For each v3 call it rebuilds a v0 PluginContext from the request: the settings object, the
// namespace, and the user from the context. Only this package imports the v0 module
// (github.com/grafana/grafana-plugin-sdk-go); core v3 packages never do.
//
// This package is a placeholder in the v3 layout. It is EXPERIMENTAL and will change. The
// name is a placeholder.
package v0adapter
