package apiclient

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "github.com/grafana/grafana-plugin-sdk-go/v3/apiclient"

// tracer returns this package's tracer from the global TracerProvider. plugin.Serve sets the
// global provider from Grafana's environment; until then spans are no-ops.
func tracer() trace.Tracer {
	return otel.Tracer(tracerName)
}
