// Package plugin runs generated v3 service handlers, health checks and named background
// runners. Run takes a Config and starts gRPC and runners, or only the selected runners.
// gRPC runs as a Grafana subprocess, as a server, or standalone for debugging.
// routes.NewRouteHandler adapts a standard HTTP handler to CallRoute.
package plugin
