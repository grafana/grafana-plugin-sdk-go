// Package app provides compatibility aliases for the manifest package.
//
// Deprecated: Use github.com/grafana/grafana-plugin-sdk-go/v3/manifest.
package app

//go:generate go run ../internal/cmd/genalias -import github.com/grafana/grafana-plugin-sdk-go/v3/manifest -pkg app -out aliases_gen.go
