package backend

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	// The tests of this package run with Arrow, so that the Arrow cases of the other tests use it.
	// withoutArrow turns it off for a test.
	_ "github.com/grafana/grafana-plugin-sdk-go/v3/data/arrow"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv2"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/arrowcodec"
)

// withoutArrow makes the test run as if the program did not import data/arrow.
func withoutArrow(t *testing.T) {
	t.Helper()
	codec := arrowcodec.Arrow
	arrowcodec.Arrow = nil
	t.Cleanup(func() { arrowcodec.Arrow = codec })
}

func formatTestFrame() *data.Frame {
	return data.NewFrame("f", data.NewField("value", nil, []int64{1, 2}))
}

func TestResponseFormat(t *testing.T) {
	require.Equal(t, DataFrameFormat_ARROW, responseFormat(DataFrameFormat_ARROW))
	require.Equal(t, DataFrameFormat_JSON, responseFormat(DataFrameFormat_JSON))

	withoutArrow(t)
	require.Equal(t, DataFrameFormat_JSON, responseFormat(DataFrameFormat_ARROW))
	require.Equal(t, DataFrameFormat_JSON, responseFormat(DataFrameFormat_JSON))
}

func TestQueryDataResponseFormat(t *testing.T) {
	encode := func(t *testing.T, format DataFrameFormat) *pluginv2.DataResponse {
		t.Helper()
		res, err := ToProto().QueryDataResponse(format, &QueryDataResponse{
			Responses: Responses{"A": {Frames: data.Frames{formatTestFrame()}}},
		})
		require.NoError(t, err)
		return res.Responses["A"]
	}

	t.Run("arrow", func(t *testing.T) {
		dr := encode(t, DataFrameFormat_ARROW)
		require.Equal(t, pluginv2.DataFrameFormat_ARROW, dr.Format)
		require.Equal(t, "ARROW1", string(dr.Frames[0][:6]))
	})

	t.Run("json without data/arrow", func(t *testing.T) {
		withoutArrow(t)
		dr := encode(t, DataFrameFormat_ARROW)
		require.Equal(t, pluginv2.DataFrameFormat_JSON, dr.Format)
		require.Equal(t, byte('{'), dr.Frames[0][0])

		rsp, err := FromProto().QueryDataResponse(&pluginv2.QueryDataResponse{Responses: map[string]*pluginv2.DataResponse{"A": dr}})
		require.NoError(t, err)
		require.Len(t, rsp.Responses["A"].Frames, 1)
	})

	t.Run("decoding arrow without data/arrow", func(t *testing.T) {
		dr := encode(t, DataFrameFormat_ARROW)
		withoutArrow(t)
		_, err := FromProto().QueryDataResponse(&pluginv2.QueryDataResponse{Responses: map[string]*pluginv2.DataResponse{"A": dr}})
		require.ErrorIs(t, err, arrowcodec.ErrNotLinked)

		// A response without frames has the zero format, Arrow, and decodes without data/arrow.
		_, err = FromProto().QueryDataResponse(&pluginv2.QueryDataResponse{Responses: map[string]*pluginv2.DataResponse{"A": {Error: "failed"}}})
		require.NoError(t, err)
	})
}

func TestChunkedDataWriterFormat(t *testing.T) {
	write := func(t *testing.T, format DataFrameFormat) *pluginv2.QueryChunkedDataResponse {
		t.Helper()
		var chunk *pluginv2.QueryChunkedDataResponse
		w := NewChunkedDataWriter(format, func(c *pluginv2.QueryChunkedDataResponse) error {
			chunk = c
			return nil
		})
		require.NoError(t, w.WriteFrame(context.Background(), "A", "1", formatTestFrame()))
		return chunk
	}

	t.Run("arrow", func(t *testing.T) {
		chunk := write(t, DataFrameFormat_ARROW)
		require.Equal(t, pluginv2.DataFrameFormat_ARROW, chunk.Format)
		require.Equal(t, "ARROW1", string(chunk.Frame[:6]))
	})

	t.Run("json without data/arrow", func(t *testing.T) {
		withoutArrow(t)
		chunk := write(t, DataFrameFormat_ARROW)
		require.Equal(t, pluginv2.DataFrameFormat_JSON, chunk.Format)
		require.Equal(t, byte('{'), chunk.Frame[0])
	})
}
