package backend

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v4/data"
	"github.com/grafana/grafana-plugin-sdk-go/v4/genproto/v3/plugin"
)

func TestChunkedQueryObserverConcurrentWrites(t *testing.T) {
	const queries = 16
	var written []*pluginproto.QueryChunkedDataResponse
	sink := NewChunkedDataWriter(DataFrameFormat_JSON, func(c *pluginproto.QueryChunkedDataResponse) error {
		written = append(written, c)
		return nil
	})
	// The writer serializes error writes, so the callback needs no lock of its own.
	last := map[string]ErrorSource{}
	writer := ObserveChunkedErrors(sink, func(refID string, _ Status, _ error, source ErrorSource) {
		last[refID] = source
	})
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
	require.Len(t, last, queries)
	for _, source := range last {
		require.Equal(t, ErrorSourcePlugin, source)
	}
}

func TestObserveChunkedErrors(t *testing.T) {
	sendErr := errors.New("send failed")
	var writes, observed []string
	sink := NewChunkedDataWriter(DataFrameFormat_JSON, func(chunk *pluginproto.QueryChunkedDataResponse) error {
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
