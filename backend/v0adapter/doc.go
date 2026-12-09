// Package v0adapter serves an app plugin's existing plugin protocol v2 handlers through plugin
// protocol v3, so an app can move to plugin.Run before rewriting them.
//
// [Wrap] wraps an app.App:
//
//   - CallResource handlers keep their paths. Grafana forwards calls to the app settings'
//     resources subresource (/apis/<pluginID>/v0alpha1/namespaces/<ns>/app/instance/resources/...)
//     to the plugin's v3 CallRoute, with the settings object as the route's parent. The adapter
//     serves those calls with the CallResource handler.
//   - CheckHealth handlers answer v3 health checks.
//
// Each handler gets a [PluginContext] rebuilt from the request: the namespace, and the app
// instance settings from the settings object and its decrypted secure values. The caller's
// identity is in the context (authlib types.AuthInfoFrom). There is no OrgID, and no
// GrafanaConfig.
//
// The request and response types mirror those of plugin-sdk v0's backend package, so handlers
// usually only change their import path. This package does not import v0 or the plugin protocol
// v2 protobuf, which cannot be linked into a v3 plugin.
//
// This package is EXPERIMENTAL and will change.
package v0adapter
