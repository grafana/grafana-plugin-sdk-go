package testapp

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

func TestQueryChunkedData(t *testing.T) {
	setup := newConfig(t)
	setup.Handlers.QueryChunkedData = plugin.QueryChunkedDataHandlerFunc((&handlers{}).QueryChunkedData)
	c := serveWithOptions(t, setup)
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
		Resource: pluginproto.ResourceObject_builder{Group: new("testapp.grafana.app"), Version: new("v1"), Namespace: new("default")}.Build(),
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
	setup := newConfig(t)
	setup.Handlers.QueryChunkedData = plugin.QueryChunkedDataHandlerFunc((&handlers{}).QueryChunkedData)
	c := serveWithOptions(t, setup)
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
		chunks := query(settingsObject(`{"amplitude": 10, "unit": "celsius"}`))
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
		chunks := query(settingsObject(`{"amplitude": -1}`))
		require.Len(t, chunks, 2)
		for _, chunk := range chunks {
			require.EqualValues(t, http.StatusBadRequest, chunk.GetStatus())
			require.Equal(t, "settings: amplitude must be above 0", chunk.GetError())
		}
	})
}

// The runtime registers a data adapter even when neither it nor the direct
// handlers implement queries. Both scoped and unscoped requests are unimplemented.
func TestQueryChunkedDataWithoutQueryHandler(t *testing.T) {
	require.NotNil(t, newConfig(t).Handlers.QueryChunkedData)
	c := serve(t)
	widget := pluginproto.ResourceObject_builder{
		Group: new("testapp.grafana.app"), Version: new("v1"), Namespace: new("default"),
		Resource: new("widgets"), Name: new("w1"), Rv: new("1"),
		Raw: []byte(`{"spec":{"title":"Gizmo","size":"large"}}`),
	}.Build()
	for _, parent := range []*pluginproto.ResourceObject{settingsObject(`{}`), widget} {
		stream, err := c.data.QueryChunkedData(t.Context(), pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build())
		require.NoError(t, err)
		_, err = stream.Recv()
		require.Equal(t, codes.Unimplemented, status.Code(err))
	}
}
