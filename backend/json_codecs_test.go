package backend_test

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"testing"
	"time"

	j "github.com/json-iterator/go"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data/utils/jsoniter"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

// jsoniterCodecs pins a test to the json-iterator codecs, whatever GF_PLUGIN_JSON_V2 says.
func jsoniterCodecs(t *testing.T) {
	t.Helper()
	t.Cleanup(sdkjson.SetV2(false))
}

// codecs lists both JSON codecs. Tests run a subtest for each and call use(t) first.
var codecs = []codec{{"jsoniter", false}, {"v2", true}}

type codec struct {
	name string
	v2   bool
}

// use switches to the codec until the test ends.
func (c codec) use(t *testing.T) {
	t.Helper()
	t.Cleanup(sdkjson.SetV2(c.v2))
}

func marshalWith(t *testing.T, v2 bool, v any) []byte {
	t.Helper()
	defer sdkjson.SetV2(v2)()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

// TestJSONCodecsInterop checks that each codec reads what the other writes, so Grafana and
// plugins can switch independently.
func TestJSONCodecsInterop(t *testing.T) {
	for name, qdr := range streamTestResponses(t) {
		t.Run(name, func(t *testing.T) {
			for _, writer := range []bool{false, true} {
				body := marshalWith(t, writer, qdr)
				for _, reader := range []bool{false, true} {
					restore := sdkjson.SetV2(reader)
					got := &backend.QueryDataResponse{}
					require.NoError(t, json.Unmarshal(body, got), "v2 writer=%v reader=%v", writer, reader)
					restore()
					// Re-encoding what was read gives what the reader's codec writes for the original.
					require.Equal(t, string(marshalWith(t, reader, qdr)), string(marshalWith(t, reader, got)), "v2 writer=%v reader=%v", writer, reader)
				}
			}
			require.JSONEq(t, string(marshalWith(t, false, qdr)), string(marshalWith(t, true, qdr)), "both codecs write the same values")
		})
	}
}

func TestQueryDataResponseUnmarshalReadMatchesUnmarshalJSON(t *testing.T) {
	for _, c := range codecs {
		t.Run(c.name, func(t *testing.T) {
			c.use(t)
			for name, qdr := range streamTestResponses(t) {
				body, err := qdr.MarshalJSON()
				require.NoError(t, err, name)
				want := &backend.QueryDataResponse{}
				require.NoError(t, want.UnmarshalJSON(body), name)
				wantJSON, err := want.MarshalJSON()
				require.NoError(t, err, name)

				got := &backend.QueryDataResponse{}
				require.NoError(t, jsonv2.UnmarshalRead(bytes.NewReader(body), got, c.jsonOptions()), name)
				gotJSON, err := got.MarshalJSON()
				require.NoError(t, err, name)
				require.Equal(t, string(wantJSON), string(gotJSON), name)

				// json-iterator callers keep working in both modes. ConfigDefault does not sort map
				// keys (FieldConfig.Custom), so compare as JSON.
				for _, cfg := range []j.API{jsoniter.ConfigCompatibleWithStandardLibrary, jsoniter.ConfigDefault} {
					viaJsoniter, err := cfg.Marshal(qdr)
					require.NoError(t, err, name)
					require.JSONEq(t, string(body), string(viaJsoniter), name)
				}
			}
		})
	}
}

func TestQueryDataResponseUnmarshalReadSpecialBodies(t *testing.T) {
	for _, c := range codecs {
		t.Run(c.name, func(t *testing.T) {
			c.use(t)
			for _, body := range []string{`{}`, `null`, `{"results":null}`, `{"results":{}}`, `{"results":{"A":{"status":200}}}`} {
				want := &backend.QueryDataResponse{}
				require.NoError(t, want.UnmarshalJSON([]byte(body)), body)
				got := &backend.QueryDataResponse{}
				require.NoError(t, jsonv2.UnmarshalRead(bytes.NewReader([]byte(body)), got, c.jsonOptions()), body)
				require.Equal(t, want, got, body)
			}
			for _, body := range []string{`{"kind":"Status","status":"Failure"}`, `{"results":{"A":{"frames":[{"schema":{"name":"x`, `[1,2]`} {
				require.Error(t, jsonv2.UnmarshalRead(bytes.NewReader([]byte(body)), &backend.QueryDataResponse{}, c.jsonOptions()), body)
			}
		})
	}
}

func TestQueryDataResponseUnmarshalReadIntoExistingValue(t *testing.T) {
	for _, c := range codecs {
		t.Run(c.name, func(t *testing.T) {
			c.use(t)
			existing := func() *backend.QueryDataResponse {
				q := backend.NewQueryDataResponse()
				q.Responses["old"] = backend.DataResponse{Status: backend.StatusOK}
				return q
			}
			for _, body := range []string{`{}`, `{"results":{"new":{"status":200}}}`} {
				want := existing()
				require.NoError(t, want.UnmarshalJSON([]byte(body)), body)
				got := existing()
				require.NoError(t, jsonv2.UnmarshalRead(bytes.NewReader([]byte(body)), got, c.jsonOptions()), body)
				require.Equal(t, want, got, body)
			}
		})
	}
}

func TestQueryDataResponseUnmarshalReadKeepsReadError(t *testing.T) {
	for _, c := range codecs {
		t.Run(c.name, func(t *testing.T) {
			c.use(t)
			body, err := streamTestResponses(t)["rich"].MarshalJSON()
			require.NoError(t, err)
			for _, cause := range []error{context.Canceled, fmt.Errorf("read tcp: %w", context.DeadlineExceeded)} {
				for n := range len(body) {
					qdr := &backend.QueryDataResponse{}
					var err error
					require.NotPanics(t, func() {
						err = jsonv2.UnmarshalRead(&failAfter{r: bytes.NewReader(body), n: n, err: cause}, qdr, c.jsonOptions())
					}, "read fails after %d bytes", n)
					require.ErrorIs(t, err, cause, "read fails after %d bytes", n)
				}
			}
		})
	}
}

// With the v2 codecs, decoding from a reader streams instead of reading the body into memory first.
func TestQueryDataResponseUnmarshalReadDoesNotCopyBody(t *testing.T) {
	defer sdkjson.SetV2(true)()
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
		require.NoError(t, jsonv2.UnmarshalRead(bytes.NewReader(body), &backend.QueryDataResponse{}, backend.ExperimentalJSONV2Options()))
	})
	require.LessOrEqual(t, readBytes, unmarshalBytes*11/10, "UnmarshalRead allocated %d bytes, UnmarshalJSON %d, body %d", readBytes, unmarshalBytes, len(body))
}

func TestQueryDataResponseJSONCutAtEveryByteUnmarshalRead(t *testing.T) {
	for _, c := range codecs {
		t.Run(c.name, func(t *testing.T) {
			c.use(t)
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
					err = jsonv2.UnmarshalRead(bytes.NewReader(b[:i]), &backend.QueryDataResponse{}, c.jsonOptions())
				}, "cut at byte %d", i)
				require.Error(t, err, "cut at byte %d", i)
			}
		})
	}
}

func (c codec) jsonOptions() jsonv2.Options {
	if c.v2 {
		return backend.ExperimentalJSONV2Options()
	}
	return nil
}
