// Package pluginv3 is the old import path of the grafana.plugin.v3 protocol types.
//
// Deprecated: Use [github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin], package
// pluginproto. go fix -inline ./... moves callers to it, except for variables such as the
// service descriptors, which it cannot inline. This package is removed in a later alpha release.
package pluginv3

//go:generate go run ../../internal/cmd/genalias -import github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin -alias pluginproto -pkg pluginv3 -out aliases_gen.go
