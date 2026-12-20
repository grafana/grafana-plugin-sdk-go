// Package app is a stub of grafana-app-sdk's app package.
package app

// Manifest is an app manifest.
type Manifest struct{}

// CustomRouteRequest is a custom route request.
type CustomRouteRequest struct{ Path string }

// CustomRouteResponseWriter writes a custom route response.
type CustomRouteResponseWriter interface{ Write([]byte) (int, error) }
