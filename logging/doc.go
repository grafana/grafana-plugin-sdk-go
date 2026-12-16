// Package logging is the one logging package for v3 plugins.
//
// It is grafana-app-sdk's logging package: a Logger interface, an slog-backed SLogLogger, and FromContext
// and Context to carry a logger in a context.Context. From v0's backend/log it keeps:
//
//   - DefaultLogger writes FormatPlugin to stderr, the hclog-style JSON that Grafana reads from a plugin
//     process, at the level in GF_PLUGIN_LOG_LEVEL.
//   - The gRPC metadata helpers that carry contextual log attributes between Grafana and a plugin.
//
// It is EXPERIMENTAL and will change.
package logging
