package backend_test

import (
	"bytes"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
)

func streamTestResponses(t *testing.T) map[string]*backend.QueryDataResponse {
	t.Helper()
	golden, err := os.ReadFile("../data/testdata/all_types.golden.json")
	require.NoError(t, err)
	allTypes := &data.Frame{}
	require.NoError(t, json.Unmarshal(golden, allTypes))

	inf, one := math.Inf(1), 1.5
	labelled := data.NewFrame("cpu \"quoted\" ünïcode",
		data.NewField("time", nil, []time.Time{time.Unix(1, 0).UTC(), time.Unix(2, 0).UTC()}),
		data.NewField("value", data.Labels{"host": "a,b=c"}, []*float64{&one, &inf}),
		data.NewField("nan", nil, []float64{math.NaN(), math.Inf(-1)}),
	)
	labelled.Fields[1].Config = &data.FieldConfig{Unit: "percent", Custom: map[string]any{"a": 1.0, "b": []any{"x"}}}
	labelled.Meta = &data.FrameMeta{ExecutedQueryString: `up{job="x"}`, Custom: map[string]any{"n": 12345678901234.0}, Notices: []data.Notice{{Severity: data.NoticeSeverityWarning, Text: "careful"}}}

	rich := backend.NewQueryDataResponse()
	rich.Responses["A"] = backend.DataResponse{Frames: data.Frames{labelled, allTypes}}
	rich.Responses["B"] = backend.DataResponse{Error: errors.New(`boom "bad"`), Status: backend.StatusBadRequest, ErrorSource: backend.ErrorSourceDownstream}
	rich.Responses[""] = backend.DataResponse{Frames: data.Frames{data.NewFrame("empty")}}
	rich.Responses["C"] = backend.DataResponse{}

	out := map[string]*backend.QueryDataResponse{"rich": rich, "empty": backend.NewQueryDataResponse()}
	rng := rand.New(rand.NewPCG(7, 7)) //nolint:gosec // G404: deterministic test data
	for i := range 200 {
		out[fmt.Sprintf("random-%03d", i)] = randomResponse(rng)
	}
	return out
}

func randomResponse(rng *rand.Rand) *backend.QueryDataResponse {
	qdr := backend.NewQueryDataResponse()
	for r := range 1 + rng.IntN(3) {
		ref := fmt.Sprintf("R%d", r)
		if rng.IntN(5) == 0 {
			qdr.Responses[ref] = backend.DataResponse{Error: fmt.Errorf("e%d", rng.IntN(9)), Status: backend.Status(400 + rng.IntN(100))}
			continue
		}
		var frames data.Frames
		for range rng.IntN(4) {
			n := rng.IntN(40)
			ts := make([]time.Time, n)
			vs := make([]*float64, n)
			ss := make([]string, n)
			for i := range n {
				ts[i] = time.Unix(int64(rng.IntN(2e9)), int64(rng.IntN(1e9))).UTC()
				if rng.IntN(5) > 0 {
					v := rng.NormFloat64() * math.Pow(10, float64(rng.IntN(30)-15))
					vs[i] = &v
				}
				ss[i] = fmt.Sprintf("s%d %s", rng.IntN(100), sampleStrings[rng.IntN(len(sampleStrings))])
			}
			frames = append(frames, data.NewFrame("f", data.NewField("t", nil, ts), data.NewField("v", data.Labels{"l": fmt.Sprint(rng.IntN(9))}, vs), data.NewField("s", nil, ss)))
		}
		qdr.Responses[ref] = backend.DataResponse{Frames: frames}
	}
	return qdr
}

var sampleStrings = []string{"plain", "tab\there", `quote"`, "ünïcode", "</script>", "emoji 😀", "line\nbreak"}

func BenchmarkQueryDataResponseDecode(b *testing.B) {
	big := backend.NewQueryDataResponse()
	frames := make(data.Frames, 0, 2000)
	ts := make([]time.Time, 600)
	vs := make([]float64, 600)
	for i := range ts {
		ts[i] = time.Unix(int64(1_700_000_000+i), 0).UTC()
		vs[i] = float64(i) * 1.25
	}
	for i := range 2000 {
		frames = append(frames, data.NewFrame("", data.NewField("Time", nil, ts), data.NewField("Value", data.Labels{"instance": fmt.Sprintf("host-%d", i)}, vs)))
	}
	big.Responses["A"] = backend.DataResponse{Frames: frames}
	body, err := big.MarshalJSON()
	if err != nil {
		b.Fatal(err)
	}
	b.Run("UnmarshalJSON", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(body)))
		for b.Loop() {
			q := &backend.QueryDataResponse{}
			if err := q.UnmarshalJSON(body); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("UnmarshalRead", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(body)))
		for b.Loop() {
			if err := jsonv2.UnmarshalRead(bytes.NewReader(body), &backend.QueryDataResponse{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("json.Decoder", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(body)))
		for b.Loop() {
			if err := json.NewDecoder(bytes.NewReader(body)).Decode(&backend.QueryDataResponse{}); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// failAfter returns err once n bytes have been read.
type failAfter struct {
	r   *bytes.Reader
	n   int
	err error
}

func (f *failAfter) Read(p []byte) (int, error) {
	if f.n <= 0 {
		return 0, f.err
	}
	if len(p) > f.n {
		p = p[:f.n]
	}
	k, err := f.r.Read(p)
	f.n -= k
	return k, err
}

func mustFrameJSON(t *testing.T, qdrBody []byte) []byte {
	t.Helper()
	q := &backend.QueryDataResponse{}
	require.NoError(t, q.UnmarshalJSON(qdrBody))
	b, err := json.Marshal(q.Responses["A"].Frames[1])
	require.NoError(t, err)
	return b
}

func allocatedBytes(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}
