package backend_test

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
)

// jsoniterExponent matches the exponents json-iterator wrote with a leading zero (1e-07, where
// encoding/json writes 1e-7). json-iterator wrote them for magnitudes below 1e-6 with exponents
// -7 to -9; every other number it wrote as encoding/json does.
var jsoniterExponent = regexp.MustCompile(`([0-9])e-0([7-9])`)

// TestQueryDataResponseJSONMatchesJSONIterOutput checks the JSON that the json-iterator codecs
// wrote before v3 removed them (testdata/jsoniter_*.golden.json, written by json.Marshal and by
// MarshalJSON) against the encoding/json/v2 codecs: they read it, and write it back byte for byte
// apart from jsoniterExponent.
func TestQueryDataResponseJSONMatchesJSONIterOutput(t *testing.T) {
	golden, err := os.ReadFile("testdata/jsoniter_responses.golden.json")
	require.NoError(t, err)
	var cases map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(golden, &cases))
	require.Len(t, cases, 22)

	wire, err := os.ReadFile("testdata/jsoniter_rich_wire.golden.json")
	require.NoError(t, err)
	cases["rich (MarshalJSON)"] = wire

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			// json.Marshal compacted what MarshalJSON wrote: that is what the v2 codec writes.
			want := string(jsoniterExponent.ReplaceAll(cases[strings.TrimSuffix(name, " (MarshalJSON)")], []byte("${1}e-${2}")))

			for _, read := range jsonReaders {
				qdr := &backend.QueryDataResponse{}
				require.NoError(t, read.unmarshal(body, qdr), read.name)
				for _, write := range jsonWriters {
					got, err := write.marshal(qdr)
					require.NoError(t, err, "%s, %s", read.name, write.name)
					require.Equal(t, want, string(got), "%s, %s", read.name, write.name)
				}
			}
		})
	}
}

// jsonWriters are the APIs that encode a QueryDataResponse. They all write the same bytes.
var jsonWriters = []struct {
	name    string
	marshal func(*backend.QueryDataResponse) ([]byte, error)
}{
	{"json.Marshal", func(r *backend.QueryDataResponse) ([]byte, error) { return json.Marshal(r) }},
	{"json.Marshal of the value", func(r *backend.QueryDataResponse) ([]byte, error) { return json.Marshal(*r) }},
	{"MarshalJSON", func(r *backend.QueryDataResponse) ([]byte, error) { return r.MarshalJSON() }},
	{"json.Encoder", func(r *backend.QueryDataResponse) ([]byte, error) {
		var b bytes.Buffer
		err := json.NewEncoder(&b).Encode(r)
		return bytes.TrimSuffix(b.Bytes(), []byte("\n")), err
	}},
	{"jsonv2.MarshalWrite with v1 options", func(r *backend.QueryDataResponse) ([]byte, error) {
		var b bytes.Buffer
		err := jsonv2.MarshalWrite(&b, r, json.DefaultOptionsV1())
		return b.Bytes(), err
	}},
}

// jsonReaders are the APIs that decode a QueryDataResponse.
var jsonReaders = []struct {
	name      string
	unmarshal func([]byte, *backend.QueryDataResponse) error
}{
	{"json.Unmarshal", func(b []byte, r *backend.QueryDataResponse) error { return json.Unmarshal(b, r) }},
	{"UnmarshalJSON", func(b []byte, r *backend.QueryDataResponse) error { return r.UnmarshalJSON(b) }},
	{"json.Decoder", func(b []byte, r *backend.QueryDataResponse) error {
		return json.NewDecoder(bytes.NewReader(b)).Decode(r)
	}},
	{"jsonv2.UnmarshalRead", func(b []byte, r *backend.QueryDataResponse) error {
		return jsonv2.UnmarshalRead(bytes.NewReader(b), r)
	}},
}

