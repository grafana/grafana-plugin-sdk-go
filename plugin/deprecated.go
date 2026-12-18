package plugin

import pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"

// Old names, kept so that go fix -inline ./... and grafana-plugin-sdk fix move callers to the
// new ones. They are removed in a later alpha release. Signatures use the new names, so that
// go fix in this repository has nothing to rewrite here.

// HealthCheckHandler is the old name of [pluginproto.HealthServiceServer].
//
// Deprecated: Use [pluginproto.HealthServiceServer].
//
//go:fix inline
type HealthCheckHandler = pluginproto.HealthServiceServer
