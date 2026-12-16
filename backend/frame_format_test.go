package backend

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v4/data"
	// The tests of this package run with Arrow, so that the Arrow cases of the other tests use it.
	// withoutArrow turns it off for a test.
	_ "github.com/grafana/grafana-plugin-sdk-go/v4/data/arrow"
	"github.com/grafana/grafana-plugin-sdk-go/v4/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v4/internal/arrowcodec"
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

func TestChunkedDataWriterFormat(t *testing.T) {
	write := func(t *testing.T, format DataFrameFormat) *pluginproto.QueryChunkedDataResponse {
		t.Helper()
		var chunk *pluginproto.QueryChunkedDataResponse
		w := NewChunkedDataWriter(format, func(c *pluginproto.QueryChunkedDataResponse) error {
			chunk = c
			return nil
		})
		require.NoError(t, w.WriteFrame(context.Background(), "A", "1", formatTestFrame()))
		return chunk
	}

	t.Run("arrow", func(t *testing.T) {
		chunk := write(t, DataFrameFormat_ARROW)
		require.Equal(t, pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_ARROW, chunk.GetFormat())
		require.Equal(t, "ARROW1", string(chunk.GetFrame()[:6]))
	})

	t.Run("json without data/arrow", func(t *testing.T) {
		withoutArrow(t)
		chunk := write(t, DataFrameFormat_ARROW)
		require.Equal(t, pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_JSON, chunk.GetFormat())
		require.Equal(t, byte('{'), chunk.GetFrame()[0])
	})
}