func TestQueryDataResponseJSONAPIsAgree(t *testing.T) {
	for name, qdr := range streamTestResponses(t) {
		body, err := qdr.MarshalJSON()
		require.NoError(t, err, name)
		for _, write := range jsonWriters {
			got, err := write.marshal(qdr)
			require.NoError(t, err, "%s, %s", name, write.name)
			require.Equal(t, string(body), string(got), "%s, %s", name, write.name)
		}
		for _, read := range jsonReaders {
			got := &backend.QueryDataResponse{}
			require.NoError(t, read.unmarshal(body, got), "%s, %s", name, read.name)
			gotJSON, err := got.MarshalJSON()
			require.NoError(t, err, "%s, %s", name, read.name)
			require.Equal(t, string(body), string(gotJSON), "%s, %s", name, read.name)
		}
	}
}

// Through encoding/json/v2 with its default options, the values are the same; only the escaping
// that encoding/json adds (<, >, & and U+2028) is left out.
func TestQueryDataResponseJSONV2DefaultOptions(t *testing.T) {
	for name, qdr := range streamTestResponses(t) {
		body, err := qdr.MarshalJSON()
		require.NoError(t, err, name)
		got, err := jsonv2.Marshal(qdr)
		require.NoError(t, err, name)
		require.JSONEq(t, string(body), string(got), name)
	}
	qdr := backend.NewQueryDataResponse()
	qdr.Responses["A"] = backend.DataResponse{Frames: data.Frames{data.NewFrame("<b>", data.NewField("s", data.Labels{"l": "&"}, []string{"</script>"}))}}
	got, err := jsonv2.Marshal(qdr)
	require.NoError(t, err)
	require.Equal(t, `{"results":{"A":{"status":200,"frames":[{"schema":{"name":"<b>","fields":[{"name":"s","type":"string","typeInfo":{"frame":"string"},"labels":{"l":"&"}}]},"data":{"values":[["</script>"]]}}]}}}`, string(got))
	escaped, err := json.Marshal(qdr)
	require.NoError(t, err)
	require.JSONEq(t, string(got), string(escaped))
	require.NotContains(t, string(escaped), "<")
	require.NotContains(t, string(escaped), "&")
}

func TestQueryDataResponseJSONSpecialBodies(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `{"results":null}`, `{"results":{}}`, `{"results":{"A":{"status":200}}}`} {
		want := &backend.QueryDataResponse{}
		require.NoError(t, want.UnmarshalJSON([]byte(body)), body)
		for _, read := range jsonReaders {
			got := &backend.QueryDataResponse{}
			require.NoError(t, read.unmarshal([]byte(body), got), "%s, %s", body, read.name)
			require.Equal(t, want, got, "%s, %s", body, read.name)
		}
	}
	for _, body := range []string{`{"kind":"Status","status":"Failure"}`, `{"results":{"A":{"frames":[{"schema":{"name":"x`, `[1,2]`, `{"results":{}} {}`} {
		for _, read := range jsonReaders {
			if read.name == "json.Decoder" && strings.HasSuffix(body, "} {}") {
				continue // a decoder reads one value from a stream of them
			}
			require.Error(t, read.unmarshal([]byte(body), &backend.QueryDataResponse{}), "%s, %s", body, read.name)
		}
	}
}

func TestQueryDataResponseJSONIntoExistingValue(t *testing.T) {
	existing := func() *backend.QueryDataResponse {
		q := backend.NewQueryDataResponse()
		q.Responses["old"] = backend.DataResponse{Status: backend.StatusOK}
		return q
	}
	for _, body := range []string{`{}`, `{"results":{"new":{"status":200}}}`} {
		want := existing()
		require.NoError(t, want.UnmarshalJSON([]byte(body)), body)
		for _, read := range jsonReaders {
			got := existing()
			require.NoError(t, read.unmarshal([]byte(body), got), "%s, %s", body, read.name)
			require.Equal(t, want, got, "%s, %s", body, read.name)
		}
	}
}

// A null schema field is an error, not a panic, whichever API reads it.
func TestQueryDataResponseJSONNullField(t *testing.T) {
	body := []byte(`{"results":{"A":{"frames":[{"schema":{"fields":[null]}}]}}}`)
	for _, read := range jsonReaders {
		var err error
		require.NotPanics(t, func() { err = read.unmarshal(body, &backend.QueryDataResponse{}) }, read.name)
		require.ErrorContains(t, err, "null field", read.name)
	}
}

