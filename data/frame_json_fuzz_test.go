package data_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

// FuzzFrameUnmarshalJSON checks that decoding never panics, and that anything that decodes and
// encodes again is stable from then on. It runs the encoding/json/v2 codecs only: the
// json-iterator decoder is main's, which panics on inputs such as {"schema":{"fields":[null]}}.
func FuzzFrameUnmarshalJSON(f *testing.F) {
	f.Cleanup(sdkjson.SetV2(true))
	golden, err := os.ReadFile("testdata/all_types.golden.json")
	require.NoError(f, err)
	f.Add(golden)
	for _, seed := range []string{
		`{}`,
		`null`,
		`{"schema":{"fields":[{"name":"t","typeInfo":{"frame":"time.Time"}},{"name":"v","typeInfo":{"frame":"float64","nullable":true}}]},"data":{"values":[[1,2],[null,1.5]],"entities":[null,{"NaN":[0]}],"nanos":[[5,0],null]}}`,
		`{"schema":{"fields":[{"typeInfo":{"frame":"uint64"}}]},"data":{"values":[["18446744073709551615",1]]}}`,
		`{"schema":{"fields":[{"typeInfo":{"frame":"json.RawMessage"}}]},"data":{"values":[[{"a":[1]},null]]}}`,
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, b []byte) {
		var frame data.Frame
		if err := json.Unmarshal(b, &frame); err != nil {
			return
		}
		out, err := json.Marshal(&frame)
		if err != nil {
			return // for example fields of different lengths
		}
		var again data.Frame
		require.NoError(t, json.Unmarshal(out, &again), "re-reading %s", out)
		out2, err := json.Marshal(&again)
		require.NoError(t, err)
		require.Equal(t, string(out), string(out2))
	})
}
