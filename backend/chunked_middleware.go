package backend

import (
	"context"
	"sync"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
)

type observeWrite func(refID string, status Status, err error, source ErrorSource)

type observedChunkWriter struct {
	ChunkedDataWriter
	observe observeWrite
	errorMu sync.Mutex
}

func observeChunkedWrites(w ChunkedDataWriter, observe observeWrite) ChunkedDataWriter {
	return &observedChunkWriter{ChunkedDataWriter: w, observe: observe}
}

// ObserveChunkedErrors calls onError before forwarding each typed or encoded error to w.
// The callback receives the supplied status and the error source, if known.
// It runs once per error write, even if forwarding fails. Error writes run in delivery order.
// The callback must not write another error through the returned writer.
func ObserveChunkedErrors(w ChunkedDataWriter, onError func(refID string, status Status, err error, source ErrorSource)) ChunkedDataWriter {
	return observeChunkedWrites(w, func(refID string, status Status, err error, source ErrorSource) {
		if err == nil {
			return
		}
		if !source.IsValid() {
			source = ErrorSourceFromError(err)
		}
		onError(refID, status, err, source)
	})
}

type chunkedQueryErrors struct {
	result QueryDataResponse
}

func recordChunkedErrors(w ChunkedDataWriter) (*chunkedQueryErrors, ChunkedDataWriter) {
	errs := &chunkedQueryErrors{}
	return errs, ObserveChunkedErrors(w, errs.record)
}

func (r *chunkedQueryErrors) record(refID string, status Status, err error, source ErrorSource) {
	if r.result.Responses == nil {
		r.result.Responses = make(Responses)
	}
	if !status.IsValid() {
		status = statusFromError(err)
	}
	r.result.Responses[refID] = DataResponse{Error: err, Status: status, ErrorSource: source}
}

// Read the result only after the handler returns and all writes finish.
func (r *chunkedQueryErrors) requestStatus(err error) RequestStatus {
	return RequestStatusFromQueryDataResponse(&r.result, err)
}

func (w *observedChunkWriter) WriteFrame(ctx context.Context, refID, frameID string, f *data.Frame) error {
	w.observe(refID, 0, nil, "")
	return w.ChunkedDataWriter.WriteFrame(ctx, refID, frameID, f)
}

func (w *observedChunkWriter) WriteError(ctx context.Context, refID string, status Status, err error) error {
	if err != nil {
		// Keep error observations in delivery order.
		w.errorMu.Lock()
		defer w.errorMu.Unlock()
	}
	w.observe(refID, status, err, "")
	return w.ChunkedDataWriter.WriteError(ctx, refID, status, err)
}
