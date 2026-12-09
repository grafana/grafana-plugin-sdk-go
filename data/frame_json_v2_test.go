package data_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

func TestV2FrameRejectsMissingColumns(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(true))
	for _, values := range []string{`[[1]]`, `[]`, `null`} {
		var frame data.Frame
		err := frame.UnmarshalJSON([]byte(`{"schema":{"fields":[{"typeInfo":{"frame":"int64"}},{"typeInfo":{"frame":"int64"}}]},"data":{"values":` + values + `}}`))
		require.Error(t, err, values)
	}
}

func TestV2AppendJSONDataIsAtomic(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(true))
	for _, body := range []string{
		`{"data":{"values":[[2],[3]]}} trailing`,
		`{"data":{"values":[[2],[3]]},"schema":{}}`,
		`{"data":{"values":[[2],[3]]}`, // missing closing brace
		`{"data":{"values":[[2]]}}`,
		`{"data":{"values":[[2],[3]]},"data":{"values":[[4],[5]]}}`,
	} {
		frame := data.NewFrame("", data.NewField("a", nil, []int64{1}), data.NewField("b", nil, []int64{1}))
		before, err := frame.MarshalJSON()
		require.NoError(t, err)
		require.Error(t, data.AppendJSONData(frame, []byte(body)), body)
		after, err := frame.MarshalJSON()
		require.NoError(t, err)
		require.Equal(t, string(before), string(after), body)
	}
	frame := data.NewFrame("", data.NewField("a", nil, []int64{1}))
	require.NoError(t, data.AppendJSONData(frame, []byte(`{"data":{"values":[[2,3]]}}`)))
	require.Equal(t, 3, frame.Fields[0].Len())
	require.Equal(t, int64(3), frame.Fields[0].At(2))
}

func TestV2RawJSONPreservesDuplicateNames(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(true))
	raw := json.RawMessage(`{"a":1,"a":2}`)
	frame := data.NewFrame("", data.NewField("json", nil, []json.RawMessage{raw}))
	body, err := frame.MarshalJSON()
	require.NoError(t, err)
	require.Contains(t, string(body), `"values":[[{"a":1,"a":2}]]`)
}
