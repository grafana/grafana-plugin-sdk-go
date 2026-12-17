package plugin

import pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"

// Old names, kept so that go fix -inline ./... and grafana-plugin-sdk migrate --from v3 move callers to the
// new ones. They are removed in a later alpha release. Signatures use the new names, so that
// go fix in this repository has nothing to rewrite here.

// ServeOpts is the old name of [Config].
//
// Deprecated: Use [Config].
//
//go:fix inline
type ServeOpts = Config

// Serve calls [RunConfig].
//
// Deprecated: Use [Run] or [RunConfig]. go fix -inline rewrites a call to Serve as RunConfig.
//
//go:fix inline
func Serve(opts Config) error { return RunConfig(opts) }

// HealthCheckHandler is the old name of [pluginproto.HealthServiceServer].
//
// Deprecated: Use [pluginproto.HealthServiceServer].
//
//go:fix inline
type HealthCheckHandler = pluginproto.HealthServiceServer
