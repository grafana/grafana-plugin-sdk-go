package devserver

import (
	"bufio"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

// fakeData answers each query with two chunks of one frame, then an error for refID "B".
type fakeData struct {
	pluginproto.UnimplementedQueryChunkedDataServer
	requests chan *pluginproto.QueryChunkedDataRequest
}

func (f *fakeData) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	f.requests <- req
	for _, q := range req.GetQueries() {
		for _, frame := range []string{`{"schema":{"fields":[{"name":"v","type":"number"}]},"data":{"values":[[1]]}}`, `{"data":{"values":[[2]]}}`} {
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
			Chunk     jsontext.Value `json:"chunk"`
			Result    *callResponse  `json:"result"`
		}
		require.NoError(t, json.Unmarshal(lines.Bytes(), &ev), lines.Text())
		e := streamEvent{ElapsedMS: ev.ElapsedMS, Result: ev.Result}
		if len(ev.Chunk) > 0 {
			e.Chunk = ev.Chunk
		}
		events = append(events, e)
	}
	require.NoError(t, lines.Err())
	require.NotEmpty(t, events)
	require.NotNil(t, events[len(events)-1].Result, "the last event has the result")
	return events
}

// unmarshalChunk decodes the chunk of ev, as postStream returns it.
func unmarshalChunk(ev streamEvent, v any) error {
	return json.Unmarshal(ev.Chunk.(jsontext.Value), v)
}

func TestQuery(t *testing.T) {
	data := &fakeData{requests: make(chan *pluginproto.QueryChunkedDataRequest, 1)}
	hs := newTestServer(t, startPluginWith(t, plugin.Handlers{QueryChunkedData: data}, nil))

	before := time.Now()
	events := postStream(t, hs.URL+"/api/query", `{
		"request": {
			"resource": {"metadata": {"namespace": "default"}},
			"format": "json",
			"queries": [
				{"refId": "A", "queryType": "wave", "maxDataPoints": 100, "intervalMs": 1000,
				 "timeRange": {"from": "now-1h", "to": 1700000000000}, "json": {"rows": 3}},
				{"refId": "B"}
			]
		},
		"accessToken": {"sub": "access-policy:grafana", "namespace": "default"}
	}`)

	req := <-data.requests
	require.Equal(t, "default", req.GetResource().GetNamespace())
	require.Equal(t, pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_JSON, req.GetFormat())
	require.Len(t, req.GetQueries(), 2)
	a := req.GetQueries()[0]
	require.Equal(t, "wave", a.GetQueryType())
	require.EqualValues(t, 100, a.GetMaxDataPoints())
	require.EqualValues(t, 1000, a.GetIntervalMs())
	require.JSONEq(t, `{"rows":3}`, string(a.GetJson()))
	require.InDelta(t, before.Add(-time.Hour).UnixMilli(), a.GetTimeRange().GetFromEpochMs(), 5000)
	require.EqualValues(t, 1700000000000, a.GetTimeRange().GetToEpochMs())
	require.False(t, req.GetQueries()[1].HasTimeRange())

	require.Len(t, events, 6)
	var first queryChunk
	require.NoError(t, json.Unmarshal(events[0].Chunk.(jsontext.Value), &first))
	require.Equal(t, "A", first.RefID)
	require.Equal(t, "f", first.FrameID)
	require.Equal(t, "JSON", first.Format)
	require.JSONEq(t, `{"schema":{"fields":[{"name":"v","type":"number"}]},"data":{"values":[[1]]}}`, string(first.Frame))
	var failed queryChunk
	require.NoError(t, json.Unmarshal(events[4].Chunk.(jsontext.Value), &failed))
	require.Equal(t, queryChunk{RefID: "B", Status: 500, Error: "boom", ErrorSource: "plugin"}, failed)

	result := events[5].Result
	require.Equal(t, "OK", result.Code)
	require.Equal(t, 5, result.Chunks)
	require.NotEmpty(t, result.AccessToken)

	t.Run("bad requests", func(t *testing.T) {
		for _, body := range []string{
			`{"request": {"format": "xml"}}`,
			`{"request": {"queries": [{"refId": "A", "timeRange": {"from": "yesterday", "to": "now"}}]}}`,
			`{"request": {"querys": []}}`,
		} {
			code, _ := post(t, hs.URL+"/api/query", body)
			require.Equal(t, http.StatusBadRequest, code, body)
		}
	})

	t.Run("not implemented", func(t *testing.T) {
		hs := newTestServer(t, startPlugin(t, &fakeDiagnostics{}))
		events := postStream(t, hs.URL+"/api/query", `{}`)
		require.Len(t, events, 1)
		require.Equal(t, "Unimplemented", events[0].Result.Code)
	})
}

