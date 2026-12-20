package devserver

import (
	"bufio"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// fakeData answers each query with two chunks of one frame, then an error for refID "B".
type fakeData struct {
	pluginproto.UnimplementedDataServiceServer
	requests chan *pluginproto.QueryChunkedDataRequest
}

func (f *fakeData) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	f.requests <- req
	for _, q := range req.GetQueries() {
		for _, frame := range []string{`{"schema":{"fields":[{"name":"v","type":"number","typeInfo":{"frame":"float64"}}]},"data":{"values":[[1]]}}`, `{"data":{"values":[[2]]}}`} {
			if err := stream.Send(pluginproto.QueryChunkedDataResponse_builder{
				RefId: new(q.GetRefId()), FrameId: new("f"), Status: new(int32(200)),
				Format: pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_JSON.Enum(), Frame: []byte(frame),
			}.Build()); err != nil {
				return err
			}
		}
		if q.GetRefId() == "B" {
			if err := stream.Send(pluginproto.QueryChunkedDataResponse_builder{
				RefId: new("B"), Status: new(int32(500)), Error: new("boom"), ErrorSource: new("plugin"),
			}.Build()); err != nil {
				return err
			}
		}
	}
	return nil
}

// fakeRoute answers with the request's URL in two chunks, the second one binary.
type fakeRoute struct {
	pluginproto.UnimplementedRouteServiceServer
	requests chan *pluginproto.CallRouteRequest
}

func (f *fakeRoute) CallRoute(req *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
	f.requests <- req
	user := "nobody"
	if info, ok := types.AuthInfoFrom(stream.Context()); ok {
		user = info.GetUsername()
	}
	if err := stream.Send(pluginproto.CallRouteResponse_builder{
		Code:    new(int32(201)),
		Headers: map[string]*pluginproto.StringList{"Content-Type": pluginproto.StringList_builder{Values: []string{"text/plain"}}.Build()},
		Body:    []byte(user + " " + req.GetUrl()),
	}.Build()); err != nil {
		return err
	}
	return stream.Send(pluginproto.CallRouteResponse_builder{Body: []byte{0xff, 0xfe}}.Build())
}

// postStream posts body and returns the events of the streaming response.
func postStream(t *testing.T, url, body string) []streamEvent {
	t.Helper()
	res, err := http.Post(url, "application/json", strings.NewReader(body)) //nolint:gosec,noctx
	require.NoError(t, err)
	defer res.Body.Close() //nolint:errcheck
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, "application/x-ndjson", res.Header.Get("Content-Type"))
	var events []streamEvent
	lines := bufio.NewScanner(res.Body)
	for lines.Scan() {
		var ev struct {
			ElapsedMS float64        `json:"elapsedMs"`
			Call      *callInfo      `json:"call"`
			Chunk     jsontext.Value `json:"chunk"`
			Result    *callResponse  `json:"result"`
		}
		require.NoError(t, json.Unmarshal(lines.Bytes(), &ev), lines.Text())
		e := streamEvent{ElapsedMS: ev.ElapsedMS, Call: ev.Call, Result: ev.Result}
		if len(ev.Chunk) > 0 {
			e.Chunk = ev.Chunk
		}
		events = append(events, e)
	}
	require.NoError(t, lines.Err())
	require.NotEmpty(t, events)
	require.NotNil(t, events[0].Call, "the first event says what the request called")
	require.NotNil(t, events[len(events)-1].Result, "the last event has the result")
	return events
}

// unmarshalChunk decodes the chunk of ev, as postStream returns it.
func unmarshalChunk(ev streamEvent, v any) error {
	return json.Unmarshal(ev.Chunk.(jsontext.Value), v)
}
