package automanagement

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"
	"github.com/grafana/grafana-plugin-sdk-go/genproto/pluginv2"
)

type fakeInstanceManager struct {
	instancemgmt.InstanceManager
	inst instancemgmt.Instance
	err  error
}

func (f *fakeInstanceManager) Get(context.Context, backend.PluginContext) (instancemgmt.Instance, error) {
	return f.inst, f.err
}

func TestManagerQueryChunkedDataErrorWithSource(t *testing.T) {
	queries := []backend.DataQuery{{RefID: "A"}, {RefID: "B"}}

	cases := []struct {
		name       string
		getErr     error
		wantSource backend.ErrorSource
	}{
		{
			name:       "downstream error",
			getErr:     backend.DownstreamError(errors.New("ORA-01017: invalid username/password")),
			wantSource: backend.ErrorSourceDownstream,
		},
		{
			name:       "plugin error",
			getErr:     backend.PluginError(errors.New("bad plugin config")),
			wantSource: backend.ErrorSourcePlugin,
		},
		{
			name:       "wrapped downstream error",
			getErr:     fmt.Errorf("connect failed: %w", backend.DownstreamError(errors.New("connection refused"))),
			wantSource: backend.ErrorSourceDownstream,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mgr := NewManager(&fakeInstanceManager{err: tc.getErr})

			unaryResp, unaryErr := mgr.QueryData(context.Background(), &backend.QueryDataRequest{Queries: queries})
			require.NoError(t, unaryErr)

			var chunks []*pluginv2.QueryChunkedDataResponse
			w := backend.NewChunkedDataWriter(backend.DataFrameFormat_JSON, func(c *pluginv2.QueryChunkedDataResponse) error {
				chunks = append(chunks, c)
				return nil
			})

			chunkedErr := mgr.QueryChunkedData(context.Background(), &backend.QueryChunkedDataRequest{Queries: queries}, w)
			require.NoError(t, chunkedErr)
			require.Len(t, chunks, 1)

			// Verify parity with QueryData: error is attached to Queries[0].RefID with matching text, status, and source.
			wantResp := unaryResp.Responses["A"]
			require.Equal(t, "A", chunks[0].RefId)
			require.Equal(t, wantResp.Status, backend.Status(chunks[0].Status))
			require.Equal(t, wantResp.Error.Error(), chunks[0].Error)
			require.Equal(t, string(tc.wantSource), chunks[0].ErrorSource)
			require.Equal(t, string(wantResp.ErrorSource), chunks[0].ErrorSource)
		})
	}
}

func TestManagerQueryChunkedDataErrorPassthrough(t *testing.T) {
	t.Run("no queries returns ErrorWithSource opaquely", func(t *testing.T) {
		getErr := backend.DownstreamError(errors.New("connection refused"))
		mgr := NewManager(&fakeInstanceManager{err: getErr})

		var chunks []*pluginv2.QueryChunkedDataResponse
		w := backend.NewChunkedDataWriter(backend.DataFrameFormat_JSON, func(c *pluginv2.QueryChunkedDataResponse) error {
			chunks = append(chunks, c)
			return nil
		})

		err := mgr.QueryChunkedData(context.Background(), &backend.QueryChunkedDataRequest{}, w)
		require.ErrorIs(t, err, getErr)
		require.Empty(t, chunks)
	})

	t.Run("plain error without source returns opaquely", func(t *testing.T) {
		getErr := errors.New("opaque instance error")
		mgr := NewManager(&fakeInstanceManager{err: getErr})

		var chunks []*pluginv2.QueryChunkedDataResponse
		w := backend.NewChunkedDataWriter(backend.DataFrameFormat_JSON, func(c *pluginv2.QueryChunkedDataResponse) error {
			chunks = append(chunks, c)
			return nil
		})

		err := mgr.QueryChunkedData(context.Background(), &backend.QueryChunkedDataRequest{
			Queries: []backend.DataQuery{{RefID: "A"}},
		}, w)
		require.ErrorIs(t, err, getErr)
		require.Empty(t, chunks)
	})

	t.Run("propagates WriteError failure", func(t *testing.T) {
		getErr := backend.DownstreamError(errors.New("connection refused"))
		sendErr := errors.New("stream closed")
		mgr := NewManager(&fakeInstanceManager{err: getErr})

		w := backend.NewChunkedDataWriter(backend.DataFrameFormat_JSON, func(*pluginv2.QueryChunkedDataResponse) error {
			return sendErr
		})

		err := mgr.QueryChunkedData(context.Background(), &backend.QueryChunkedDataRequest{
			Queries: []backend.DataQuery{{RefID: "A"}},
		}, w)
		require.ErrorIs(t, err, sendErr)
	})
}

func TestManagerQueryChunkedDataDispatch(t *testing.T) {
	t.Run("delegates to QueryChunkedDataHandler", func(t *testing.T) {
		called := false
		inst := backend.QueryChunkedDataHandlerFunc(func(_ context.Context, _ *backend.QueryChunkedDataRequest, _ backend.ChunkedDataWriter) error {
			called = true
			return nil
		})
		mgr := NewManager(&fakeInstanceManager{inst: inst})

		err := mgr.QueryChunkedData(context.Background(), &backend.QueryChunkedDataRequest{
			Queries: []backend.DataQuery{{RefID: "A"}},
		}, nil)
		require.NoError(t, err)
		require.True(t, called)
	})

	t.Run("returns Unimplemented when instance does not implement QueryChunkedDataHandler", func(t *testing.T) {
		mgr := NewManager(&fakeInstanceManager{inst: struct{}{}})

		err := mgr.QueryChunkedData(context.Background(), &backend.QueryChunkedDataRequest{
			Queries: []backend.DataQuery{{RefID: "A"}},
		}, nil)
		require.Equal(t, codes.Unimplemented, status.Code(err))
	})
}