func TestRoute(t *testing.T) {
	route := &fakeRoute{requests: make(chan *pluginproto.CallRouteRequest, 1)}
	hs := newTestServer(t, startPluginWith(t, plugin.Handlers{CallRoute: route}, nil))

	events := postStream(t, hs.URL+"/api/route", `{
		"request": {
			"method": "post", "path": "/apis/example.grafana.app/v1/namespaces/default/widgets/w1/describe?verbose=true",
			"headers": {"Accept": ["application/json"]},
			"parent": {"metadata": {"name": "w1"}},
			"body": "{\"x\": 1}"
		},
		"accessToken": {"sub": "access-policy:grafana", "namespace": "default", "act": {"sub": "user:1", "identifier": "1", "type": "user", "username": "alice"}}
	}`)

	req := <-route.requests
	require.Equal(t, "example.grafana.app", req.GetGroup())
	require.Equal(t, "v1", req.GetVersion())
	require.Equal(t, "default", req.GetNamespace())
	require.Equal(t, "POST", req.GetMethod())
	require.Equal(t, "describe", req.GetPath())
	require.Equal(t, "/apis/example.grafana.app/v1/namespaces/default/widgets/w1/describe?verbose=true", req.GetUrl())
	require.Equal(t, []string{"application/json"}, req.GetHeaders()["Accept"].GetValues())
	require.Equal(t, "widgets", req.GetResource().GetResource())
	require.Equal(t, "w1", req.GetResource().GetName())
	require.JSONEq(t, `{"metadata":{"name":"w1"}}`, string(req.GetResource().GetRaw()))
	require.Equal(t, `{"x": 1}`, string(req.GetBody()))

	require.Len(t, events, 3)
	var first, second routeChunk
	require.NoError(t, json.Unmarshal(events[0].Chunk.(jsontext.Value), &first))
	require.Equal(t, routeChunk{
		Code:    201,
		Headers: map[string][]string{"Content-Type": {"text/plain"}},
		Body:    "alice /apis/example.grafana.app/v1/namespaces/default/widgets/w1/describe?verbose=true",
	}, first)
	require.NoError(t, json.Unmarshal(events[1].Chunk.(jsontext.Value), &second))
	require.Equal(t, routeChunk{BodyBase64: []byte{0xff, 0xfe}}, second)
	require.Equal(t, "OK", events[2].Result.Code)
	require.Equal(t, 2, events[2].Result.Chunks)

	t.Run("cluster-scoped, without a token", func(t *testing.T) {
		events := postStream(t, hs.URL+"/api/route", `{"request": {"path": "apis/example.grafana.app/v1/echo"}}`)
		req := <-route.requests
		require.Equal(t, "GET", req.GetMethod())
		require.Equal(t, "example.grafana.app", req.GetGroup())
		require.Empty(t, req.GetNamespace())
		require.Equal(t, "echo", req.GetPath())
		require.Equal(t, "/apis/example.grafana.app/v1/echo", req.GetUrl())
		require.False(t, req.HasResource())
		require.Empty(t, events[len(events)-1].Result.AccessToken)
	})

	t.Run("on a cluster-scoped resource, without its object", func(t *testing.T) {
		postStream(t, hs.URL+"/api/route", `{"request": {"path": "/apis/example.grafana.app/v1/things/t1/status", "parent": {}}}`)
		req := <-route.requests
		require.Empty(t, req.GetNamespace())
		require.Equal(t, "things", req.GetResource().GetResource())
		require.Equal(t, "t1", req.GetResource().GetName())
		require.Empty(t, req.GetResource().GetRaw())
		require.Equal(t, "status", req.GetPath())
	})

	t.Run("bad requests", func(t *testing.T) {
		for _, body := range []string{
			`{"request": {"path": "/hello"}}`,
			`{"request": {"path": "/apis/g"}}`,
			`{"request": {"path": "/apis/g/v1/namespaces/default/widgets", "parent": {}}}`,
			`{"request": {"path": "/apis/g/v1/widgets/w1/describe", "parent": [1]}}`,
		} {
			code, _ := post(t, hs.URL+"/api/route", body)
			require.Equal(t, http.StatusBadRequest, code, body)
		}
	})
}

func TestRouteParentRevision(t *testing.T) {
	var input routeRequest
	require.NoError(t, json.Unmarshal([]byte(`{
        "path":"/apis/example.grafana.app/v1/namespaces/tenant-a/widgets/w1/describe",
        "parent":{"metadata":{"name":"w1","namespace":"tenant-a","resourceVersion":"42"}}
    }`), &input))
	req := new(pluginproto.CallRouteRequest)
	require.NoError(t, input.build(req))
	require.Equal(t, "example.grafana.app", req.GetResource().GetGroup())
	require.Equal(t, "v1", req.GetResource().GetVersion())
	require.Equal(t, "42", req.GetResource().GetRv())
	require.Equal(t, "tenant-a", req.GetResource().GetNamespace())
	require.Equal(t, "widgets", req.GetResource().GetResource())
}
