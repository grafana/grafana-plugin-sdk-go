// Package v1alpha1 forwards the former manifest package to the app API group.
// Run grafana-plugin-sdk fix to update imports.
package v1alpha1

//go:generate go run ../../../../internal/cmd/genalias -import github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/v1alpha1 -alias app -pkg v1alpha1 -kind-prefix PluginManifest -out aliases_gen.go
