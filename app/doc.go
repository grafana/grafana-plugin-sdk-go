// Package app provides temporary AppManifest compatibility for grafana-app-sdk.
// Native declarations live in api. These conversions will move to app-sdk.
//
//go:generate go run ../internal/cmd/genalias -import github.com/grafana/grafana-plugin-sdk-go/v3/api -alias api -pkg app -out aliases_gen.go
package app
