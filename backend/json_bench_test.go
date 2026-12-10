package backend_test

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
)

// BenchmarkQueryDataResponseJSON measures the JSON APIs for a QueryDataResponse. The Encoder and
// MarshalWrite benchmarks stream through MarshalJSONTo, as an HTTP response writer would.
func BenchmarkQueryDataResponseJSON(b *testing.B) {
	qdr := backend.NewQueryDataResponse()
	ts := make([]time.Time, 600)
	vs := make([]float64, 600)
	for i := range ts {
		ts[i] = time.Unix(int64(1_700_000_000+i*15), 0).UTC()
		vs[i] = float64(i) * 1.25
	}
	for r := range 4 {
		frames := make(data.Frames, 0, 100)
		for i := range 100 {
			frames = append(frames, data.NewFrame("", data.NewField("Time", nil, ts), data.NewField("Value", data.Labels{"instance": fmt.Sprintf("host-%d", i)}, vs)))
		}
		qdr.Responses[fmt.Sprintf("R%d", r)] = backend.DataResponse{Frames: frames}
	}
	body, err := json.Marshal(qdr)
	if err != nil {
		b.Fatal(err)
	}

	b.Run("Marshal", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(body)))
		for b.Loop() {
			if _, err := json.Marshal(qdr); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Unmarshal", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(body)))
		for b.Loop() {
			if err := json.Unmarshal(body, &backend.QueryDataResponse{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Encoder", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(body)))
		for b.Loop() {
			if err := json.NewEncoder(io.Discard).Encode(qdr); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("MarshalWrite", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(body)))
		for b.Loop() {
			if err := jsonv2.MarshalWrite(io.Discard, qdr, json.DefaultOptionsV1()); err != nil {
				b.Fatal(err)
			}
		}
	})
}
