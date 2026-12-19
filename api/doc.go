// Package api forwards to app.
// Deprecated: use github.com/grafana/grafana-plugin-sdk-go/v3/app.
//
//go:generate go run ../internal/cmd/genalias -import github.com/grafana/grafana-plugin-sdk-go/v3/app -alias migrated -pkg api -out aliases_gen.go
package api
