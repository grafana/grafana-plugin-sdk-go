package testapp

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

var _ pluginproto.DataServiceServer = (*handlers)(nil)

// tracerName is the test app's tracer. It makes a span for each query, so a trace of a request
// shows its queries run at the same time.
const tracerName = "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/testapp"

// Query is the model of a data query, in DataQuery.json. Every field is optional.
type Query struct {
	// Chunks is the number of chunks the frame is sent in. The default is 5.
	Chunks int `json:"chunks,omitempty"`
	// Rows is the number of rows in each chunk. The default is 10.
	Rows int `json:"rows,omitempty"`
	// DelayMS is the time to wait before each chunk after the first, in milliseconds.
	// The default is 500.
	DelayMS int `json:"delayMs,omitempty"`
	// Error, if set, is sent as the query's error after its chunks.
	Error string `json:"error,omitempty"`
}

const (
	defaultChunks  = 5
	defaultRows    = 10
	defaultDelayMS = 500
	maxRows        = 10_000
)

// QueryChunkedData answers each query with a sine wave over its time range, sent as one frame in
// several chunks with a delay between them, so a client can watch the rows arrive. The queries run
// at the same time, so their chunks interleave. The settings scale the wave and give its unit;
// invalid settings are each query's error.
func (a *handlers) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	ctx := stream.Context()
	w := backend.NewChunkedDataWriter(frameFormat(req.GetFormat()), stream.Send)

	settings, err := readSettings(req.GetResource())
	if err != nil {
		for _, q := range req.GetQueries() {
			if err := w.WriteError(ctx, q.GetRefId(), http.StatusBadRequest, err); err != nil {
				return err
			}
		}
		return nil
	}

	var wg sync.WaitGroup
	errs := make([]error, len(req.GetQueries()))
	for i, q := range req.GetQueries() {
		wg.Go(func() {
			queries.WithLabelValues(q.GetQueryType()).Inc()
			errs[i] = runQuery(ctx, w, settings, q)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// runQuery writes the chunks of one query, in a span with an event for each chunk. A bad query is
// the query's error, not the request's: only a failed write, or a canceled request, fails the
// stream.
func runQuery(ctx context.Context, w backend.ChunkedDataWriter, settings Settings, q *pluginproto.DataQuery) error {
	refID := q.GetRefId()
	ctx, span := otel.Tracer(tracerName).Start(ctx, "query "+refID, trace.WithAttributes(attribute.String("refId", refID)))
	defer span.End()
	w = tracedWriter{ChunkedDataWriter: w, span: span}
	model := Query{Chunks: defaultChunks, Rows: defaultRows, DelayMS: defaultDelayMS}
	if len(q.GetJson()) > 0 {
		if err := json.Unmarshal(q.GetJson(), &model); err != nil {
			return w.WriteError(ctx, refID, http.StatusBadRequest, fmt.Errorf("query model: %w", err))
		}
	}
	if model.Chunks < 1 || model.Rows < 1 || model.Chunks*model.Rows > maxRows || model.DelayMS < 0 {
		return w.WriteError(ctx, refID, http.StatusBadRequest,
			fmt.Errorf("chunks and rows must be at least 1, with at most %d rows in all, and delayMs at least 0", maxRows))
	}

	from, to := timeRange(q.GetTimeRange())
	total := model.Chunks * model.Rows
	step := to.Sub(from) / time.Duration(max(total-1, 1))
	for c := range model.Chunks {
		if c > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(model.DelayMS) * time.Millisecond):
			}
		}
		times := make([]time.Time, model.Rows)
		values := make([]float64, model.Rows)
		for r := range model.Rows {
			n := c*model.Rows + r
			times[r] = from.Add(time.Duration(n) * step)
			values[r] = settings.Amplitude * math.Sin(2*math.Pi*float64(n)/float64(total))
		}
		value := data.NewField("value", nil, values)
		if settings.Unit != "" {
			value.SetConfig(&data.FieldConfig{Unit: settings.Unit})
		}
		frame := data.NewFrame(refID, data.NewField("time", nil, times), value)
		if c == 0 {
			frame.Meta = &data.FrameMeta{Type: data.FrameTypeTimeSeriesMulti}
		}
		if err := w.WriteFrame(ctx, refID, "wave", frame); err != nil {
			return err
		}
	}
	if model.Error != "" {
		return w.WriteError(ctx, refID, http.StatusInternalServerError, errors.New(model.Error))
	}
	return nil
}

// tracedWriter records each frame chunk and error a query writes in its span.
type tracedWriter struct {
	backend.ChunkedDataWriter
	span trace.Span
}

func (w tracedWriter) WriteFrame(ctx context.Context, refID, frameID string, frame *data.Frame) error {
	w.span.AddEvent("chunk", trace.WithAttributes(attribute.Int("rows", frame.Rows())))
	return w.ChunkedDataWriter.WriteFrame(ctx, refID, frameID, frame)
}

func (w tracedWriter) WriteError(ctx context.Context, refID string, status backend.Status, err error) error {
	if err != nil {
		w.span.SetStatus(codes.Error, err.Error())
	}
	return w.ChunkedDataWriter.WriteError(ctx, refID, status, err)
}

// timeRange returns the query's time range, or the last hour if it has none.
func timeRange(tr *pluginproto.TimeRange) (time.Time, time.Time) {
	if tr.GetToEpochMs() <= tr.GetFromEpochMs() {
		to := time.Now()
		return to.Add(-time.Hour), to
	}
	return time.UnixMilli(tr.GetFromEpochMs()), time.UnixMilli(tr.GetToEpochMs())
}

// frameFormat maps the requested format to the chunked writer's. Arrow, or no preference, means
// Arrow if the plugin imports data/arrow. The test app does not, so it always answers with JSON.
func frameFormat(f pluginproto.DataFrameFormat) backend.DataFrameFormat {
	if f == pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_JSON {
		return backend.DataFrameFormat_JSON
	}
	return backend.DataFrameFormat_ARROW
}
