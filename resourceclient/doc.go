/*
Package resourceclient provides resource clients, typed and namespaced wrappers, and a shared client registry
for Grafana's Kubernetes-shaped APIs under /apis.

The clients send plain HTTP requests through an APIClient. In a plugin, that is the client from
grafanaclient.New, which handles token exchange and the audience of each request.
Resource change events are not delivered to apps yet.

# Instrumentation

## Metrics

The clients count requests and their durations, by status code, verb, kind and subresource. The metrics
are registered with prometheus.DefaultRegisterer, which the plugin's CollectMetrics serves.

## Traces

Spans are generated for all requests, regardless of the client used, and the trace context is propagated
in the request headers with the global OpenTelemetry propagator.
Tracing uses OpenTelemetry: spans come from the global TracerProvider, which plugin.Run configures.
Spans attributes follow the semantic conventions for HTTP spans set by the
OpenTelemetry Semantic Conventions for HTTP Spans: https://github.com/open-telemetry/semantic-conventions/blob/098db1ca510da01fe941f6c6308aad5000def910/docs/http/http-spans.md.
*/
package resourceclient
