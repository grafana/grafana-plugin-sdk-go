package apiclient

import (
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

var (
	tracer    trace.Tracer
	tracerMux sync.RWMutex
)

// SetTracer sets the tracer used for generating spans for this package
func SetTracer(t trace.Tracer) {
	tracerMux.Lock()
	defer tracerMux.Unlock()
	tracer = t
}

// GetTracer returns the trace.Tracer set by SetTracer, or a tracer generated from
// otel.GetTracerProvider().Tracer("github.com/grafana/grafana-plugin-sdk-go/v3/apiclient") if none has been set.
func GetTracer() trace.Tracer {
	tracerMux.RLock()
	t := tracer
	tracerMux.RUnlock()
	if t != nil {
		return t
	}

	tracerMux.Lock()
	defer tracerMux.Unlock()
	if tracer == nil {
		tracer = otel.GetTracerProvider().Tracer("github.com/grafana/grafana-plugin-sdk-go/v3/apiclient")
	}
	return tracer
}
