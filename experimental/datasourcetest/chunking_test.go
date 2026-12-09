package datasourcetest

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strconv"
	"syscall"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/datasource"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"
	"github.com/grafana/grafana-plugin-sdk-go/data"
	"github.com/grafana/grafana-plugin-sdk-go/genproto/pluginv2"
	"github.com/grafana/grafana-plugin-sdk-go/internal/testutil"
)

// TestQueryDataAndChunkedResponsesAreTheSame verifies that the QueryData and QueryChunkedData methods return the
// same responses when called with the same queries.
func TestQueryDataAndChunkedResponsesAreTheSame(t *testing.T) {
	tpQueryData := newTestPlugin(t, &pluginQueryData{})
	defer func() {
		err := tpQueryData.Shutdown()
		if err != nil {
			t.Error("failed to shutdown plugin", err)
		}
	}()

	tpQueryDataMulti := newTestPlugin(t, &pluginQueryDataMulti{})
	defer func() {
		err := tpQueryDataMulti.Shutdown()
		if err != nil {
			t.Error("failed to shutdown plugin", err)
		}
	}()

	tpQueryChunked := newTestPlugin(t, &pluginQueryChunked{})
	defer func() {
		err := tpQueryChunked.Shutdown()
		if err != nil {
			t.Error("failed to shutdown plugin", err)
		}
	}()

	tpQueryChunkedMulti := newTestPlugin(t, &pluginQueryChunkedMulti{})
	defer func() {
		err := tpQueryChunkedMulti.Shutdown()
		if err != nil {
			t.Error("failed to shutdown plugin", err)
		}
	}()

	ctx := context.Background()

	// Maximum number of queries to test simultaneously
	const maxDataQueries = 3

	// Number of data points to simulate
	tests := []int64{1, 100, 1000, 999, 1001, 10000, 10001, 100000, 100002}

	// Test each combination of queries
	for numQueries := 1; numQueries <= maxDataQueries; numQueries++ {
		// Test each combination of data points
		for n := range len(tests) - numQueries {
			dataPoints := tests[n : n+numQueries]

			t.Logf("Testing with %d queries and %v data points", numQueries, dataPoints)

			// Create queries array
			queries := make([]backend.DataQuery, numQueries)
			for i := range queries {
				queries[i] = backend.DataQuery{RefID: strconv.Itoa(i + 1), MaxDataPoints: dataPoints[i]}
			}

			// Query data (single frame)
			resp, err := tpQueryData.Client.QueryData(ctx, &backend.QueryDataRequest{
				PluginContext: backend.PluginContext{DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{UID: "1"}},
				Queries:       queries,
			})
			if err != nil {
				t.Error("QueryData failed", err)
				return
			}

			respJSON, err := tpQueryData.Client.QueryData(ctx, &backend.QueryDataRequest{
				PluginContext: backend.PluginContext{DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{UID: "1"}},
				Queries:       queries,
				Format:        backend.DataFrameFormat_JSON,
			})
			if err != nil {
				t.Error("QueryData failed", err)
				return
			}
			if diff := cmp.Diff(resp, respJSON, cmp.AllowUnexported(data.Field{})); diff != "" {
				t.Errorf("QueryData vs QueryData (JSON) mismatch (-want +got):\n%s", diff)
			}

			// Query data (multiple frames)
			respMulti, err := tpQueryDataMulti.Client.QueryData(ctx, &backend.QueryDataRequest{
				PluginContext: backend.PluginContext{DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{UID: "1"}},
				Queries:       queries,
			})
			if err != nil {
				t.Error("QueryData failed", err)
				return
			}

			// Query data with chunking enabled
			chunkedRespArrow, err := tpQueryChunked.Client.QueryChunkedData(ctx, &backend.QueryChunkedDataRequest{
				PluginContext: backend.PluginContext{DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{UID: "1"}},
				Queries:       queries,
			})
			if err != nil {
				t.Error("QueryChunkedData failed", err)
				return
			}

			// Query data with chunking enabled
			chunkedRespJSON, err := tpQueryChunked.Client.QueryChunkedData(ctx, &backend.QueryChunkedDataRequest{
				Format:        backend.DataFrameFormat_JSON,
				PluginContext: backend.PluginContext{DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{UID: "1"}},
				Queries:       queries,
			})
			if err != nil {
				t.Error("QueryChunkedData failed", err)
				return
			}

			// Query data with chunking enabled (multiple frames)
			chunkedRespMulti, err := tpQueryChunkedMulti.Client.QueryChunkedData(ctx, &backend.QueryChunkedDataRequest{
				PluginContext: backend.PluginContext{DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{UID: "1"}},
				Queries:       queries,
			})
			if err != nil {
				t.Error("QueryChunkedData failed", err)
				return
			}

			// Compare responses
			if diff := cmp.Diff(resp, chunkedRespArrow, cmp.AllowUnexported(data.Field{})); diff != "" {
				t.Errorf("QueryData vs QueryChunkedData (Arrow) mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(resp, chunkedRespJSON, cmp.AllowUnexported(data.Field{})); diff != "" {
				t.Errorf("QueryData vs QueryChunkedData (JSON) mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(respMulti, chunkedRespMulti, cmp.AllowUnexported(data.Field{})); diff != "" {
				t.Errorf("QueryData vs QueryChunkedData with multiple frames mismatch (-want +got):\n%s", diff)
			}
		}
	}
}

// TestChunkingNotImplemented verifies that the QueryChunkedData method returns an Unimplemented gRPC status code error
// when called on a plugin that does not implement QueryChunkedData.
func TestChunkingNotImplemented(t *testing.T) {
	tpQueryData := newTestPlugin(t, &pluginQueryData{})
	defer func() {
		err := tpQueryData.Shutdown()
		if err != nil {
			t.Error("failed to shutdown plugin", err)
		}
	}()

	ctx := context.Background()

	// Query data with chunking enabled
	_, err := tpQueryData.Client.QueryChunkedData(ctx, &backend.QueryChunkedDataRequest{
		PluginContext: backend.PluginContext{DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{UID: "1"}},
		Queries:       []backend.DataQuery{},
	})

	if err == nil {
		t.Error("QueryChunkedData succeeded unexpectedly")
		return
	}

	st, ok := status.FromError(err)
	if !ok {
		t.Error("failed to get gRPC status from error")
		return
	}

	if st.Code() != codes.Unimplemented {
		t.Errorf("unexpected gRPC status code: %d", st.Code())
	}
}

// TestChunkingWithoutHandler verifies that the QueryChunkedData method returns an Unimplemented gRPC status code
// error when the ServeOpts of the plugin have no QueryChunkedDataHandler.
func TestChunkingWithoutHandler(t *testing.T) {
	port, err := testutil.GetFreePort()
	require.NoError(t, err)
	addr := "127.0.0.1:" + strconv.Itoa(port)

	// Reset prometheus registry to avoid conflicts between tests
	prometheus.DefaultRegisterer = prometheus.NewRegistry()

	s, err := backend.TestStandaloneServe(backend.ServeOpts{QueryDataHandler: &pluginQueryData{}}, addr)
	require.NoError(t, err)
	tp := TestPlugin{Server: newTestPluginServer(s)}
	defer func() {
		if err := tp.Shutdown(); err != nil {
			t.Error("failed to shutdown plugin", err)
		}
	}()
	tp.Client, err = newTestPluginClient(addr)
	require.NoError(t, err)

	ctx := context.Background()
	queries := []backend.DataQuery{{RefID: "A", MaxDataPoints: 1}}

	_, err = tp.Client.QueryChunkedData(ctx, &backend.QueryChunkedDataRequest{Queries: queries})
	require.Equal(t, codes.Unimplemented, status.Code(err), err)

	resp, err := tp.Client.QueryData(ctx, &backend.QueryDataRequest{Queries: queries})
	require.NoError(t, err)
	require.Contains(t, resp.Responses, "A")
}

// newTestPlugin creates a new test plugin instance
func newTestPlugin[T instancemgmt.Instance](t *testing.T, inst T) TestPlugin {
	t.Helper()

	port, err := testutil.GetFreePort()
	require.NoError(t, err)

	addr := "127.0.0.1:" + strconv.Itoa(port)
	t.Log("plugin addr:", addr)

	// Reset prometheus registry to avoid conflicts between tests
	prometheus.DefaultRegisterer = prometheus.NewRegistry()

	factory := datasource.InstanceFactoryFunc(func(_ context.Context, _ backend.DataSourceInstanceSettings) (instancemgmt.Instance, error) {
		return inst, nil
	})

	tp, err := Manage(factory, ManageOpts{Address: addr})
	require.NoError(t, err)
	return tp
}

// Sample plugin that implements QueryData
// This simulates a plugin that returns a single frame.
type pluginQueryData struct{}

func (p *pluginQueryData) QueryData(ctx context.Context, req *backend.QueryDataRequest) (*backend.QueryDataResponse, error) {
	response := backend.NewQueryDataResponse()

	// loop over queries and execute them individually.
	for _, q := range req.Queries {
		response.Responses[q.RefID] = p.query(q)
	}

	return response, nil
}

func (p *pluginQueryData) query(q backend.DataQuery) backend.DataResponse {
	frame := data.NewFrame("frame", data.NewField("value", nil, []int64{}))
	for i := int64(1); i <= q.MaxDataPoints; i++ {
		frame.AppendRow(i)
	}
	return backend.DataResponse{
		Frames: data.Frames{frame},
	}
}

// Sample plugin that implements QueryChunkedData
// This simulates a plugin that returns a single frame.
type pluginQueryChunked struct{}

func (p *pluginQueryChunked) QueryChunkedData(ctx context.Context, req *backend.QueryChunkedDataRequest, w backend.ChunkedDataWriter) error {
	// loop over queries and execute them individually.
	for _, q := range req.Queries {
		if err := p.queryChunked(ctx, q, w); err != nil {
			return err
		}
	}

	return nil
}

func (p *pluginQueryChunked) queryChunked(ctx context.Context, q backend.DataQuery, w backend.ChunkedDataWriter) error {
	frameID := "1"
	frame := data.NewFrame("frame", data.NewField("value", nil, []int64{}))
	if err := w.WriteFrame(ctx, q.RefID, frameID, frame); err != nil {
		return err
	}

	const chunkSize = 1000
	count := 0

	for i := int64(1); i <= q.MaxDataPoints; i++ {
		frame.AppendRow(i)

		count++
		if count >= chunkSize {
			if err := w.WriteFrame(ctx, q.RefID, frameID, frame); err != nil {
				return err
			}
			frame = frame.EmptyCopy()
			count = 0
		}
	}

	// Remaining rows
	if count > 0 {
		if err := w.WriteFrame(ctx, q.RefID, frameID, frame); err != nil {
			return err
		}
	}

	return nil
}

// Number of frames to simulate multiple frames per response.
const framesPerResponse = 5

// Sample plugin that implements QueryData
// This simulates a plugin that returns multiple frames.
type pluginQueryDataMulti struct{}

func (p *pluginQueryDataMulti) QueryData(ctx context.Context, req *backend.QueryDataRequest) (*backend.QueryDataResponse, error) {
	response := backend.NewQueryDataResponse()

	// loop over queries and execute them individually.
	for _, q := range req.Queries {
		response.Responses[q.RefID] = p.query(q)
	}

	return response, nil
}

func (p *pluginQueryDataMulti) query(q backend.DataQuery) backend.DataResponse {
	var frames data.Frames

	for i := range framesPerResponse {
		frame := data.NewFrame("frame"+strconv.Itoa(i), data.NewField("value", nil, []int64{}))
		for i := int64(1); i <= q.MaxDataPoints; i++ {
			frame.AppendRow(i)
		}
		frames = append(frames, frame)
	}

	return backend.DataResponse{
		Frames: frames,
	}
}

// Sample plugin that implements QueryChunkedData
// This simulates a plugin that returns multiple frames.
type pluginQueryChunkedMulti struct{}

func (p *pluginQueryChunkedMulti) QueryChunkedData(ctx context.Context, req *backend.QueryChunkedDataRequest, w backend.ChunkedDataWriter) error {
	// loop over queries and execute them individually.
	for _, q := range req.Queries {
		if err := p.queryChunked(ctx, q, w); err != nil {
			return err
		}
	}

	return nil
}

func (p *pluginQueryChunkedMulti) queryChunked(ctx context.Context, q backend.DataQuery, w backend.ChunkedDataWriter) error {
	for i := range framesPerResponse {
		if err := p.writeFrameWithNumber(ctx, i, q, w); err != nil {
			return err
		}
	}

	return nil
}

func (p *pluginQueryChunkedMulti) writeFrameWithNumber(ctx context.Context, frameNum int, q backend.DataQuery, w backend.ChunkedDataWriter) error {
	frameID := strconv.Itoa(frameNum)
	frame := data.NewFrame("frame"+frameID, data.NewField("value", nil, []int64{}))
	if err := w.WriteFrame(ctx, q.RefID, frameID, frame); err != nil {
		return err
	}

	const chunkSize = 1000
	count := 0

	for i := int64(1); i <= q.MaxDataPoints; i++ {
		frame.AppendRow(i)

		count++
		if count >= chunkSize {
			if err := w.WriteFrame(ctx, q.RefID, frameID, frame); err != nil {
				return err
			}
			frame = frame.EmptyCopy()
			count = 0
		}
	}

	// Remaining rows
	if count > 0 {
		if err := w.WriteFrame(ctx, q.RefID, frameID, frame); err != nil {
			return err
		}
	}

	return nil
}

// TestAccumulateFrameIDRule verifies that AccumulateArrow and AccumulateJSON apply the frame ID rule of
// QueryChunkedDataResponse to the chunks of the SDK writer.
func TestAccumulateFrameIDRule(t *testing.T) {
	ctx := context.Background()
	errBadQuery := backend.DownstreamError(errors.New("bad query"))
	errPlugin := errors.New("plugin failed")

	frame := func(name string, values ...int64) *data.Frame {
		return data.NewFrame(name, data.NewField("value", nil, values))
	}
	wantFrame := func(refID, name string, values ...int64) *data.Frame {
		f := frame(name, values...)
		f.RefID = refID
		return f
	}

	type result struct {
		frames      data.Frames
		status      backend.Status
		err         string
		errorSource backend.ErrorSource
	}

	tests := []struct {
		name string
		// write sends the chunks in order. raw sends a frame chunk that the writer cannot send.
		write func(w backend.ChunkedDataWriter, raw func(rawChunk)) error
		want  map[string]result
	}{
		{
			name: "one frame in many chunks",
			write: func(w backend.ChunkedDataWriter, _ func(rawChunk)) error {
				return errors.Join(
					w.WriteFrame(ctx, "A", "1", frame("table", 1, 2)),
					w.WriteFrame(ctx, "A", "1", frame("table", 3)),
					w.WriteFrame(ctx, "A", "1", frame("table", 4, 5)),
				)
			},
			want: map[string]result{
				"A": {frames: data.Frames{wantFrame("A", "table", 1, 2, 3, 4, 5)}, status: backend.StatusOK},
			},
		},
		{
			name: "many frames for one refID",
			write: func(w backend.ChunkedDataWriter, _ func(rawChunk)) error {
				return errors.Join(
					w.WriteFrame(ctx, "A", "1", frame("series1", 1)),
					w.WriteFrame(ctx, "A", "2", frame("series2", 2)),
					w.WriteFrame(ctx, "A", "2", frame("series2", 3)),
					w.WriteFrame(ctx, "A", "3", frame("series3", 4)),
				)
			},
			want: map[string]result{
				"A": {frames: data.Frames{
					wantFrame("A", "series1", 1),
					wantFrame("A", "series2", 2, 3),
					wantFrame("A", "series3", 4),
				}, status: backend.StatusOK},
			},
		},
		{
			name: "alternating frame IDs",
			write: func(w backend.ChunkedDataWriter, _ func(rawChunk)) error {
				return errors.Join(
					w.WriteFrame(ctx, "A", "x", frame("x", 1)),
					w.WriteFrame(ctx, "A", "y", frame("y", 10)),
					w.WriteFrame(ctx, "A", "x", frame("x", 2)),
				)
			},
			want: map[string]result{
				"A": {frames: data.Frames{wantFrame("A", "x", 1, 2), wantFrame("A", "y", 10)}, status: backend.StatusOK},
			},
		},
		{
			name: "same frame ID for two refIDs",
			write: func(w backend.ChunkedDataWriter, _ func(rawChunk)) error {
				return errors.Join(
					w.WriteFrame(ctx, "A", "1", frame("a", 1)),
					w.WriteFrame(ctx, "B", "1", frame("b", 2)),
					w.WriteFrame(ctx, "A", "1", frame("a", 3)),
				)
			},
			want: map[string]result{
				"A": {frames: data.Frames{wantFrame("A", "a", 1, 3)}, status: backend.StatusOK},
				"B": {frames: data.Frames{wantFrame("B", "b", 2)}, status: backend.StatusOK},
			},
		},
		{
			name: "frames without a frame ID",
			write: func(_ backend.ChunkedDataWriter, raw func(rawChunk)) error {
				raw(rawChunk{refID: "A", status: backend.StatusOK, frame: frame("first", 1)})
				raw(rawChunk{refID: "A", status: backend.StatusOK, frame: frame("second", 2)})
				return nil
			},
			want: map[string]result{
				"A": {frames: data.Frames{wantFrame("A", "first", 1), wantFrame("A", "second", 2)}, status: backend.StatusOK},
			},
		},
		{
			name: "error after frames",
			write: func(w backend.ChunkedDataWriter, _ func(rawChunk)) error {
				return errors.Join(
					w.WriteFrame(ctx, "A", "1", frame("table", 1)),
					w.WriteFrame(ctx, "A", "1", frame("table", 2)),
					w.WriteError(ctx, "A", backend.StatusBadRequest, errBadQuery),
				)
			},
			want: map[string]result{
				"A": {
					frames:      data.Frames{wantFrame("A", "table", 1, 2)},
					status:      backend.StatusBadRequest,
					err:         errBadQuery.Error(),
					errorSource: backend.ErrorSourceDownstream,
				},
			},
		},
		{
			name: "only an error",
			write: func(w backend.ChunkedDataWriter, _ func(rawChunk)) error {
				return errors.Join(
					w.WriteError(ctx, "A", backend.StatusUnauthorized, errBadQuery),
				)
			},
			want: map[string]result{
				"A": {status: backend.StatusUnauthorized, err: errBadQuery.Error(), errorSource: backend.ErrorSourceDownstream},
			},
		},
		{
			name: "frame after an error",
			write: func(w backend.ChunkedDataWriter, _ func(rawChunk)) error {
				return errors.Join(
					w.WriteError(ctx, "A", backend.StatusBadRequest, errBadQuery),
					w.WriteFrame(ctx, "A", "1", frame("table", 1)),
				)
			},
			want: map[string]result{
				"A": {
					frames:      data.Frames{wantFrame("A", "table", 1)},
					status:      backend.StatusBadRequest,
					err:         errBadQuery.Error(),
					errorSource: backend.ErrorSourceDownstream,
				},
			},
		},
		{
			name: "error without a status",
			write: func(w backend.ChunkedDataWriter, _ func(rawChunk)) error {
				return errors.Join(
					w.WriteError(ctx, "A", 0, errPlugin),
				)
			},
			want: map[string]result{
				"A": {status: backend.StatusInternal, err: errPlugin.Error(), errorSource: backend.ErrorSourceFromError(errPlugin)},
			},
		},
		{
			name: "error without a status after an error",
			write: func(w backend.ChunkedDataWriter, _ func(rawChunk)) error {
				return errors.Join(
					w.WriteError(ctx, "A", backend.StatusBadRequest, errBadQuery),
					w.WriteError(ctx, "A", 0, errPlugin),
				)
			},
			// The status and the error source of the first error do not stay.
			want: map[string]result{
				"A": {status: backend.StatusInternal, err: errPlugin.Error(), errorSource: backend.ErrorSourceFromError(errPlugin)},
			},
		},
		{
			name: "failure status without an error before a frame",
			write: func(w backend.ChunkedDataWriter, _ func(rawChunk)) error {
				return errors.Join(
					w.WriteError(ctx, "A", backend.StatusUnauthorized, nil),
					w.WriteFrame(ctx, "A", "1", frame("table", 1)),
				)
			},
			want: map[string]result{
				"A": {frames: data.Frames{wantFrame("A", "table", 1)}, status: backend.StatusUnauthorized},
			},
		},
		{
			name: "frame with a failure status before another frame",
			write: func(_ backend.ChunkedDataWriter, raw func(rawChunk)) error {
				raw(rawChunk{refID: "A", frameID: "1", status: backend.StatusUnauthorized, frame: frame("table", 1)})
				raw(rawChunk{refID: "A", frameID: "1", status: backend.StatusOK, dataOnly: true, frame: frame("table", 2)})
				return nil
			},
			want: map[string]result{
				"A": {frames: data.Frames{wantFrame("A", "table", 1, 2)}, status: backend.StatusUnauthorized},
			},
		},
		{
			name: "frames without a status",
			write: func(_ backend.ChunkedDataWriter, raw func(rawChunk)) error {
				raw(rawChunk{refID: "A", frameID: "1", frame: frame("table", 1)})
				raw(rawChunk{refID: "A", frameID: "1", dataOnly: true, frame: frame("table", 2)})
				return nil
			},
			want: map[string]result{
				"A": {frames: data.Frames{wantFrame("A", "table", 1, 2)}, status: backend.StatusOK},
			},
		},
	}

	formats := []struct {
		name       string
		format     backend.DataFrameFormat
		accumulate func(iter.Seq2[*pluginv2.QueryChunkedDataResponse, error]) (*backend.QueryDataResponse, error)
	}{
		{name: "arrow", format: backend.DataFrameFormat_ARROW, accumulate: AccumulateArrow},
		{name: "json", format: backend.DataFrameFormat_JSON, accumulate: AccumulateJSON},
	}

	for _, tt := range tests {
		for _, f := range formats {
			t.Run(tt.name+"/"+f.name, func(t *testing.T) {
				var chunks []*pluginv2.QueryChunkedDataResponse
				w := backend.NewChunkedDataWriter(f.format, func(chunk *pluginv2.QueryChunkedDataResponse) error {
					chunks = append(chunks, chunk)
					return nil
				})
				require.NoError(t, tt.write(w, func(c rawChunk) {
					chunks = append(chunks, encodeRawChunk(t, f.format, c))
				}))

				got, err := f.accumulate(chunkSeq(chunks))
				require.NoError(t, err)
				require.Len(t, got.Responses, len(tt.want))
				for refID, want := range tt.want {
					rsp, ok := got.Responses[refID]
					require.True(t, ok, "missing refID %s", refID)
					if diff := cmp.Diff(want.frames, rsp.Frames, data.FrameTestCompareOptions()...); diff != "" {
						t.Errorf("frames of refID %s mismatch (-want +got):\n%s", refID, diff)
					}
					require.Equal(t, want.status, rsp.Status)
					require.Equal(t, want.errorSource, rsp.ErrorSource)
					if want.err == "" {
						require.NoError(t, rsp.Error)
					} else {
						require.EqualError(t, rsp.Error, want.err)
					}
				}
			})
		}
	}
}

// TestAccumulateRejectsMismatchedFields verifies that a later chunk of a frame must have the fields of the first chunk.
func TestAccumulateRejectsMismatchedFields(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name         string
		first, later *data.Frame
	}{
		{
			name:  "other field type",
			first: data.NewFrame("table", data.NewField("value", nil, []int64{1})),
			later: data.NewFrame("table", data.NewField("value", nil, []string{"a"})),
		},
		{
			name: "fewer fields",
			first: data.NewFrame("table",
				data.NewField("value", nil, []int64{1}),
				data.NewField("other", nil, []int64{2}),
			),
			later: data.NewFrame("table", data.NewField("value", nil, []int64{3})),
		},
	}

	formats := []struct {
		name       string
		format     backend.DataFrameFormat
		accumulate func(iter.Seq2[*pluginv2.QueryChunkedDataResponse, error]) (*backend.QueryDataResponse, error)
	}{
		{name: "arrow", format: backend.DataFrameFormat_ARROW, accumulate: AccumulateArrow},
		{name: "json", format: backend.DataFrameFormat_JSON, accumulate: AccumulateJSON},
	}

	for _, tt := range tests {
		for _, f := range formats {
			t.Run(tt.name+"/"+f.name, func(t *testing.T) {
				var chunks []*pluginv2.QueryChunkedDataResponse
				w := backend.NewChunkedDataWriter(f.format, func(chunk *pluginv2.QueryChunkedDataResponse) error {
					chunks = append(chunks, chunk)
					return nil
				})
				require.NoError(t, w.WriteFrame(ctx, "A", "1", tt.first))
				require.NoError(t, w.WriteFrame(ctx, "A", "1", tt.later))

				_, err := f.accumulate(chunkSeq(chunks))
				require.Error(t, err)
			})
		}
	}
}

// TestAccumulateJoinsContinuedFrames verifies that a frame with Meta.Continues joins the earlier frame, at the
// position of the earlier frame.
func TestAccumulateJoinsContinuedFrames(t *testing.T) {
	ctx := context.Background()
	fillValue := 0.5
	series := func(metric string, values ...float64) *data.Field {
		return data.NewField("value", data.Labels{"metric": metric}, values)
	}
	frame := func(meta *data.FrameMeta, fields ...*data.Field) *data.Frame {
		return data.NewFrame("series", fields...).SetMeta(meta)
	}
	continues := func(frameID string, fields ...int) *data.FrameMeta {
		return &data.FrameMeta{Continues: &data.FrameContinuation{FrameID: frameID, Fields: fields, FillValue: &fillValue}}
	}
	withRefID := func(f *data.Frame, refID string) *data.Frame {
		f.RefID = refID
		return f
	}

	formats := []struct {
		name       string
		format     backend.DataFrameFormat
		accumulate func(iter.Seq2[*pluginv2.QueryChunkedDataResponse, error]) (*backend.QueryDataResponse, error)
	}{
		{name: "arrow", format: backend.DataFrameFormat_ARROW, accumulate: AccumulateArrow},
		{name: "json", format: backend.DataFrameFormat_JSON, accumulate: AccumulateJSON},
	}

	for _, f := range formats {
		t.Run(f.name, func(t *testing.T) {
			var chunks []*pluginv2.QueryChunkedDataResponse
			w := backend.NewChunkedDataWriter(f.format, func(chunk *pluginv2.QueryChunkedDataResponse) error {
				chunks = append(chunks, chunk)
				return nil
			})
			require.NoError(t, errors.Join(
				w.WriteFrame(ctx, "A", "1", frame(nil, series("a", 1, 2))),
				w.WriteFrame(ctx, "B", "1", frame(nil, series("a", 100))),
				w.WriteFrame(ctx, "A", "x", data.NewFrame("other", data.NewField("count", nil, []int64{7}))),
				w.WriteFrame(ctx, "A", "1", frame(nil, series("a", 3))),
				w.WriteFrame(ctx, "A", "2", frame(continues("1", 0, -1), series("a", 4), series("b", 40))),
				// The receiver ignores the meta of a later chunk, so this chunk does not join again.
				w.WriteFrame(ctx, "A", "2", frame(continues("1", 0, -1), series("a", 5), series("b", 50))),
				w.WriteFrame(ctx, "A", "3", frame(continues("2", 0, 1, -1), series("a", 6), series("b", 60), series("c", 600))),
			))

			got, err := f.accumulate(chunkSeq(chunks))
			require.NoError(t, err)

			want := map[string]data.Frames{
				"A": {
					withRefID(frame(nil,
						series("a", 1, 2, 3, 4, 5, 6),
						series("b", 0.5, 0.5, 0.5, 40, 50, 60),
						series("c", 0.5, 0.5, 0.5, 0.5, 0.5, 600),
					), "A"),
					withRefID(data.NewFrame("other", data.NewField("count", nil, []int64{7})), "A"),
				},
				"B": {withRefID(frame(nil, series("a", 100)), "B")},
			}
			require.Len(t, got.Responses, len(want))
			for refID, frames := range want {
				if diff := cmp.Diff(frames, got.Responses[refID].Frames, data.FrameTestCompareOptions()...); diff != "" {
					t.Errorf("frames of refID %s mismatch (-want +got):\n%s", refID, diff)
				}
			}
		})

		// The SDK writer rejects these streams, so the test sends raw chunks.
		for _, tc := range []struct {
			name   string
			chunks []rawChunk
			err    string
		}{
			{
				name: "unknown earlier frame",
				chunks: []rawChunk{
					{refID: "A", frameID: "1", frame: frame(nil, series("a", 1))},
					{refID: "A", frameID: "2", frame: frame(continues("9", 0, -1), series("a", 2), series("b", 3))},
				},
				err: `frame "2" of refID "A" continues the unknown frame "9"`,
			},
			{
				name: "chunk of a continued frame",
				chunks: []rawChunk{
					{refID: "A", frameID: "1", frame: frame(nil, series("a", 1))},
					{refID: "A", frameID: "2", frame: frame(continues("1", 0, -1), series("a", 2), series("b", 3))},
					{refID: "A", frameID: "1", dataOnly: true, frame: frame(nil, series("a", 4))},
				},
				err: `frame "1" of refID "A" was continued by frame "2", so it takes no more chunks`,
			},
			{
				name: "second continuation of a frame",
				chunks: []rawChunk{
					{refID: "A", frameID: "1", frame: frame(nil, series("a", 1))},
					{refID: "A", frameID: "2", frame: frame(continues("1", 0, -1), series("a", 2), series("b", 3))},
					{refID: "A", frameID: "3", frame: frame(continues("1", 0, -1), series("a", 4), series("c", 5))},
				},
				err: `frame "3" of refID "A" continues frame "1", which frame "2" already continued`,
			},
		} {
			t.Run(f.name+" "+tc.name, func(t *testing.T) {
				chunks := make([]*pluginv2.QueryChunkedDataResponse, len(tc.chunks))
				for i, c := range tc.chunks {
					chunks[i] = encodeRawChunk(t, f.format, c)
				}
				_, err := f.accumulate(chunkSeq(chunks))
				require.EqualError(t, err, tc.err)
			})
		}
	}
}

// TestAccumulateKeepsFramesWithoutIDSeparate verifies that a frame without a frame ID stays a separate frame, also
// when its meta has Continues, and that the earlier frame still takes chunks.
func TestAccumulateKeepsFramesWithoutIDSeparate(t *testing.T) {
	series := func(metric string, values ...float64) *data.Field {
		return data.NewField("value", data.Labels{"metric": metric}, values)
	}
	withoutID := func() *data.Frame {
		return data.NewFrame("series", series("a", 2), series("b", 3)).SetMeta(&data.FrameMeta{
			Continues: &data.FrameContinuation{FrameID: "1", Fields: []int{0, -1}},
		})
	}

	for name, format := range map[string]backend.DataFrameFormat{"arrow": backend.DataFrameFormat_ARROW, "json": backend.DataFrameFormat_JSON} {
		accumulate := AccumulateArrow
		if format == backend.DataFrameFormat_JSON {
			accumulate = AccumulateJSON
		}
		t.Run(name, func(t *testing.T) {
			chunks := []*pluginv2.QueryChunkedDataResponse{
				encodeRawChunk(t, format, rawChunk{refID: "A", frameID: "1", frame: data.NewFrame("series", series("a", 1))}),
				encodeRawChunk(t, format, rawChunk{refID: "A", frame: withoutID()}),
				encodeRawChunk(t, format, rawChunk{refID: "A", frameID: "1", dataOnly: true, frame: data.NewFrame("series", series("a", 4))}),
			}

			got, err := accumulate(chunkSeq(chunks))
			require.NoError(t, err)

			first := data.NewFrame("series", series("a", 1, 4))
			first.RefID = "A"
			separate := withoutID()
			separate.RefID = "A"
			if diff := cmp.Diff(data.Frames{first, separate}, got.Responses["A"].Frames, data.FrameTestCompareOptions()...); diff != "" {
				t.Errorf("frames mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestQueryChunkedDataErrorAfterFrames verifies that QueryData and QueryChunkedData return the same response when
// an error follows the frames of a query.
func TestQueryChunkedDataErrorAfterFrames(t *testing.T) {
	tpQueryData := newTestPlugin(t, &pluginQueryDataError{})
	defer func() {
		if err := tpQueryData.Shutdown(); err != nil {
			t.Error("failed to shutdown plugin", err)
		}
	}()

	tpQueryChunked := newTestPlugin(t, &pluginQueryChunkedError{})
	defer func() {
		if err := tpQueryChunked.Shutdown(); err != nil {
			t.Error("failed to shutdown plugin", err)
		}
	}()

	ctx := context.Background()
	pCtx := backend.PluginContext{DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{UID: "1"}}
	queries := []backend.DataQuery{{RefID: "A", MaxDataPoints: 3}, {RefID: "B", MaxDataPoints: 1}}

	want, err := tpQueryData.Client.QueryData(ctx, &backend.QueryDataRequest{PluginContext: pCtx, Queries: queries})
	require.NoError(t, err)

	errorText := cmp.Comparer(func(a, b error) bool {
		if a == nil || b == nil {
			return a == nil && b == nil
		}
		return a.Error() == b.Error()
	})

	for _, format := range []backend.DataFrameFormat{backend.DataFrameFormat_ARROW, backend.DataFrameFormat_JSON} {
		got, err := tpQueryChunked.Client.QueryChunkedData(ctx, &backend.QueryChunkedDataRequest{
			PluginContext: pCtx,
			Queries:       queries,
			Format:        format,
		})
		require.NoError(t, err)
		if diff := cmp.Diff(want, got, cmp.AllowUnexported(data.Field{}), errorText); diff != "" {
			t.Errorf("QueryData vs QueryChunkedData (format %d) mismatch (-want +got):\n%s", format, diff)
		}
	}
}

// TestQueryChunkedDataInstanceErrorSourceParity verifies that QueryData and QueryChunkedData
// both preserve per-query ErrorWithSource attribution and derived HTTP status when instance
// creation fails.
func TestQueryChunkedDataInstanceErrorSourceParity(t *testing.T) {
	cases := []struct {
		name       string
		factoryErr error
		wantSource backend.ErrorSource
		wantStatus backend.Status
	}{
		{
			name:       "downstream error",
			factoryErr: backend.DownstreamError(errors.New("ORA-01017: invalid username/password")),
			wantSource: backend.ErrorSourceDownstream,
			wantStatus: backend.StatusInternal,
		},
		{
			name:       "plugin error",
			factoryErr: backend.PluginError(errors.New("invalid plugin configuration")),
			wantSource: backend.ErrorSourcePlugin,
			wantStatus: backend.StatusInternal,
		},
		{
			name:       "wrapped ECONNREFUSED downstream error",
			factoryErr: backend.DownstreamError(fmt.Errorf("connect: %w", syscall.ECONNREFUSED)),
			wantSource: backend.ErrorSourceDownstream,
			wantStatus: backend.StatusBadGateway,
		},
		{
			name:       "deadline exceeded downstream error",
			factoryErr: backend.DownstreamError(context.DeadlineExceeded),
			wantSource: backend.ErrorSourceDownstream,
			wantStatus: backend.StatusTimeout,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port, err := testutil.GetFreePort()
			require.NoError(t, err)
			addr := "127.0.0.1:" + strconv.Itoa(port)

			prometheus.DefaultRegisterer = prometheus.NewRegistry()

			factory := datasource.InstanceFactoryFunc(func(context.Context, backend.DataSourceInstanceSettings) (instancemgmt.Instance, error) {
				return nil, tc.factoryErr
			})
			tp, err := Manage(factory, ManageOpts{Address: addr})
			require.NoError(t, err)
			defer func() {
				if err := tp.Shutdown(); err != nil {
					t.Error("failed to shutdown plugin", err)
				}
			}()

			ctx := context.Background()
			pCtx := backend.PluginContext{DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{UID: "1"}}
			queries := []backend.DataQuery{{RefID: "A"}, {RefID: "B"}}

			want, err := tp.Client.QueryData(ctx, &backend.QueryDataRequest{PluginContext: pCtx, Queries: queries})
			require.NoError(t, err)
			require.Contains(t, want.Responses, "A")
			require.Equal(t, tc.wantSource, want.Responses["A"].ErrorSource)
			require.Equal(t, tc.wantStatus, want.Responses["A"].Status)

			for _, format := range []backend.DataFrameFormat{backend.DataFrameFormat_ARROW, backend.DataFrameFormat_JSON} {
				got, err := tp.Client.QueryChunkedData(ctx, &backend.QueryChunkedDataRequest{
					PluginContext: pCtx,
					Queries:       queries,
					Format:        format,
				})
				require.NoError(t, err)
				require.Len(t, got.Responses, len(want.Responses))
				require.Contains(t, got.Responses, "A")
				require.EqualError(t, got.Responses["A"].Error, want.Responses["A"].Error.Error())
				require.Equal(t, tc.wantSource, got.Responses["A"].ErrorSource)
				require.Equal(t, want.Responses["A"].Status, got.Responses["A"].Status)
			}
		})
	}
}

// chunkSeq returns the chunks as the stream that the accumulators read.
func chunkSeq(chunks []*pluginv2.QueryChunkedDataResponse) iter.Seq2[*pluginv2.QueryChunkedDataResponse, error] {
	return func(yield func(*pluginv2.QueryChunkedDataResponse, error) bool) {
		for _, chunk := range chunks {
			if !yield(chunk, nil) {
				return
			}
		}
	}
}

// rawChunk is a frame chunk that the SDK writer cannot send, because it has no frame ID or a status other than 200.
// Other producers can send such chunks, so the receivers must accept them.
type rawChunk struct {
	refID   string
	frameID string
	status  backend.Status
	// dataOnly leaves out the schema in JSON, as the writer does for a later chunk of a frame.
	dataOnly bool
	frame    *data.Frame
}

func encodeRawChunk(t *testing.T, format backend.DataFrameFormat, c rawChunk) *pluginv2.QueryChunkedDataResponse {
	t.Helper()
	c.frame.SetRefID(c.refID)

	var b []byte
	var err error
	switch {
	case format == backend.DataFrameFormat_ARROW:
		b, err = c.frame.MarshalArrow()
	case c.dataOnly:
		b, err = data.FrameToJSON(c.frame, data.IncludeDataOnly)
	default:
		b, err = data.FrameToJSON(c.frame, data.IncludeAll)
	}
	require.NoError(t, err)

	return &pluginv2.QueryChunkedDataResponse{
		RefId:   c.refID,
		FrameId: c.frameID,
		Frame:   b,
		Status:  int32(c.status), //nolint:gosec // HTTP status codes fit in int32
		Format:  pluginv2.DataFrameFormat(format),
	}
}

var errQueryAfterFrames = backend.DownstreamError(errors.New("query failed after some rows"))

// Sample plugin that implements QueryData
// This simulates a plugin that returns a frame and an error for each query.
type pluginQueryDataError struct{}

func (p *pluginQueryDataError) QueryData(_ context.Context, req *backend.QueryDataRequest) (*backend.QueryDataResponse, error) {
	response := backend.NewQueryDataResponse()
	for _, q := range req.Queries {
		frame := data.NewFrame("frame", data.NewField("value", nil, []int64{}))
		for i := int64(1); i <= q.MaxDataPoints; i++ {
			frame.AppendRow(i)
		}
		response.Responses[q.RefID] = backend.DataResponse{
			Frames:      data.Frames{frame},
			Error:       errQueryAfterFrames,
			Status:      backend.StatusBadRequest,
			ErrorSource: backend.ErrorSourceDownstream,
		}
	}
	return response, nil
}

// Sample plugin that implements QueryChunkedData
// This simulates a plugin that writes one row per chunk, and then an error for each query.
type pluginQueryChunkedError struct{}

func (p *pluginQueryChunkedError) QueryChunkedData(ctx context.Context, req *backend.QueryChunkedDataRequest, w backend.ChunkedDataWriter) error {
	for _, q := range req.Queries {
		for i := int64(1); i <= q.MaxDataPoints; i++ {
			frame := data.NewFrame("frame", data.NewField("value", nil, []int64{i}))
			if err := w.WriteFrame(ctx, q.RefID, "1", frame); err != nil {
				return err
			}
		}
		if err := w.WriteError(ctx, q.RefID, backend.StatusBadRequest, errQueryAfterFrames); err != nil {
			return err
		}
	}
	return nil
}

// TestAccumulateMergesStatus verifies how the status, the error, and the error source of a sequence of chunks combine.
func TestAccumulateMergesStatus(t *testing.T) {
	frameChunk := func(status backend.Status) *pluginv2.QueryChunkedDataResponse {
		return &pluginv2.QueryChunkedDataResponse{RefId: "A", Status: int32(status)} //nolint:gosec // HTTP status codes fit in int32
	}
	errorChunk := func(status backend.Status, msg string, source backend.ErrorSource) *pluginv2.QueryChunkedDataResponse {
		return &pluginv2.QueryChunkedDataResponse{RefId: "A", Status: int32(status), Error: msg, ErrorSource: string(source)} //nolint:gosec // HTTP status codes fit in int32
	}

	tests := []struct {
		name        string
		chunks      []*pluginv2.QueryChunkedDataResponse
		status      backend.Status
		err         string
		errorSource backend.ErrorSource
	}{
		{
			name:   "no status",
			chunks: []*pluginv2.QueryChunkedDataResponse{frameChunk(0), frameChunk(0)},
			status: backend.StatusOK,
		},
		{
			name:   "failure without an error, then 200",
			chunks: []*pluginv2.QueryChunkedDataResponse{frameChunk(backend.StatusUnauthorized), frameChunk(backend.StatusOK)},
			status: backend.StatusUnauthorized,
		},
		{
			name:   "two failures without an error",
			chunks: []*pluginv2.QueryChunkedDataResponse{frameChunk(backend.StatusUnauthorized), frameChunk(backend.StatusForbidden)},
			status: backend.StatusUnauthorized,
		},
		{
			name:   "error without a status",
			chunks: []*pluginv2.QueryChunkedDataResponse{errorChunk(0, "failed", "")},
			status: backend.StatusInternal,
			err:    "failed",
		},
		{
			name:        "error, then 200",
			chunks:      []*pluginv2.QueryChunkedDataResponse{errorChunk(backend.StatusBadRequest, "bad query", backend.ErrorSourceDownstream), frameChunk(backend.StatusOK)},
			status:      backend.StatusBadRequest,
			err:         "bad query",
			errorSource: backend.ErrorSourceDownstream,
		},
		{
			name:   "error, then a failure without an error",
			chunks: []*pluginv2.QueryChunkedDataResponse{errorChunk(backend.StatusBadRequest, "bad query", ""), frameChunk(backend.StatusForbidden)},
			status: backend.StatusBadRequest,
			err:    "bad query",
		},
		{
			name:   "error with a status, then an error without a status or a source",
			chunks: []*pluginv2.QueryChunkedDataResponse{errorChunk(backend.StatusBadRequest, "bad query", backend.ErrorSourceDownstream), errorChunk(0, "failed", "")},
			status: backend.StatusInternal,
			err:    "failed",
		},
		{
			name:        "failure without an error, then an error without a status",
			chunks:      []*pluginv2.QueryChunkedDataResponse{frameChunk(backend.StatusUnauthorized), errorChunk(0, "failed", backend.ErrorSourcePlugin)},
			status:      backend.StatusInternal,
			err:         "failed",
			errorSource: backend.ErrorSourcePlugin,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The chunks have no frame, so the format of the accumulator does not matter.
			got, err := AccumulateArrow(chunkSeq(tt.chunks))
			require.NoError(t, err)
			rsp := got.Responses["A"]
			require.Equal(t, tt.status, rsp.Status)
			require.Equal(t, tt.errorSource, rsp.ErrorSource)
			if tt.err == "" {
				require.NoError(t, rsp.Error)
			} else {
				require.EqualError(t, rsp.Error, tt.err)
			}
		})
	}
}

func TestAccumulateLateNotices(t *testing.T) {
	ctx := context.Background()
	n1 := data.Notice{Severity: data.NoticeSeverityInfo, Text: "initial"}
	n2 := data.Notice{Severity: data.NoticeSeverityWarning, Text: "row limit reached"}
	n3 := data.Notice{Severity: data.NoticeSeverityWarning, Text: "trailing notice"}

	for name, format := range map[string]backend.DataFrameFormat{
		"arrow": backend.DataFrameFormat_ARROW,
		"json":  backend.DataFrameFormat_JSON,
	} {
		accumulate := AccumulateArrow
		if format == backend.DataFrameFormat_JSON {
			accumulate = AccumulateJSON
		}

		t.Run(name+"/same frame and zero-row chunk", func(t *testing.T) {
			var chunks []*pluginv2.QueryChunkedDataResponse
			w := backend.NewChunkedDataWriter(format, func(chunk *pluginv2.QueryChunkedDataResponse) error {
				chunks = append(chunks, chunk)
				return nil
			})

			require.NoError(t, w.WriteFrame(ctx, "A", "1",
				data.NewFrame("first", data.NewField("v", nil, []int64{1})).SetMeta(&data.FrameMeta{
					ExecutedQueryString: "SELECT 1",
					Notices:             []data.Notice{n1},
				}),
			))
			require.NoError(t, w.WriteFrame(ctx, "A", "1",
				data.NewFrame("ignored", data.NewField("v", nil, []int64{2})).SetMeta(&data.FrameMeta{
					ExecutedQueryString: "IGNORED",
				}),
			))
			require.NoError(t, w.WriteFrame(ctx, "A", "1",
				data.NewFrame("ignored2", data.NewField("v", nil, []int64{3})).SetMeta(&data.FrameMeta{
					ExecutedQueryString: "IGNORED2",
					Notices:             []data.Notice{n2},
				}),
			))
			require.NoError(t, w.WriteFrame(ctx, "A", "1",
				data.NewFrame("ignored3", data.NewField("v", nil, []int64{})).SetMeta(&data.FrameMeta{
					Notices: []data.Notice{n3},
				}),
			))

			got, err := accumulate(chunkSeq(chunks))
			require.NoError(t, err)

			want := data.NewFrame("first", data.NewField("v", nil, []int64{1, 2, 3})).
				SetRefID("A").
				SetMeta(&data.FrameMeta{
					ExecutedQueryString: "SELECT 1",
					Notices:             []data.Notice{n1, n2, n3},
				})
			if diff := cmp.Diff(data.Frames{want}, got.Responses["A"].Frames, data.FrameTestCompareOptions()...); diff != "" {
				t.Errorf("frames mismatch (-want +got):\n%s", diff)
			}
		})

		t.Run(name+"/continuation frame notices", func(t *testing.T) {
			var chunks []*pluginv2.QueryChunkedDataResponse
			w := backend.NewChunkedDataWriter(format, func(chunk *pluginv2.QueryChunkedDataResponse) error {
				chunks = append(chunks, chunk)
				return nil
			})

			require.NoError(t, w.WriteFrame(ctx, "A", "1",
				data.NewFrame("series", data.NewField("a", nil, []int64{1})).SetMeta(&data.FrameMeta{
					ExecutedQueryString: "SELECT 1",
					Notices:             []data.Notice{n1},
				}),
			))
			require.NoError(t, w.WriteFrame(ctx, "A", "2",
				data.NewFrame("ignored",
					data.NewField("a", nil, []int64{2}),
					data.NewField("b", nil, []int64{20}),
				).SetMeta(&data.FrameMeta{
					ExecutedQueryString: "IGNORED",
					Continues:           &data.FrameContinuation{FrameID: "1", Fields: []int{0, -1}},
					Notices:             []data.Notice{n2},
				}),
			))
			require.NoError(t, w.WriteFrame(ctx, "A", "2",
				data.NewFrame("ignored",
					data.NewField("a", nil, []int64{3}),
					data.NewField("b", nil, []int64{30}),
				).SetMeta(&data.FrameMeta{
					Notices: []data.Notice{n3},
				}),
			))

			got, err := accumulate(chunkSeq(chunks))
			require.NoError(t, err)

			want := data.NewFrame("series",
				data.NewField("a", nil, []int64{1, 2, 3}),
				data.NewField("b", nil, []int64{0, 20, 30}),
			).SetRefID("A").SetMeta(&data.FrameMeta{
				ExecutedQueryString: "SELECT 1",
				Notices:             []data.Notice{n1, n2, n3},
			})
			if diff := cmp.Diff(data.Frames{want}, got.Responses["A"].Frames, data.FrameTestCompareOptions()...); diff != "" {
				t.Errorf("frames mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
