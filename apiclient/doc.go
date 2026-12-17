// Package apiclient is the old name of package resourceclient.
//
// Deprecated: Use [github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient], which has the
// same names. go fix -inline ./... moves callers to it. This package is removed in a later
// alpha release.
package apiclient

//go:generate go run ../internal/cmd/genalias -import github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient -pkg apiclient -out aliases_gen.go
