// Package middleware holds the [backend.HandlerMiddleware] implementations that link more than
// package backend does: [NewMetrics] (Prometheus) and [NewAlertForwarder] (the outbound HTTP
// client in package httpclient). Chain them with [backend.HandlerFromMiddlewares], next to
// backend's own logger, tracing and error source middlewares.
//
// Plugins served by plugin.Run already get request metrics and traces from its gRPC interceptors.
package middleware
