package devserver

import (
	"context"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdkresource "go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.25.0"
	"go.opentelemetry.io/otel/trace"
	collectortrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/stats"
)

// Each request the dev server makes on the plugin is a trace, as Grafana's would be: the dev
// server starts a span for the request, the gRPC client span is its child, and the trace context
// goes to the plugin in the call's metadata. The plugin sends its spans over OTLP to the dev
// server's trace receiver (see WithTraceAddress and PluginEnv), which keeps those of the dev
// server's own traces, in memory:
//
//	GET /api/traces        the recent traces, newest first
//	GET /api/traces/{id}   a trace's spans
//
// Responses to /apis and /api/… calls carry the trace ID in a Trace-Id header.

// DefaultTraceAddress is where the dev server receives the plugin's traces over OTLP gRPC.
const DefaultTraceAddress = "localhost:7703"

// traceIDHeader is the response header with a request's trace ID.
const traceIDHeader = "Trace-Id"

// devServerService is the service name of the dev server's spans, which stand in for Grafana's.
const devServerService = "grafana (dev server)"

const (
	// maxTraces bounds the traces kept; the oldest go first.
	maxTraces = 200
	// maxTraceSpans bounds the spans kept for one trace.
	maxTraceSpans = 2000
)

// WithTraceAddress receives the plugin's traces over OTLP gRPC at address, a loopback address,
// while Run serves. The plugin sends them there when GF_INSTANCE_OTLP_ADDRESS names it.
func WithTraceAddress(address string) Option {
	return func(s *Server) { s.traceAddress = address }
}

// traceSpan is one span of a trace, from the dev server or the plugin.
type traceSpan struct {
	TraceID      string `json:"traceId"`
	SpanID       string `json:"spanId"`
	ParentSpanID string `json:"parentSpanId,omitempty"`
	Name         string `json:"name"`
	// Service is the service that sent the span: the plugin's ID, or the dev server.
	Service string `json:"service"`
	// Kind is server, client, internal, producer or consumer.
	Kind string `json:"kind,omitempty"`
	// StartUS and EndUS are Unix times in microseconds, which JavaScript numbers hold exactly.
	StartUS int64 `json:"startUs"`
	EndUS   int64 `json:"endUs"`
	// Status is "error", "ok", or empty when it is not set.
	Status        string         `json:"status,omitempty"`
	StatusMessage string         `json:"statusMessage,omitempty"`
	Attributes    map[string]any `json:"attributes,omitempty"`
	Events        []traceEvent   `json:"events,omitempty"`
}

