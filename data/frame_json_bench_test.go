package data_test

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
)

// benchFrames are the frame shapes used to compare JSON encoders. They only use the public API,
// so the same file runs against any implementation of the frame codec.
func benchFrames() map[string]*data.Frame {
	const rows = 1000
	start := time.Unix(1_700_000_000, 0).UTC()

	ts := make([]time.Time, rows)
	for i := range ts {
		ts[i] = start.Add(time.Duration(i) * 15 * time.Second)
	}

	timeseries := data.NewFrame("cpu", data.NewField("time", nil, ts))
	for s := range 4 {
		vs := make([]float64, rows)
		for i := range vs {
			vs[i] = math.Sin(float64(i+s)) * 1234.5678
		}
		timeseries.Fields = append(timeseries.Fields, data.NewField("value", data.Labels{"cpu": fmt.Sprint(s), "host": "a"}, vs))
	}

	nullable := make([]*float64, rows)
	for i := range nullable {
		switch i % 10 {
		case 0: // leave nil
		case 1:
			v := math.NaN()
			nullable[i] = &v
		default:
			v := float64(i) * 0.25
			nullable[i] = &v
		}
	}
	sparse := data.NewFrame("sparse", data.NewField("time", nil, ts), data.NewField("value", nil, nullable))

	names := make([]string, rows)
	notes := make([]*string, rows)
	counts := make([]int64, rows)
	ok := make([]bool, rows)
	for i := range names {
		names[i] = fmt.Sprintf("row %d <%s> \"quoted\" ünïcode", i, "tag")
		if i%3 != 0 {
			s := fmt.Sprintf("note\t%d", i)
			notes[i] = &s
		}
		counts[i] = int64(i) * 1_000_003
		ok[i] = i%2 == 0
	}
	table := data.NewFrame("table",
		data.NewField("name", nil, names),
		data.NewField("note", nil, notes),
		data.NewField("count", nil, counts),
		data.NewField("ok", nil, ok),
	)

	return map[string]*data.Frame{
		"timeseries": timeseries,
		"sparse":     sparse,
		"table":      table,
		"all-types":  goldenDF(),
	}
}

func BenchmarkFrameJSON(b *testing.B) {
	for name, frame := range benchFrames() {
		body, err := json.Marshal(frame)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(name+"/Marshal", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				if _, err := json.Marshal(frame); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(name+"/Unmarshal", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				f := &data.Frame{}
				if err := json.Unmarshal(body, f); err != nil {
					b.Fatal(err)
				}
			}
		})
		arrow, err := frame.MarshalArrow()
		if err != nil {
			b.Fatal(err)
		}
		b.Run(name+"/ArrowBufferToJSON", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				if _, err := data.ArrowBufferToJSON(arrow, data.IncludeAll); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
