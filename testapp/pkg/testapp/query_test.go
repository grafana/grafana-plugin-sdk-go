package testapp

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"math"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

func TestQueryChunkedData(t *testing.T) {
	c := serve(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	before := counterValue(t, "testapp_queries_total")

	query := func(refID, model string) *pluginproto.DataQuery {
		return pluginproto.DataQuery_builder{
			RefId:     new(refID),
			TimeRange: pluginproto.TimeRange_builder{FromEpochMs: new(int64(0)), ToEpochMs: new(int64(60_000))}.Build(),
			Json:      []byte(model),
		}.Build()
	}
	stream, err := c.data.QueryChunkedData(c.as(t, ctx, "alice", "default"), pluginproto.QueryChunkedDataRequest_builder{
		Resource: pluginproto.ResourceObject_builder{Group: new("testapp-app"), Version: new("v1"), Namespace: new("default")}.Build(),
		Queries: []*pluginproto.DataQuery{
			query("A", `{"chunks": 3, "rows": 2, "delayMs": 1}`),
			query("B", `{"chunks": 1, "rows": 1, "delayMs": 0, "error": "boom"}`),
			query("C", `{"chunks": 0}`),
		},
	}.Build())
	require.NoError(t, err)

	chunks := map[string][]*pluginproto.QueryChunkedDataResponse{}
	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		chunks[chunk.GetRefId()] = append(chunks[chunk.GetRefId()], chunk)
	}

	a := chunks["A"]
	require.Len(t, a, 3)
	for _, chunk := range a {
		require.Equal(t, "wave", chunk.GetFrameId())
		require.Equal(t, pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_JSON, chunk.GetFormat())
		require.EqualValues(t, http.StatusOK, chunk.GetStatus())
	}
	var first data.Frame
	require.NoError(t, json.Unmarshal(a[0].GetFrame(), &first))
	require.Equal(t, "A", first.Name)
	require.Len(t, first.Fields, 2)
	require.Equal(t, 2, first.Rows())
	require.True(t, time.UnixMilli(0).Equal(first.Fields[0].At(0).(time.Time)))

	b := chunks["B"]
	require.Len(t, b, 2)
	require.Empty(t, b[1].GetFrame())
	require.Equal(t, "boom", b[1].GetError())
	require.EqualValues(t, http.StatusInternalServerError, b[1].GetStatus())

	cc := chunks["C"]
	require.Len(t, cc, 1)
	require.EqualValues(t, http.StatusBadRequest, cc[0].GetStatus())
	require.Contains(t, cc[0].GetError(), "chunks and rows")

	require.Equal(t, before+3, counterValue(t, "testapp_queries_total"))
}

