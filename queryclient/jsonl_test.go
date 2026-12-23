package queryclient_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/queryclient"
)

// serveType answers every request with the content type and body, and checks that the request
// accepts a stream.
func serveType(t *testing.T, contentType, body string) *queryclient.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Contains(t, r.Header.Get("Accept"), "text/jsonl, application/json")
		w.Header().Set("Content-Type", contentType)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return queryclient.New(fakeAPI{url: srv.URL})
}

func lines(l ...string) string {
	return strings.Join(l, "\n") + "\n"
}

var twoQueries = queryclient.Request{From: "now-1h", To: "now", Queries: []queryclient.Query{{RefID: "A"}, {RefID: "B"}, {RefID: "H", Hide: true}}}

// The streamed response is collected into the response Grafana sends when it does not stream.
func TestQueryStreamed(t *testing.T) {
	whole := `{"results":{
		"A":{"status":200,"frames":[
			{"schema":{"name":"table","refId":"A","fields":[{"name":"id","type":"number","typeInfo":{"frame":"int64"}}]},"data":{"values":[[1,2,3,4]]}},
			{"schema":{"refId":"A","fields":[{"name":"v","type":"string","typeInfo":{"frame":"string"}}]},"data":{"values":[["x"]]}}
		]},
		"B":{"status":200,"frames":[]}
	}}`
	streamed := lines(
		`{"refId":"A","frameId":"1","frame":{"schema":{"name":"table","refId":"A","fields":[{"name":"id","type":"number","typeInfo":{"frame":"int64"}}]},"data":{"values":[[1,2]]}},"status":200}`,
		`{"refId":"A","frameId":"2","frame":{"schema":{"refId":"A","fields":[{"name":"v","type":"string","typeInfo":{"frame":"string"}}]},"data":{"values":[["x"]]}}}`,
		`{"refId":"A","frameId":"1","frame":{"data":{"values":[[3,4]]}},"status":200}`,
	)
	ctx := context.Background()
	want, err := serveType(t, "application/json", whole).Query(ctx, twoQueries)
	require.NoError(t, err)
	got, err := serveType(t, "text/jsonl; charset=utf-8", streamed).Query(ctx, twoQueries)
	require.NoError(t, err)

	wantJSON, err := json.Marshal(want)
	require.NoError(t, err)
	gotJSON, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, string(wantJSON), string(gotJSON))
	// The hidden query has no result either way.
	require.NotContains(t, got.Responses, "H")
}

func TestQueryStreamedLargeRecord(t *testing.T) {
	value := strings.Repeat("x", 128<<10)
	body := lines(`{"refId":"A","frame":{"schema":{"fields":[{"name":"message","typeInfo":{"frame":"string"}}]},"data":{"values":[["` + value + `"]]}}}`)
	rsp, err := serveType(t, "text/jsonl", body).Query(t.Context(), twoQueries)
	require.NoError(t, err)
	require.Equal(t, value, rsp.Responses["A"].Frames[0].Fields[0].At(0))
}

func TestQueryStreamInterruptedAfterRecord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/jsonl")
		// End the HTTP body early, but on a complete record boundary.
		w.Header().Set("Content-Length", "1024")
		_, _ = io.WriteString(w, lines(`{"refId":"A","status":200}`))
	}))
	t.Cleanup(srv.Close)
	client := queryclient.New(fakeAPI{url: srv.URL})
	rsp, err := client.Query(t.Context(), twoQueries)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.Nil(t, rsp)
}

func TestQueryStreamedContinuation(t *testing.T) {
	client := serveType(t, "text/jsonl", lines(
		`{"refId":"A","frameId":"1","frame":{"schema":{"refId":"A","fields":[{"name":"time","type":"time","typeInfo":{"frame":"time.Time"}},{"name":"a","type":"number","typeInfo":{"frame":"float64"}}]},"data":{"values":[[1000],[1]]}}}`,
		`{"refId":"A","frameId":"2","frame":{"schema":{"refId":"A","meta":{"continues":{"frameId":"1","fields":[0,1,-1]}},"fields":[{"name":"time","type":"time","typeInfo":{"frame":"time.Time"}},{"name":"a","type":"number","typeInfo":{"frame":"float64"}},{"name":"b","type":"number","typeInfo":{"frame":"float64"}}]},"data":{"values":[[2000],[2],[20]]}}}`,
		`{"refId":"A","frameId":"2","frame":{"data":{"values":[[3000],[3],[30]]}}}`,
	))
	rsp, err := client.Query(context.Background(), queryclient.Request{From: "now-1h", To: "now", Queries: []queryclient.Query{{RefID: "A"}}})
	require.NoError(t, err)
	frames := rsp.Responses["A"].Frames
	require.Len(t, frames, 1)
	require.Len(t, frames[0].Fields, 3)
	require.Equal(t, 3, frames[0].Rows())
	require.Equal(t, 20.0, frames[0].Fields[2].At(1))
}