func TestQueryDataResponseUnmarshalReadKeepsReadError(t *testing.T) {
	body, err := streamTestResponses(t)["rich"].MarshalJSON()
	require.NoError(t, err)
	for _, cause := range []error{context.Canceled, fmt.Errorf("read tcp: %w", context.DeadlineExceeded)} {
		for n := range len(body) {
			for _, read := range []struct {
				name string
				read func(io.Reader, *backend.QueryDataResponse) error
			}{
				{"jsonv2.UnmarshalRead", func(r io.Reader, q *backend.QueryDataResponse) error { return jsonv2.UnmarshalRead(r, q) }},
				{"jsonv2.UnmarshalDecode", func(r io.Reader, q *backend.QueryDataResponse) error {
					return jsonv2.UnmarshalDecode(jsontext.NewDecoder(r), q)
				}},
				{"json.Decoder", func(r io.Reader, q *backend.QueryDataResponse) error { return json.NewDecoder(r).Decode(q) }},
			} {
				var err error
				require.NotPanics(t, func() {
					err = read.read(&failAfter{r: bytes.NewReader(body), n: n, err: cause}, &backend.QueryDataResponse{})
				}, "%s: read fails after %d bytes", read.name, n)
				require.ErrorIs(t, err, cause, "%s: read fails after %d bytes", read.name, n)
			}
		}
	}
}

// Decoding from a reader streams instead of reading the body into memory first.
func TestQueryDataResponseUnmarshalReadDoesNotCopyBody(t *testing.T) {
	body, err := streamTestResponses(t)["rich"].MarshalJSON()
	require.NoError(t, err)
	big := backend.NewQueryDataResponse()
	frames := make(data.Frames, 0, 200)
	for range 200 {
		var f data.Frame
		require.NoError(t, json.Unmarshal(mustFrameJSON(t, body), &f))
		frames = append(frames, &f)
	}
	big.Responses["A"] = backend.DataResponse{Frames: frames}
	body, err = big.MarshalJSON()
	require.NoError(t, err)

	unmarshalBytes := allocatedBytes(func() {
		q := &backend.QueryDataResponse{}
		require.NoError(t, q.UnmarshalJSON(body))
	})
	readBytes := allocatedBytes(func() {
		require.NoError(t, jsonv2.UnmarshalRead(bytes.NewReader(body), &backend.QueryDataResponse{}))
	})
	require.LessOrEqual(t, readBytes, unmarshalBytes*11/10, "UnmarshalRead allocated %d bytes, UnmarshalJSON %d, body %d", readBytes, unmarshalBytes, len(body))
}

func TestQueryDataResponseJSONCutAtEveryByteUnmarshalRead(t *testing.T) {
	ts := []time.Time{time.Unix(1, 0), time.Unix(2, 0)}
	qdr := backend.NewQueryDataResponse()
	qdr.Responses["A"] = backend.DataResponse{Frames: data.Frames{
		data.NewFrame("a", data.NewField("time", nil, ts), data.NewField("value", data.Labels{"host": "a"}, []float64{1, 2})),
	}}
	qdr.Responses["B"] = backend.DataResponse{Error: errors.New("boom"), Status: backend.StatusBadRequest}
	b, err := qdr.MarshalJSON()
	require.NoError(t, err)
	for i := range len(b) {
		var err error
		require.NotPanics(t, func() {
			err = jsonv2.UnmarshalRead(bytes.NewReader(b[:i]), &backend.QueryDataResponse{})
		}, "cut at byte %d", i)
		require.Error(t, err, "cut at byte %d", i)
	}
}

func ExampleQueryDataResponse_MarshalJSONTo() {
	response := backend.NewQueryDataResponse()
	response.Responses["A"] = backend.DataResponse{Frames: data.Frames{
		data.NewFrame("", data.NewField("value", nil, []int64{42})),
	}}
	// encoding/json/v2 streams the response to the writer through MarshalJSONTo.
	// json.DefaultOptionsV1 keeps the escaping that encoding/json and MarshalJSON add.
	if err := jsonv2.MarshalWrite(os.Stdout, response, json.DefaultOptionsV1()); err != nil {
		panic(err)
	}
	// Output: {"results":{"A":{"status":200,"frames":[{"schema":{"fields":[{"name":"value","type":"number","typeInfo":{"frame":"int64"}}]},"data":{"values":[[42]]}}]}}}
}
