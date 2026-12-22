// Package v1alpha1 is the old path of package apis/apps/v1alpha1, from when the
// PluginManifest API group was app.grafana.app.
//
// Deprecated: Use [github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1], which has the
// same names. go tool grafana-plugin-sdk fix ./... moves callers to it. This package is removed in
// a later alpha release.
package v1alpha1

//go:generate go run ../../../internal/cmd/genalias -import github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1 -alias appsv1alpha1 -pkg v1alpha1 -out aliases_gen.go
