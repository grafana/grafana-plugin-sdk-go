// Package plugin is the entry point for v3 plugins: plugin.Run(provider) serves every app,
// datasources included, as a go-plugin subprocess or in server mode.
//
// It moves here from grafana-app-sdk's plugin package. Options that need Kubernetes live in
// the k8s package instead.
//
// This package is a placeholder in the v3 layout. It is EXPERIMENTAL and will change.
package plugin
