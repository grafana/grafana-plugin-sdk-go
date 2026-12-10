/*
Package apiclient contains an implementation of the resource.Client, resource.SchemalessClient, and resource.ClientGenerator
interfaces for an API server that serves Kubernetes-style APIs under /apis, such as Grafana's.

The clients send plain HTTP requests through an APIClient. In a plugin, that is the client from
plugin.NewAPIClient (an experimental/grafanaclient.Client), which handles token exchange and the
audience of each request. The package does not use k8s.io/client-go, and does not expose the Kubernetes
watch API: change events are meant to reach apps through a resourcebus client (see the resourcebus
package), which does not exist yet.

# Instrumentation

## Metrics

The clients count requests and their durations, by status code, verb, kind and subresource. The metrics
are registered with prometheus.DefaultRegisterer, which the plugin's CollectMetrics serves.

## Traces

Spans are generated for all requests, regardless of the client used, and the trace context is propagated
in the request headers with the global OpenTelemetry propagator.
Tracing uses OpenTelemetry, and the Tracer used can be set with apiclient.SetTracer (by default, the global Tracer is used).
Spans attributes follow the semantic conventions for HTTP spans set by the
OpenTelemetry Semantic Conventions for HTTP Spans: https://github.com/open-telemetry/semantic-conventions/blob/098db1ca510da01fe941f6c6308aad5000def910/docs/http/http-spans.md.
*/
package apiclient
