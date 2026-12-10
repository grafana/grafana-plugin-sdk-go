package middleware_test

import (
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/middleware"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

type queryLog struct {
	logging.Logger
	attrs    []any
	messages []string
}

func (l *queryLog) With(args ...any) logging.Logger            { l.attrs = append(l.attrs, args...); return l }
func (l *queryLog) WithContext(context.Context) logging.Logger { return l }
func (l *queryLog) Debug(msg string, _ ...any)                 { l.messages = append(l.messages, msg) }
func (l *queryLog) Error(msg string, _ ...any)                 { l.messages = append(l.messages, msg) }
func (l *queryLog) Info(msg string, _ ...any)                  { l.messages = append(l.messages, msg) }

func (l *queryLog) Warn(msg string, _ ...any) { l.messages = append(l.messages, msg) }

func TestChunkedQueryInstrumentation(t *testing.T) {
	downstream := backend.DownstreamError(errors.New("query failed"))
	for _, tc := range []struct {
		name           string
		errors         []error
		terminal       error
		status, source string
	}{
		{name: "success", status: "ok", source: "plugin"},
		{name: "partial failure", errors: []error{downstream}, status: "error", source: "downstream"},
		{name: "mixed sources", errors: []error{downstream, errors.New("plugin failure")}, status: "error", source: "plugin"},
		{name: "terminal failure", terminal: downstream, status: "error", source: "downstream"},
		{name: "canceled", terminal: context.Canceled, status: "cancelled", source: "downstream"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			registry := prometheus.NewRegistry()
			spans := tracetest.NewSpanRecorder()
			setTracerProvider(t, sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
			logger := &queryLog{Logger: &logging.NoOpLogger{}}
			plugin := backend.Handlers{QueryChunkedDataHandler: backend.QueryChunkedDataHandlerFunc(func(ctx context.Context, _ *backend.QueryChunkedDataRequest, w backend.ChunkedDataWriter) error {
				for i, err := range tc.errors {
					require.NoError(t, w.WriteError(ctx, []string{"A", "B"}[i], backend.StatusBadRequest, err))
				}
				return tc.terminal
			})}
			chain, err := backend.HandlerFromMiddlewares(plugin, backend.NewTracingMiddleware(), middleware.NewMetrics(registry, "test", false), backend.NewLoggerMiddleware(nil), backend.NewErrorSourceMiddleware())
			require.NoError(t, err)
			ctx := logging.Context(t.Context(), logger)
			writes := 0
			sink := backend.NewChunkedDataWriter(backend.DataFrameFormat_JSON, func(c *pluginv3.QueryChunkedDataResponse) error { writes++; return nil })
			err = chain.QueryChunkedData(ctx, &backend.QueryChunkedDataRequest{PluginContext: backend.PluginContext{PluginID: "test-plugin"}}, sink)
			require.ErrorIs(t, err, tc.terminal)
			require.Equal(t, len(tc.errors), writes)
			metrics, err := registry.Gather()
			require.NoError(t, err)
			require.Len(t, metrics, 1)
			require.Len(t, metrics[0].Metric, 1)
			metric := metrics[0].Metric[0]
			require.Equal(t, 1.0, metric.GetCounter().GetValue())
			labels := map[string]string{}
			for _, l := range metric.Label {
				labels[l.GetName()] = l.GetValue()
			}
			require.Equal(t, map[string]string{"endpoint": string(backend.EndpointQueryChunkedData), "status": tc.status, "status_source": tc.source}, labels)
			require.Len(t, spans.Ended(), 1)
			span := spans.Ended()[0]
			require.Equal(t, "sdk.queryChunkedData", span.Name())
			require.Contains(t, span.Attributes(), attribute.String("request_status", tc.status))
			require.Contains(t, span.Attributes(), attribute.String("status_source", tc.source))
			expected := []string{"Plugin Request Started"}
			for range tc.errors {
				expected = append(expected, "Partial data response error")
			}
			require.Equal(t, append(expected, "Plugin Request Completed"), logger.messages)
		})
	}
}

// setTracerProvider sets the global tracer provider for the duration of the test.
func setTracerProvider(t *testing.T, tp *sdktrace.TracerProvider) {
	t.Helper()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
}