// traceEvent is an event in a span.
type traceEvent struct {
	Name       string         `json:"name"`
	TimeUS     int64          `json:"timeUs"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// traceSummary describes a trace in the list of traces.
type traceSummary struct {
	TraceID string `json:"traceId"`
	// Name is the root span's name: the request.
	Name       string   `json:"name"`
	StartUS    int64    `json:"startUs"`
	DurationUS int64    `json:"durationUs"`
	Spans      int      `json:"spans"`
	Services   []string `json:"services"`
	Error      bool     `json:"error,omitempty"`
}

// storedTrace is a trace the dev server started.
type storedTrace struct {
	id    string
	name  string
	start time.Time
	spans []traceSpan
}

// traceStore keeps the spans of the traces the dev server started. Spans of other traces, such as
// those of the plugin's own background work, are dropped.
type traceStore struct {
	mu     sync.Mutex
	traces map[string]*storedTrace
	// order holds the trace IDs, oldest first.
	order []string
}

func newTraceStore() *traceStore {
	return &traceStore{traces: map[string]*storedTrace{}}
}

// begin keeps the spans of trace id from now on.
func (t *traceStore) begin(id, name string, start time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.traces[id]; ok {
		return
	}
	t.traces[id] = &storedTrace{id: id, name: name, start: start}
	t.order = append(t.order, id)
	for len(t.order) > maxTraces {
		delete(t.traces, t.order[0])
		t.order = t.order[1:]
	}
}

// add keeps spans of the traces begun.
func (t *traceStore) add(spans ...traceSpan) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, span := range spans {
		if tr, ok := t.traces[span.TraceID]; ok && len(tr.spans) < maxTraceSpans {
			if span.ParentSpanID == "" {
				tr.name = span.Name
			}
			tr.spans = append(tr.spans, span)
		}
	}
}

// get returns the spans of trace id, ordered by start time.
func (t *traceStore) get(id string) ([]traceSpan, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tr, ok := t.traces[id]
	if !ok {
		return nil, false
	}
	spans := slices.Clone(tr.spans)
	slices.SortStableFunc(spans, func(a, b traceSpan) int { return int(a.StartUS - b.StartUS) })
	return spans, true
}

// list summarizes the traces, newest first.
func (t *traceStore) list() []traceSummary {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]traceSummary, 0, len(t.order))
	for _, id := range slices.Backward(t.order) {
		tr := t.traces[id]
		sum := traceSummary{TraceID: id, Name: tr.name, StartUS: tr.start.UnixMicro(), Spans: len(tr.spans), Services: []string{}}
		end := sum.StartUS
		for _, span := range tr.spans {
			sum.StartUS = min(sum.StartUS, span.StartUS)
			end = max(end, span.EndUS)
			if span.Status == "error" {
				sum.Error = true
			}
			if !slices.Contains(sum.Services, span.Service) {
				sum.Services = append(sum.Services, span.Service)
			}
		}
		sum.DurationUS = end - sum.StartUS
		out = append(out, sum)
	}
	return out
}

// devServerTracer is the dev server's tracer instrumentation scope.
const devServerTracer = "github.com/grafana/grafana-plugin-sdk-go/tools/v3/devserver"

// newTracerProvider returns the dev server's tracer provider, which keeps its spans in store. It
// is not the global provider: the dev server's process is not the plugin's.
func newTracerProvider(store *traceStore) *sdktrace.TracerProvider {
	return sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithSpanProcessor(storeProcessor{store}),
		sdktrace.WithResource(sdkresource.NewSchemaless(semconv.ServiceName(devServerService))),
	)
}

// grpcTracing is the dial option that makes a client span for each call to the plugin, and sends
// the trace context with it. Health polls of the status bar are not traced.
func grpcTracing(tp trace.TracerProvider) grpc.DialOption {
	return grpc.WithStatsHandler(otelgrpc.NewClientHandler(
		otelgrpc.WithTracerProvider(tp),
		otelgrpc.WithPropagators(propagation.TraceContext{}),
		otelgrpc.WithFilter(func(info *stats.RPCTagInfo) bool {
			return !strings.HasPrefix(info.FullMethodName, "/grpc.health.v1.Health/")
		}),
	))
}

// storeProcessor keeps the dev server's spans in a traceStore. A root span from the dev server's
// own tracer begins a trace.
type storeProcessor struct{ store *traceStore }

func (p storeProcessor) OnStart(_ context.Context, s sdktrace.ReadWriteSpan) {
	if !s.Parent().IsValid() && s.InstrumentationScope().Name == devServerTracer {
		p.store.begin(s.SpanContext().TraceID().String(), s.Name(), s.StartTime())
	}
}

func (p storeProcessor) OnEnd(s sdktrace.ReadOnlySpan) {
	span := traceSpan{
		TraceID:    s.SpanContext().TraceID().String(),
		SpanID:     s.SpanContext().SpanID().String(),
		Name:       s.Name(),
		Service:    devServerService,
		Kind:       spanKindName(s.SpanKind().String()),
		StartUS:    s.StartTime().UnixMicro(),
		EndUS:      s.EndTime().UnixMicro(),
		Attributes: attributeMap(s.Attributes()),
	}
	if s.Parent().IsValid() {
		span.ParentSpanID = s.Parent().SpanID().String()
	}
	switch s.Status().Code {
	case codes.Error:
		span.Status, span.StatusMessage = "error", s.Status().Description
	case codes.Ok:
		span.Status = "ok"
	}
	for _, e := range s.Events() {
		span.Events = append(span.Events, traceEvent{Name: e.Name, TimeUS: e.Time.UnixMicro(), Attributes: attributeMap(e.Attributes)})
	}
	p.store.add(span)
}

func (storeProcessor) Shutdown(context.Context) error   { return nil }
func (storeProcessor) ForceFlush(context.Context) error { return nil }

func attributeMap(attrs []attribute.KeyValue) map[string]any {
	if len(attrs) == 0 {
		return nil
	}
	m := make(map[string]any, len(attrs))
	for _, a := range attrs {
		m[string(a.Key)] = a.Value.AsInterface()
	}
	return m
}

// spanKindName is the lowercase name of a span kind, without a SPAN_KIND_ prefix.
func spanKindName(kind string) string {
	kind = strings.ToLower(strings.TrimPrefix(kind, "SPAN_KIND_"))
	if kind == "unspecified" {
		return ""
	}
	return kind
}

// traceReceiver is an OTLP gRPC trace service that keeps the plugin's spans in a traceStore.
type traceReceiver struct {
	collectortrace.UnimplementedTraceServiceServer
	store *traceStore
}

func (r traceReceiver) Export(_ context.Context, req *collectortrace.ExportTraceServiceRequest) (*collectortrace.ExportTraceServiceResponse, error) {
	for _, rs := range req.GetResourceSpans() {
		service := "plugin"
		for _, kv := range rs.GetResource().GetAttributes() {
			if kv.GetKey() == string(semconv.ServiceNameKey) && kv.GetValue().GetStringValue() != "" {
				service = kv.GetValue().GetStringValue()
			}
		}
		for _, ss := range rs.GetScopeSpans() {
			for _, s := range ss.GetSpans() {
				r.store.add(otlpSpan(service, s))
			}
		}
	}
	return &collectortrace.ExportTraceServiceResponse{}, nil
}

func otlpSpan(service string, s *tracepb.Span) traceSpan {
	span := traceSpan{
		TraceID:    hex.EncodeToString(s.GetTraceId()),
		SpanID:     hex.EncodeToString(s.GetSpanId()),
		Name:       s.GetName(),
		Service:    service,
		Kind:       spanKindName(s.GetKind().String()),
		StartUS:    int64(s.GetStartTimeUnixNano() / 1000), //nolint:gosec // Unix nanoseconds fit in int64 until 2262
		EndUS:      int64(s.GetEndTimeUnixNano() / 1000),   //nolint:gosec // as above
		Attributes: otlpAttributes(s.GetAttributes()),
	}
	if len(s.GetParentSpanId()) > 0 {
		span.ParentSpanID = hex.EncodeToString(s.GetParentSpanId())
	}
	switch s.GetStatus().GetCode() {
	case tracepb.Status_STATUS_CODE_ERROR:
		span.Status, span.StatusMessage = "error", s.GetStatus().GetMessage()
	case tracepb.Status_STATUS_CODE_OK:
		span.Status = "ok"
	}
	for _, e := range s.GetEvents() {
		span.Events = append(span.Events, traceEvent{Name: e.GetName(), TimeUS: int64(e.GetTimeUnixNano() / 1000), Attributes: otlpAttributes(e.GetAttributes())}) //nolint:gosec // as above
	}
	return span
}

func otlpAttributes(attrs []*commonpb.KeyValue) map[string]any {
	if len(attrs) == 0 {
		return nil
	}
	m := make(map[string]any, len(attrs))
	for _, kv := range attrs {
		m[kv.GetKey()] = otlpValue(kv.GetValue())
	}
	return m
}

func otlpValue(v *commonpb.AnyValue) any {
	switch v.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return v.GetStringValue()
	case *commonpb.AnyValue_BoolValue:
		return v.GetBoolValue()
	case *commonpb.AnyValue_IntValue:
		return v.GetIntValue()
	case *commonpb.AnyValue_DoubleValue:
		return v.GetDoubleValue()
	case *commonpb.AnyValue_ArrayValue:
		values := []any{}
		for _, e := range v.GetArrayValue().GetValues() {
			values = append(values, otlpValue(e))
		}
		return values
	case *commonpb.AnyValue_KvlistValue:
		return otlpAttributes(v.GetKvlistValue().GetValues())
	case *commonpb.AnyValue_BytesValue:
		return hex.EncodeToString(v.GetBytesValue())
	}
	return nil
}

// serveTraces receives the plugin's traces at s.traceAddress until ctx is done.
func (s *Server) serveTraces(ctx context.Context) error {
	if err := CheckLoopback(s.traceAddress); err != nil {
		return fmt.Errorf("trace address: %w", err)
	}
	listener, err := net.Listen("tcp", s.traceAddress)
	if err != nil {
		return fmt.Errorf("trace address: %w", err)
	}
	return s.receiveTraces(ctx, listener)
}

// receiveTraces receives OTLP traces on listener until ctx is done.
func (s *Server) receiveTraces(ctx context.Context, listener net.Listener) error {
	server := grpc.NewServer()
	collectortrace.RegisterTraceServiceServer(server, traceReceiver{store: s.traces})
	go func() {
		<-ctx.Done()
		server.GracefulStop()
	}()
	return server.Serve(listener)
}

// traced starts a trace for each request to next, named for the request, and sends its ID in
// the Trace-Id header. A handler can rename the span once it knows what the request calls.
func (s *Server) traced(next http.HandlerFunc) http.HandlerFunc {
	tracer := s.tracerProvider.Tracer(devServerTracer)
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, span := tracer.Start(r.Context(), r.Method+" "+r.URL.Path, trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(semconv.HTTPRequestMethodKey.String(r.Method), semconv.URLPath(r.URL.Path)))
		defer span.End()
		w.Header().Set(traceIDHeader, span.SpanContext().TraceID().String())
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next(rec, r.WithContext(ctx))
		span.SetAttributes(semconv.HTTPResponseStatusCode(rec.code))
		if rec.code >= http.StatusInternalServerError {
			span.SetStatus(codes.Error, http.StatusText(rec.code))
		}
	}
}

// statusRecorder records the status code a handler writes.
type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

// Flush flushes the response, for streamed responses.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap returns the response writer, for http.ResponseController.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// markCall names the request's span for the request it resolved to, and records its error.
func markCall(ctx context.Context, name string, err error) {
	span := trace.SpanFromContext(ctx)
	if name != "" {
		span.SetName(name)
	}
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
	}
}

func (s *Server) handleTraces(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"traces": s.traces.list(), "receiving": s.traceAddress})
}

func (s *Server) handleTrace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	spans, ok := s.traces.get(id)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Errorf("no trace %q: the dev server keeps the last %d", id, maxTraces))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"traceId": id, "spans": spans})
}
