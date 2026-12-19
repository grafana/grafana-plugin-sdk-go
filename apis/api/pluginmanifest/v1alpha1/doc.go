// Package v1alpha1 forwards to apis/app/pluginmanifest/v1alpha1.
// Deprecated: use github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/pluginmanifest/v1alpha1.
//
//go:generate go run ../../../../internal/cmd/genalias -import github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/pluginmanifest/v1alpha1 -alias migrated -pkg v1alpha1 -out aliases_gen.go
package v1alpha1
