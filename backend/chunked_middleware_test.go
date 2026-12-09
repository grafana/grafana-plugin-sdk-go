package backend

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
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
	downstream := DownstreamError(errors.New("query failed"))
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
			tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)).Tracer("test")
			logger := &queryLog{Logger: &logging.NoOpLogger{}}
			plugin := Handlers{QueryChunkedDataHandler: QueryChunkedDataHandlerFunc(func(ctx context.Context, _ *QueryChunkedDataRequest, w ChunkedDataWriter) error {
				for i, err := range tc.errors {
					require.NoError(t, w.WriteError(ctx, []string{"A", "B"}[i], StatusBadRequest, err))
				}
				return tc.terminal
			})}
			chain, err := HandlerFromMiddlewares(plugin, NewTracingMiddleware(tracer), NewMetricsMiddleware(registry, "test", false), NewLoggerMiddleware(nil), NewErrorSourceMiddleware())
			require.NoError(t, err)
			ctx := logging.Context(t.Context(), logger)
			writes := 0
			sink := NewChunkedDataWriter(DataFrameFormat_JSON, func(c *pluginv3.QueryChunkedDataResponse) error { writes++; return nil })
			err = chain.QueryChunkedData(ctx, &QueryChunkedDataRequest{PluginContext: PluginContext{PluginID: "test-plugin"}}, sink)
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
			require.Equal(t, map[string]string{"endpoint": string(EndpointQueryChunkedData), "status": tc.status, "status_source": tc.source}, labels)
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

func TestChunkedQueryObserverConcurrentWrites(t *testing.T) {
	const queries = 16
	var written []*pluginv3.QueryChunkedDataResponse
	sink := NewChunkedDataWriter(DataFrameFormat_JSON, func(c *pluginv3.QueryChunkedDataResponse) error {
		written = append(written, c)
		return nil
	})
	observer, writer := recordChunkedErrors(sink)
	var workers sync.WaitGroup
	for i := range queries {
		workers.Go(func() {
			refID := strconv.Itoa(i)
			err := writer.WriteError(t.Context(), refID, StatusBadRequest, DownstreamError(errors.New("first")))
			if err == nil {
				err = writer.WriteError(t.Context(), refID, StatusInternal, PluginError(errors.New("last")))
			}
			if err != nil {
				t.Errorf("write %s: %v", refID, err)
			}
		})
	}
	workers.Wait()
	require.Len(t, written, 2*queries)
	for _, chunk := range written {
		want := ErrorSourceDownstream
		if chunk.GetError() == "last" {
			want = ErrorSourcePlugin
		}
		require.Equal(t, string(want), chunk.GetErrorSource())
	}
	require.Len(t, observer.result.Responses, queries)
	for _, response := range observer.result.Responses {
		require.EqualError(t, response.Error, "last")
		require.Equal(t, ErrorSourcePlugin, response.ErrorSource)
	}
}

func TestObserveChunkedErrors(t *testing.T) {
	sendErr := errors.New("send failed")
	var writes, observed []string
	sink := NewChunkedDataWriter(DataFrameFormat_JSON, func(chunk *pluginv3.QueryChunkedDataResponse) error {
		writes = append(writes, chunk.GetRefId())
		if chunk.GetError() != "" {
			require.Equal(t, []string{chunk.GetRefId()}, observed)
			return sendErr
		}
		return nil
	})
	queryErr := PluginError(context.Canceled)
	writer := ObserveChunkedErrors(sink, func(refID string, status Status, err error, source ErrorSource) {
		observed = append(observed, refID)
		require.Equal(t, queryErr, err)
		require.Equal(t, StatusBadRequest, status)
		require.Equal(t, ErrorSourcePlugin, source)
	})
	require.NoError(t, writer.WriteFrame(t.Context(), "A", "frame", data.NewFrame("A")))
	require.NoError(t, writer.WriteError(t.Context(), "A", StatusOK, nil))
	require.ErrorIs(t, writer.WriteError(t.Context(), "B", StatusBadRequest, queryErr), sendErr)
	require.Equal(t, []string{"A", "A", "B"}, writes)
	require.Equal(t, []string{"B"}, observed)
}
