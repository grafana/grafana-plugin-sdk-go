package tracerprovider

import (
	"context"
	"fmt"
	"strings"
	"time"

	jaegerpropagator "go.opentelemetry.io/contrib/propagators/jaeger"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	tracesdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// TracerProvider provides a tracer that can be used to instrument a plugin with tracing.
type TracerProvider interface {
	trace.TracerProvider

	// Shutdown performs cleanup operations to ensure the trace provider is disposed correctly.
	Shutdown(ctx context.Context) error
}

// noopTracerProvider is a TracerProvider that uses an no-op underlying trace provider.
type noopTracerProvider struct {
	trace.TracerProvider
}

// Shutdown does nothing and always returns nil.
func (noopTracerProvider) Shutdown(_ context.Context) error {
	return nil
}

// NewNoOpTracerProvider returns a new noopTracerProvider.
func NewNoOpTracerProvider() TracerProvider {
	return &noopTracerProvider{TracerProvider: noop.NewTracerProvider()}
}

// newOtelTracerProvider returns a new OpenTelemetry TracerProvider with default options, for the provided
// endpoint and with the provided custom attributes.
func newOtelTracerProvider(exp tracesdk.SpanExporter, sampler tracesdk.Sampler, customAttributes ...attribute.KeyValue) (*tracesdk.TracerProvider, error) {
	res, err := resource.New(
		context.Background(),
		resource.WithAttributes(customAttributes...),
		resource.WithProcessRuntimeDescription(),
		resource.WithTelemetrySDK(),
	)
	if err != nil {
		return nil, err
	}

	tp := tracesdk.NewTracerProvider(
		tracesdk.WithBatcher(exp),
		tracesdk.WithSampler(tracesdk.ParentBased(sampler)),
		tracesdk.WithResource(res),
	)
	return tp, nil
}

func newOtelExporter(address string) (tracesdk.SpanExporter, error) {
	// Same as Grafana core
	client := otlptracegrpc.NewClient(otlptracegrpc.WithEndpoint(address), otlptracegrpc.WithInsecure())
	return otlptrace.New(context.Background(), client)
}

// NewTracerProvider returns a new TracerProvider depending on the specified address.
// It returns a noopTracerProvider if the address is empty, otherwise it returns a new OpenTelemetry TracerProvider.
func NewTracerProvider(address string, samplerOpts SamplerOptions, attributes ...attribute.KeyValue) (TracerProvider, error) {
	if address == "" {
		return NewNoOpTracerProvider(), nil
	}
	exp, err := newOtelExporter(address)
	if err != nil {
		return nil, fmt.Errorf("new otel exporter: %w", err)
	}
	ready := false
	defer func() {
		if !ready {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = exp.Shutdown(ctx)
		}
	}()
	sampler, err := newOtelSampler(samplerOpts)
	if err != nil {
		return nil, fmt.Errorf("new otel SamplerType: %w", err)
	}
	tp, err := newOtelTracerProvider(exp, sampler, attributes...)
	if err != nil {
		return nil, err
	}

	ready = true
	return newProfilingTracerProvider(tp), nil
}

// NewTextMapPropagator takes a string-like value and returns the corresponding propagation.TextMapPropagator.
func NewTextMapPropagator(pf string) (propagation.TextMapPropagator, error) {
	var propagators []propagation.TextMapPropagator
	for propagatorString := range strings.SplitSeq(pf, ",") {
		switch PropagatorFormat(propagatorString) {
		case PropagatorFormatW3C:
			propagators = append(propagators, propagation.TraceContext{}, propagation.Baggage{})
		case PropagatorFormatJaeger:
			propagators = append(propagators, jaegerpropagator.Jaeger{})
		case "":
		default:
			return nil, fmt.Errorf("unsupported OpenTelemetry propagator: %q", propagatorString)
		}
	}
	switch len(propagators) {
	case 0:
		return propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}), nil
	case 1:
		return propagators[0], nil
	default:
		return propagation.NewCompositeTextMapPropagator(propagators...), nil
	}
}

// InitGlobalTracerProvider initializes the global trace provider and global text map propagator with the
// provided values. This function edits the global (process-wide) OTEL trace provider, use with care!
func InitGlobalTracerProvider(tp TracerProvider, propagator propagation.TextMapPropagator) {
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagator)
}

func InitializeForTestsWithPropagatorFormat(propagatorFormat string) (trace.Tracer, error) {
	exp := tracetest.NewInMemoryExporter()
	tp, _ := newOtelTracerProvider(exp, tracesdk.AlwaysSample())
	otel.SetTracerProvider(tp)

	propagator, err := NewTextMapPropagator(propagatorFormat)
	if err != nil {
		return nil, err
	}
	otel.SetTextMapPropagator(propagator)
	return tp.Tracer("test"), nil
}

func InitializeForTests() (trace.Tracer, error) {
	return InitializeForTestsWithPropagatorFormat("jaeger,w3c")
}
