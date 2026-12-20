// Package plugin runs generated v3 service handlers, health checks and named background
// runners. Call plugin.Run(Configure) with a function that accepts the generated
// manifestdata.Config, a Go config struct or plugin.StandardConfig and returns (plugin.RunOpts, error).
// Run loads and validates the settings before calling Configure. RunOpts.Run
// starts a plugin from options the caller has already built.
// Both start gRPC and runners, or only the selected runners.
// gRPC runs as a Grafana subprocess, as a server, or standalone for debugging.
// routes.NewHandler adapts a standard HTTP handler to CallRoute.
// ManageInstances caches handlers and shared dependencies by parent resource revision.
//
// API requests must specify group and version in their admission kind, conversion
// target, route identity, and any resource parent. Queries require a resource parent.
// Missing values return gRPC InvalidArgument before handlers run, including in local
// development. Process-wide metrics and resource-less health checks are exempt.
package plugin
