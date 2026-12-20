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

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

var _ pluginproto.DataServiceServer = (*handlers)(nil)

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
	// Spectrum is the size of the spectrum computed for each chunk, which spends CPU in
	// proportion to its square. The default is 2048, about 20 ms; 0 computes none.
	Spectrum int `json:"spectrum,omitempty"`
}

const (
	defaultChunks  = 5
	defaultRows    = 10
	defaultDelayMS = 500
	maxRows        = 10_000
	// defaultSpectrum and maxSpectrum size each chunk's spectrum.
	defaultSpectrum = 2048
	maxSpectrum     = 8192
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

// runQuery writes the chunks of one query, in a span with a span for each chunk. A bad query is
// the query's error, not the request's: only a failed write, or a canceled request, fails the
// stream.
func runQuery(ctx context.Context, w backend.ChunkedDataWriter, settings Settings, q *pluginproto.DataQuery) error {
	refID := q.GetRefId()
	ctx, span := tracer().Start(ctx, "query "+refID, trace.WithAttributes(attribute.String("refId", refID)))
	defer span.End()
	w = tracedWriter{ChunkedDataWriter: w, span: span}
	model := Query{Chunks: defaultChunks, Rows: defaultRows, DelayMS: defaultDelayMS, Spectrum: defaultSpectrum}
	if len(q.GetJson()) > 0 {
		if err := json.Unmarshal(q.GetJson(), &model); err != nil {
			return w.WriteError(ctx, refID, http.StatusBadRequest, fmt.Errorf("query model: %w", err))
		}
	}
	if model.Chunks < 1 || model.Rows < 1 || model.Chunks*model.Rows > maxRows || model.DelayMS < 0 {
		return w.WriteError(ctx, refID, http.StatusBadRequest,
			fmt.Errorf("chunks and rows must be at least 1, with at most %d rows in all, and delayMs at least 0", maxRows))
	}
	if model.Spectrum < 0 || model.Spectrum > maxSpectrum {
		return w.WriteError(ctx, refID, http.StatusBadRequest, fmt.Errorf("spectrum must be from 0 to %d", maxSpectrum))
	}

	from, to := timeRange(q.GetTimeRange())
	total := model.Chunks * model.Rows
	wv := wave{refID: refID, from: from, step: to.Sub(from) / time.Duration(max(total-1, 1)), rows: model.Rows, total: total, settings: settings, spectrum: model.Spectrum}
	for c := range model.Chunks {
		if c > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(model.DelayMS) * time.Millisecond):
			}
		}
		if err := wv.writeChunk(ctx, w, c); err != nil {
			return err
		}
	}
	if model.Error != "" {
		return w.WriteError(ctx, refID, http.StatusInternalServerError, errors.New(model.Error))
	}
	return nil
}

// wave is the series a query sends, a chunk at a time.
type wave struct {
	refID       string
	from        time.Time
	step        time.Duration
	rows, total int
	settings    Settings
	spectrum    int
}

// writeChunk sends chunk c, in a span with a span for each step: making the frame, analyzing the
// chunk's spectrum, and writing the frame.
func (wv wave) writeChunk(ctx context.Context, w backend.ChunkedDataWriter, c int) error {
	ctx, span := tracer().Start(ctx, fmt.Sprintf("chunk %d", c), trace.WithAttributes(attribute.Int("chunk", c), attribute.Int("rows", wv.rows)))
	defer span.End()
	frame := wv.frame(ctx, c)
	if wv.spectrum > 0 {
		spectrum(ctx, testSignal(wv.spectrum, c+1, wv.settings.Amplitude))
	}
	ctx, write := tracer().Start(ctx, "write")
	err := w.WriteFrame(ctx, wv.refID, "wave", frame)
	endSpan(write, err)
	return err
}

// frame is chunk c of the wave: rows of a sine wave over the query's time range.
func (wv wave) frame(ctx context.Context, c int) *data.Frame {
	_, span := tracer().Start(ctx, "make frame")
	defer span.End()
	times := make([]time.Time, wv.rows)
	values := make([]float64, wv.rows)
	for r := range wv.rows {
		n := c*wv.rows + r
		times[r] = wv.from.Add(time.Duration(n) * wv.step)
		values[r] = wv.settings.Amplitude * math.Sin(2*math.Pi*float64(n)/float64(wv.total))
	}
	value := data.NewField("value", nil, values)
	if wv.settings.Unit != "" {
		value.SetConfig(&data.FieldConfig{Unit: wv.settings.Unit})
	}
	frame := data.NewFrame(wv.refID, data.NewField("time", nil, times), value)
	if c == 0 {
		frame.Meta = &data.FrameMeta{Type: data.FrameTypeTimeSeriesMulti}
	}
	return frame
}

// tracedWriter records the error a query writes in the query's span.
type tracedWriter struct {
	backend.ChunkedDataWriter
	span trace.Span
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
