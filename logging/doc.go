// Package logging is the one logging package for v3 plugins.
//
// It is grafana-app-sdk's logging package: a Logger interface, an slog-backed SLogLogger, and FromContext
// and Context to carry a logger in a context.Context. From v0's backend/log it keeps:
//
//   - DefaultLogger and New write to stderr. Under Grafana's go-plugin client
//     they use FormatPlugin at debug level. Other processes use FormatText
//     at info level. GF_PLUGIN_LOG_LEVEL overrides the default level.
//   - The gRPC metadata helpers that carry contextual log attributes between Grafana and a plugin.
//
// It is EXPERIMENTAL and will change.
package logging
