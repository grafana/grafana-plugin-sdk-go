// Package plugin is the entry point for v3 plugins: Run serves an App to Grafana over the
// grafana.plugin.v3 services, as a go-plugin subprocess, in server mode, or standalone when
// debugging. It serves no plugin protocol v2 services and does not link their protobuf.
//
// It is grafana-app-sdk's plugin package (v0.65.0), moved here under the same name, without
// the options that served v0 handlers (WithAppFunc, WithManageOpts).
//
// It is EXPERIMENTAL and will change.
package plugin
