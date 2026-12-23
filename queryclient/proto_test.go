package queryclient_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data/arrow"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/arrowcodec"
	"github.com/grafana/grafana-plugin-sdk-go/v3/queryclient"
)

const protobufType = "application/vnd.grafana.pluginv2.QueryDataResponse"

// pbResult is one result of a pluginv2.QueryDataResponse, as Grafana encodes it.
type pbResult struct {
	refID       string
	frames      [][]byte
	format      uint64 // ARROW = 0, JSON = 1
	err         string
	status      uint64
	errorSource string
}

// encode encodes a pluginv2.QueryDataResponse (proto/backend.proto of plugin SDK v0).
func encode(results ...pbResult) []byte {
	var msg []byte
	for _, r := range results {
		var dr []byte
		for _, f := range r.frames {
			dr = protowire.AppendTag(dr, 1, protowire.BytesType)
			dr = protowire.AppendBytes(dr, f)
		}
		if r.err != "" {
			dr = protowire.AppendTag(dr, 2, protowire.BytesType)
			dr = protowire.AppendString(dr, r.err)
		}
		if r.status != 0 {
			dr = protowire.AppendTag(dr, 4, protowire.VarintType)
			dr = protowire.AppendVarint(dr, r.status)
		}
		if r.errorSource != "" {
			dr = protowire.AppendTag(dr, 5, protowire.BytesType)
			dr = protowire.AppendString(dr, r.errorSource)
		}
		if r.format != 0 {
			dr = protowire.AppendTag(dr, 6, protowire.VarintType)
			dr = protowire.AppendVarint(dr, r.format)
		}
		// A field Query does not read.
		dr = protowire.AppendTag(dr, 3, protowire.BytesType)
		dr = protowire.AppendBytes(dr, []byte(`{}`))

		var entry []byte
		entry = protowire.AppendTag(entry, 1, protowire.BytesType)
		entry = protowire.AppendString(entry, r.refID)
		entry = protowire.AppendTag(entry, 2, protowire.BytesType)
		entry = protowire.AppendBytes(entry, dr)
		msg = protowire.AppendTag(msg, 1, protowire.BytesType)
		msg = protowire.AppendBytes(msg, entry)
	}
	return msg
}

// serveBytes answers every request with the status, content type and body, and records the
// request's Accept header.
func serveBytes(t *testing.T, status int, contentType string, body []byte) (*queryclient.Client, *string) {
	t.Helper()
	var accept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept = r.Header.Get("Accept")
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return queryclient.New(fakeAPI{url: srv.URL}), &accept
}

func testFrame() *data.Frame {
	return data.NewFrame("result",
		data.NewField("value", data.Labels{"host": "a"}, []float64{1, 2}),
		data.NewField("name", nil, []*string{new("x"), nil}),
	).SetMeta(&data.FrameMeta{ExecutedQueryString: "up"})
}

// The protobuf response, with Arrow or JSON frames, gives the response Grafana sends as JSON.
func TestQueryProtobuf(t *testing.T) {
	ctx := context.Background()
	whole := backend.QueryDataResponse{Responses: backend.Responses{
		"A": {Status: backend.StatusOK, Frames: data.Frames{testFrame()}},
		"B": {Status: backend.StatusBadRequest, Error: errors.New("bad query"), ErrorSource: backend.ErrorSourceDownstream, Frames: data.Frames{}},
	}}
	wholeJSON, err := json.Marshal(whole)
	require.NoError(t, err)
	want, err := serveType(t, "application/json", string(wholeJSON)).Query(ctx, twoQueries)
	require.NoError(t, err)

	arrowFrame, err := arrow.MarshalFrame(testFrame())
	require.NoError(t, err)
	jsonFrame, err := json.Marshal(testFrame())
	require.NoError(t, err)
	b := pbResult{refID: "B", err: "bad query", status: 400, errorSource: "downstream"}

	for name, a := range map[string]pbResult{
		"arrow": {refID: "A", frames: [][]byte{arrowFrame}, status: 200},
		"json":  {refID: "A", frames: [][]byte{jsonFrame}, format: 1, status: 200},
	} {
		t.Run(name, func(t *testing.T) {
			// A failed query sets the status, and the body has every result.
			client, accept := serveBytes(t, http.StatusBadRequest, protobufType, encode(a, b))
			got, err := client.Query(ctx, twoQueries)
			require.NoError(t, err)
			require.Equal(t, protobufType+", text/jsonl, application/json", *accept)

			wantJSON, err := json.Marshal(want)
			require.NoError(t, err)
			gotJSON, err := json.Marshal(got)
			require.NoError(t, err)
			require.JSONEq(t, string(wantJSON), string(gotJSON))
		})
	}
}

