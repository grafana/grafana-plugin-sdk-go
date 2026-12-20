// Package env forwards launch names to config/env.
//
// Deprecated: use github.com/grafana/grafana-plugin-sdk-go/v3/config/env.
package env

//go:generate go run ../internal/cmd/genalias -import github.com/grafana/grafana-plugin-sdk-go/v3/config/env -pkg env -out aliases_gen.go
