// Package plugin serves generated v3 service handlers, health checks and named background
// runners. Serve takes explicit ServeOpts and runs as a Grafana subprocess, as a server,
// or standalone for debugging. routes.NewRouteHandler adapts a standard HTTP handler to CallRoute.
// NewAPIClient builds an outbound Grafana client when a plugin needs one.
package plugin
