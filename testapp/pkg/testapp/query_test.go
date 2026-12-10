package testapp

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
)

func TestQueryChunkedData(t *testing.T) {
	c := serve(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	before := counterValue(t, "testapp_queries_total")

	query := func(refID, model string) *pluginv3.DataQuery {
		return pluginv3.DataQuery_builder{
			RefId:     new(refID),
			TimeRange: pluginv3.TimeRange_builder{FromEpochMs: new(int64(0)), ToEpochMs: new(int64(60_000))}.Build(),
			Json:      []byte(model),
		}.Build()
	}
	stream, err := c.data.QueryChunkedData(c.as(t, ctx, "alice", "default"), pluginv3.QueryChunkedDataRequest_builder{
		Namespace: new("default"),
		Queries: []*pluginv3.DataQuery{
			query("A", `{"chunks": 3, "rows": 2, "delayMs": 1}`),
			query("B", `{"chunks": 1, "rows": 1, "delayMs": 0, "error": "boom"}`),
			query("C", `{"chunks": 0}`),
		},
	}.Build())
	require.NoError(t, err)

	chunks := map[string][]*pluginv3.QueryChunkedDataResponse{}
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
		require.Equal(t, pluginv3.DataFrameFormat_DATA_FRAME_FORMAT_JSON, chunk.GetFormat())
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
