// Package resource holds the resource types that apps and datasources share, such as
// resource.Kind and resource objects, built on apimachinery types.
//
// It moves here from grafana-app-sdk's resource package. Client implementations go to the
// k8s package, so core plugin code never imports client-go.
//
// This package is a placeholder in the v3 layout. It is EXPERIMENTAL and will change.
package resource
