package backend_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
)

func TestQueryDataResponseJSONCutAtEveryByte(t *testing.T) {
	ts := []time.Time{time.Unix(1, 0), time.Unix(2, 0)}
	qdr := backend.NewQueryDataResponse()
	qdr.Responses["A"] = backend.DataResponse{Frames: data.Frames{
		data.NewFrame("a", data.NewField("time", nil, ts), data.NewField("value", data.Labels{"host": "a"}, []float64{1, 2})),
		data.NewFrame("b", data.NewField("time", nil, ts), data.NewField("value", data.Labels{"host": "b"}, []*float64{nil, nil})),
	}}
	qdr.Responses["B"] = backend.DataResponse{Error: errors.New("boom"), Status: backend.StatusBadRequest}
	b, err := qdr.MarshalJSON()
	require.NoError(t, err)

	for i := range len(b) {
		t.Run("UnmarshalJSON", func(t *testing.T) {
			out := &backend.QueryDataResponse{}
			var err error
			require.NotPanics(t, func() { err = out.UnmarshalJSON(b[:i]) }, "cut at byte %d", i)
			require.Error(t, err, "cut at byte %d", i)
		})
		t.Run("json.Unmarshal", func(t *testing.T) {
			out := &backend.QueryDataResponse{}
			var err error
			require.NotPanics(t, func() { err = json.Unmarshal(b[:i], out) }, "cut at byte %d", i)
			require.Error(t, err, "cut at byte %d", i)
		})
	}
}