func TestQueryStreamedErrors(t *testing.T) {
	client := serveType(t, "text/jsonl", lines(
		`{"refId":"A","frameId":"1","frame":{"schema":{"refId":"A","fields":[{"name":"id","type":"number","typeInfo":{"frame":"int64"}}]},"data":{"values":[[1]]}},"status":200}`,
		`{"refId":"B","status":403,"error":"query blocked","errorSource":"downstream"}`,
		`{"refId":"B","status":200}`,
		`{"refId":"A","error":"partial"}`,
	))
	rsp, err := client.Query(context.Background(), twoQueries)
	require.NoError(t, err)
	require.Equal(t, backend.Status(403), rsp.Responses["B"].Status)
	require.EqualError(t, rsp.Responses["B"].Error, "query blocked")
	require.Equal(t, backend.ErrorSourceDownstream, rsp.Responses["B"].ErrorSource)
	// An error without a status is a 500, and the frames before it stay.
	require.Equal(t, backend.StatusInternal, rsp.Responses["A"].Status)
	require.Len(t, rsp.Responses["A"].Frames, 1)
}

func TestQueryStreamedFailure(t *testing.T) {
	client := serveType(t, "text/jsonl", lines(
		`{"refId":"A","frameId":"1","frame":{"schema":{"refId":"A","fields":[{"name":"id","type":"number","typeInfo":{"frame":"int64"}}]},"data":{"values":[[1]]}}}`,
		`{"kind":"Status","apiVersion":"v1","metadata":{},"status":"Failure","message":"request timed out","reason":"Timeout","code":504}`,
	))
	rsp, err := client.Query(context.Background(), twoQueries)
	require.Nil(t, rsp)
	var qerr *queryclient.Error
	require.True(t, errors.As(err, &qerr), "error %v", err)
	require.Equal(t, &queryclient.Error{StatusCode: 504, Reason: "Timeout", Message: "request timed out"}, qerr)
}

func TestQueryStreamedInvalid(t *testing.T) {
	first := `{"refId":"A","frameId":"1","frame":{"schema":{"refId":"A","fields":[{"name":"id","type":"number","typeInfo":{"frame":"int64"}}]},"data":{"values":[[1]]}}}`
	for name, tc := range map[string]struct {
		body, want string
	}{
		"no refId":              {lines(`{"status":200}`), "a record without a refId"},
		"a null frame":          {lines(`{"refId":"A","frameId":"1","frame":null}`), "the frame is null"},
		"null schema":           {lines(`{"refId":"A","frame":{"schema":null,"data":{"values":[]}}}`), "the first chunk has no schema"},
		"missing frame data":    {lines(`{"refId":"A","frame":{"schema":{"fields":[]}}}`), "no data"},
		"empty later chunk":     {lines(first, `{"refId":"A","frameId":"1","frame":{}}`), "no data"},
		"null status":           {lines(first, `{"refId":"A","status":null}`), "status"},
		"two records on a line": {lines(first + `{"refId":"B","status":200}`), "after 0 records"},
		"no schema":             {lines(`{"refId":"A","frameId":"1","frame":{"data":{"values":[[1]]}}}`), "the first chunk has no schema"},
		"a schema again":        {lines(first, first), "may not include the schema"},
		"a string status":       {lines(`{"refId":"A","status":"200"}`), `query "A": status`},
		"a Status that is fine": {lines(`{"kind":"Status","status":"Success"}`), "not a failure"},
		"an unknown target":     {lines(`{"refId":"A","frameId":"2","frame":{"schema":{"meta":{"continues":{"frameId":"9","fields":[0]}},"fields":[{"name":"id","type":"number","typeInfo":{"frame":"int64"}}]},"data":{"values":[[1]]}}}`), `continues frame "9"`},
		"a broken line":         {first + "\n" + `{"refId":"A"`, "after 1 records"},
	} {
		t.Run(name, func(t *testing.T) {
			rsp, err := serveType(t, "text/jsonl", tc.body).Query(t.Context(), twoQueries)
			require.Nil(t, rsp)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestQueryUnknownType(t *testing.T) {
	_, err := serveType(t, "application/vnd.apache.arrow.stream", "ARROW1").Query(context.Background(), twoQueries)
	require.EqualError(t, err, "query: the response is application/vnd.apache.arrow.stream, and queryclient reads JSON, JSON lines and protobuf")
}
