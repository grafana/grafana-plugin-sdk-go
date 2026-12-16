package arrow

import (
	"github.com/apache/arrow-go/v18/arrow"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
)

// RecordToJSON writes an Arrow record batch as the JSON of a frame, like data.FrameToJSON.
func RecordToJSON(record arrow.RecordBatch, include data.FrameInclude) ([]byte, error) {
	frame, err := FrameFromRecord(record)
	if err != nil {
		return nil, err
	}
	return data.FrameToJSON(frame, include)
}

// BufferToJSON writes an Arrow IPC file as the JSON of a frame, like data.FrameToJSON.
func BufferToJSON(b []byte, include data.FrameInclude) ([]byte, error) {
	frame, err := UnmarshalFrame(b)
	if err != nil {
		return nil, err
	}
	return data.FrameToJSON(frame, include)
}