// Without data/arrow, Query does not ask for the protobuf response, and does not read Arrow frames.
func TestQueryProtobufWithoutArrow(t *testing.T) {
	codec := arrowcodec.Arrow
	arrowcodec.Arrow = nil
	t.Cleanup(func() { arrowcodec.Arrow = codec })

	arrowFrame, err := arrow.MarshalFrame(testFrame())
	require.NoError(t, err)
	client, accept := serveBytes(t, http.StatusOK, protobufType, encode(pbResult{refID: "A", frames: [][]byte{arrowFrame}}))
	_, err = client.Query(context.Background(), twoQueries)
	require.Equal(t, "text/jsonl, application/json", *accept)
	require.ErrorIs(t, err, arrowcodec.ErrNotLinked)
	require.ErrorContains(t, err, "import github.com/grafana/grafana-plugin-sdk-go/v3/data/arrow")

	// JSON frames need no import. Media types are compared without case.
	jsonFrame, err := json.Marshal(testFrame())
	require.NoError(t, err)
	client, _ = serveBytes(t, http.StatusOK, strings.ToLower(protobufType), encode(pbResult{refID: "A", frames: [][]byte{jsonFrame}, format: 1}))
	rsp, err := client.Query(context.Background(), twoQueries)
	require.NoError(t, err)
	require.Equal(t, 2, rsp.Responses["A"].Frames[0].Rows())
}

func TestQueryProtobufHTTPFailureWithoutResults(t *testing.T) {
	client, _ := serveBytes(t, http.StatusBadGateway, protobufType, nil)
	rsp, err := client.Query(t.Context(), twoQueries)
	var status *queryclient.Error
	require.ErrorAs(t, err, &status)
	require.Equal(t, http.StatusBadGateway, status.StatusCode)
	require.Nil(t, rsp)
}

func TestQueryProtobufInvalid(t *testing.T) {
	for name, tc := range map[string]struct {
		body []byte
		want string
	}{
		"truncated":      {encode(pbResult{refID: "A", status: 200})[:5], "read the protobuf response"},
		"unknown format": {encode(pbResult{refID: "A", frames: [][]byte{{1}}, format: 7}), `query "A": frame 0: unknown frame format 7`},
		"bad arrow":      {encode(pbResult{refID: "A", frames: [][]byte{[]byte("ARROW1")}}), `query "A": frame 0`},
	} {
		t.Run(name, func(t *testing.T) {
			client, _ := serveBytes(t, http.StatusOK, protobufType, tc.body)
			_, err := client.Query(context.Background(), twoQueries)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// testdata/pluginv2-querydataresponse.pb is what plugin SDK v0 encodes for a response with the
// frame of testFrame, refId "A", in Arrow, and a failed query "B":
//
//	p, _ := backend.ToProto().QueryDataResponse(backend.DataFrameFormat_ARROW, rsp)
//	b, _ := proto.Marshal(p)
func TestQueryProtobufFromV0(t *testing.T) {
	b, err := os.ReadFile("testdata/pluginv2-querydataresponse.pb")
	require.NoError(t, err)
	client, _ := serveBytes(t, http.StatusBadRequest, protobufType, b)
	got, err := client.Query(context.Background(), twoQueries)
	require.NoError(t, err)

	frame := testFrame()
	frame.RefID = "A"
	wholeJSON, err := json.Marshal(backend.QueryDataResponse{Responses: backend.Responses{
		"A": {Status: backend.StatusOK, Frames: data.Frames{frame}},
		"B": {Status: backend.StatusBadRequest, Error: errors.New("bad query"), ErrorSource: backend.ErrorSourceDownstream},
	}})
	require.NoError(t, err)
	want, err := serveType(t, "application/json", string(wholeJSON)).Query(context.Background(), twoQueries)
	require.NoError(t, err)

	wantJSON, err := json.Marshal(want)
	require.NoError(t, err)
	gotJSON, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, string(wantJSON), string(gotJSON))
}
