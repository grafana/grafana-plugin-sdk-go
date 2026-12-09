// Package k8s holds the Kubernetes runtime pieces of v3: resource clients, the operator and
// the simple app runner, from grafana-app-sdk's k8s, operator and simple packages.
//
// Core packages never import it, so a plugin that does not talk to Kubernetes does not link
// client-go. The package name is a placeholder.
//
// This package is a placeholder in the v3 layout. It is EXPERIMENTAL and will change.
package k8s