func TestQuerySettings(t *testing.T) {
	c := serve(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	query := func(settings *pluginproto.ResourceObject) []*pluginproto.QueryChunkedDataResponse {
		t.Helper()
		stream, err := c.data.QueryChunkedData(ctx, pluginproto.QueryChunkedDataRequest_builder{
			Resource: settings,
			Format:   pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_JSON.Enum(),
			Queries: []*pluginproto.DataQuery{
				pluginproto.DataQuery_builder{RefId: new("A"), Json: []byte(`{"chunks": 1, "rows": 5, "delayMs": 0}`)}.Build(),
				pluginproto.DataQuery_builder{RefId: new("B"), Json: []byte(`{"chunks": 1, "rows": 5, "delayMs": 0}`)}.Build(),
			},
		}.Build())
		require.NoError(t, err)
		var chunks []*pluginproto.QueryChunkedDataResponse
		for {
			chunk, err := stream.Recv()
			if errors.Is(err, io.EOF) {
				return chunks
			}
			require.NoError(t, err)
			chunks = append(chunks, chunk)
		}
	}

	t.Run("scale and unit", func(t *testing.T) {
		chunks := query(dataSourceObject(`{"amplitude": 10, "unit": "celsius"}`))
		require.Len(t, chunks, 2)
		var frame data.Frame
		require.NoError(t, json.Unmarshal(chunks[0].GetFrame(), &frame))
		value := frame.Fields[1]
		require.Equal(t, "celsius", value.Config.Unit)
		peak := 0.0
		for i := range value.Len() {
			peak = max(peak, value.At(i).(float64))
		}
		require.InDelta(t, 10*math.Sin(2*math.Pi/5), peak, 1e-9, "the wave is scaled by the amplitude")
	})

	t.Run("invalid settings are each query's error", func(t *testing.T) {
		chunks := query(dataSourceObject(`{"amplitude": -1}`))
		require.Len(t, chunks, 2)
		for _, chunk := range chunks {
			require.EqualValues(t, http.StatusBadRequest, chunk.GetStatus())
			require.Equal(t, "settings: amplitude must be above 0", chunk.GetError())
		}
	})
}

// New registers the query handler directly, so queries reach it for any parent: a data
// source, and widgets, whose instances serve routes but not queries.
func TestQueryChunkedDataForEachParent(t *testing.T) {
	c := serve(t)
	widget := pluginproto.ResourceObject_builder{
		Group: new("testapp-app"), Version: new("v1"), Namespace: new("default"),
		Resource: new("widgets"), Name: new("w1"), Rv: new("1"),
		Raw: []byte(`{"spec":{"title":"Gizmo","size":"large"}}`),
	}.Build()
	for _, parent := range []*pluginproto.ResourceObject{dataSourceObject(`{"amplitude": 2}`), widget} {
		stream, err := c.data.QueryChunkedData(t.Context(), pluginproto.QueryChunkedDataRequest_builder{
			Resource: parent,
			Queries:  []*pluginproto.DataQuery{pluginproto.DataQuery_builder{RefId: new("A"), Json: []byte(`{"chunks": 1, "rows": 1}`)}.Build()},
		}.Build())
		require.NoError(t, err)
		chunk, err := stream.Recv()
		require.NoError(t, err, parent.GetResource())
		require.Equal(t, "A", chunk.GetRefId())
	}
}

func TestQuerySpans(t *testing.T) {
	spans := recordSpans(t)
	w := backend.NewChunkedDataWriter(backend.DataFrameFormat_JSON, func(*pluginproto.QueryChunkedDataResponse) error { return nil })
	q := pluginproto.DataQuery_builder{RefId: new("A"), Json: []byte(`{"chunks": 2, "rows": 3, "delayMs": 0, "spectrum": 64, "error": "boom"}`)}.Build()
	require.NoError(t, runQuery(t.Context(), w, Settings{Amplitude: 1}, q))

	require.Equal(t, []string{
		"query A",
		"  chunk 0", "    make frame", "    spectrum", "    write",
		"  chunk 1", "    make frame", "    spectrum", "    write",
	}, spanTree(spans.Ended()))
	query := spans.Ended()[len(spans.Ended())-1]
	require.Equal(t, codes.Error, query.Status().Code)
	require.Equal(t, "boom", query.Status().Description)

	t.Run("without a spectrum", func(t *testing.T) {
		spans := recordSpans(t)
		q := pluginproto.DataQuery_builder{RefId: new("B"), Json: []byte(`{"chunks": 1, "delayMs": 0, "spectrum": 0}`)}.Build()
		require.NoError(t, runQuery(t.Context(), w, Settings{Amplitude: 1}, q))
		require.Equal(t, []string{"query B", "  chunk 0", "    make frame", "    write"}, spanTree(spans.Ended()))
	})
}

func TestSpectrum(t *testing.T) {
	require.Equal(t, 5, spectrum(t.Context(), testSignal(256, 5, 2)), "the stronger of the two waves")
}

// recordSpans records the spans of the global tracer provider until the test ends.
func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	return recorder
}

// spanTree lists span names depth first, each indented under its parent, children by start time.
func spanTree(spans []sdktrace.ReadOnlySpan) []string {
	children := map[string][]sdktrace.ReadOnlySpan{}
	ids := map[string]bool{}
	for _, s := range spans {
		ids[s.SpanContext().SpanID().String()] = true
	}
	var roots []sdktrace.ReadOnlySpan
	for _, s := range spans {
		parent := s.Parent().SpanID().String()
		if s.Parent().IsValid() && ids[parent] {
			children[parent] = append(children[parent], s)
		} else {
			roots = append(roots, s)
		}
	}
	var out []string
	var visit func(s sdktrace.ReadOnlySpan, indent string)
	visit = func(s sdktrace.ReadOnlySpan, indent string) {
		out = append(out, indent+s.Name())
		kids := children[s.SpanContext().SpanID().String()]
		slices.SortStableFunc(kids, func(a, b sdktrace.ReadOnlySpan) int { return a.StartTime().Compare(b.StartTime()) })
		for _, k := range kids {
			visit(k, indent+"  ")
		}
	}
	for _, r := range roots {
		visit(r, "")
	}
	return out
}
