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

// fakeAPI sends requests to a test server, in the namespace "stacks-1", as grafanaclient does.
type fakeAPI struct {
	url string
}

func (f fakeAPI) NewRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	return http.NewRequestWithContext(ctx, method, f.url+strings.ReplaceAll(path, "{namespace}", "stacks-1"), body)
}

func (fakeAPI) Do(req *http.Request) (*http.Response, error) {
	return http.DefaultClient.Do(req) // #nosec G704 -- the test server.
}

// serve answers every request with status and body, and records the last request's body.
func serve(t *testing.T, status int, body string) (*queryclient.Client, *map[string]any) {
	t.Helper()
	got := map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/apis/datasource.grafana.app/v0alpha1/namespaces/stacks-1/query", r.URL.Path)
		require.Equal(t, "application/json", r.Header.Get("Content-Type"))
		require.Contains(t, r.Header.Get("Accept"), "text/jsonl, application/json")
		require.NoError(t, json.UnmarshalRead(r.Body, &got))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return queryclient.New(fakeAPI{url: srv.URL}), &got
}

func TestQuery(t *testing.T) {
	ctx := context.Background()

	t.Run("sends the request and reads the results", func(t *testing.T) {
		client, got := serve(t, http.StatusOK, `{"kind":"QueryDataResponse","apiVersion":"datasource.grafana.app/v0alpha1","results":{"A":{"status":200,"frames":[]}}}`)
		rsp, err := client.Query(ctx, queryclient.Request{
			From: "now-1h",
			To:   "now",
			Queries: []queryclient.Query{{
				RefID:         "A",
				Datasource:    queryclient.DataSourceRef{Type: "prometheus", UID: "p1"},
				MaxDataPoints: 100,
				IntervalMS:    1000,
				Model:         map[string]any{"expr": "up", "refId": "ignored"},
			}},
		})
		require.NoError(t, err)
		require.Contains(t, rsp.Responses, "A")
		require.Equal(t, backend.StatusOK, rsp.Responses["A"].Status)
		require.Equal(t, map[string]any{
			"from": "now-1h",
			"to":   "now",
			"queries": []any{map[string]any{
				"refId":         "A",
				"datasource":    map[string]any{"type": "prometheus", "uid": "p1"},
				"maxDataPoints": float64(100),
				"intervalMs":    float64(1000),
				"expr":          "up",
			}},
		}, *got)
	})

	t.Run("a query's own time range", func(t *testing.T) {
		client, got := serve(t, http.StatusOK, `{"results":{"A":{}}}`)
		type model struct {
			Expr string `json:"expr"`
		}
		_, err := client.Query(ctx, queryclient.Request{
			Queries: []queryclient.Query{{
				RefID:     "A",
				QueryType: "range",
				Hide:      true,
				TimeRange: &queryclient.TimeRange{From: "1700000000000", To: "1700000600000"},
				Model:     model{Expr: "up"},
			}},
		})
		require.NoError(t, err)
		require.Equal(t, map[string]any{
			"queries": []any{map[string]any{
				"refId":     "A",
				"queryType": "range",
				"hide":      true,
				"timeRange": map[string]any{"from": "1700000000000", "to": "1700000600000"},
				"expr":      "up",
			}},
		}, *got)
	})

	t.Run("failed queries come with the results", func(t *testing.T) {
		client, _ := serve(t, http.StatusBadRequest, `{"results":{"A":{"status":400,"error":"parse error","errorSource":"downstream"},"B":{"status":200}}}`)
		rsp, err := client.Query(ctx, queryclient.Request{From: "now-1h", To: "now", Queries: []queryclient.Query{{RefID: "A"}, {RefID: "B"}}})
		require.NoError(t, err)
		require.Equal(t, backend.StatusBadRequest, rsp.Responses["A"].Status)
		require.EqualError(t, rsp.Responses["A"].Error, "parse error")
		require.Equal(t, backend.ErrorSourceDownstream, rsp.Responses["A"].ErrorSource)
		require.Equal(t, backend.StatusOK, rsp.Responses["B"].Status)
	})

	t.Run("a request Grafana does not run", func(t *testing.T) {
		client, _ := serve(t, http.StatusForbidden, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","message":"no access to data source p1","code":403}`)
		_, err := client.Query(ctx, queryclient.Request{From: "now-1h", To: "now", Queries: []queryclient.Query{{RefID: "A"}}})
		var qerr *queryclient.Error
		require.True(t, errors.As(err, &qerr), "error %v", err)
		require.Equal(t, &queryclient.Error{StatusCode: 403, Reason: "Forbidden", Message: "no access to data source p1"}, qerr)
		require.EqualError(t, err, "query: 403: no access to data source p1")
	})

	t.Run("an answer that is not a status", func(t *testing.T) {
		client, _ := serve(t, http.StatusBadGateway, "upstream unavailable\n")
		_, err := client.Query(ctx, queryclient.Request{From: "now-1h", To: "now", Queries: []queryclient.Query{{RefID: "A"}}})
		require.EqualError(t, err, "query: 502: upstream unavailable")
	})
}

func TestQueryMissingResults(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `{"kind":"QueryDataResponse","apiVersion":"datasource.grafana.app/v0alpha1"}`} {
		client, _ := serve(t, http.StatusOK, body)
		rsp, err := client.Query(t.Context(), twoQueries)
		require.ErrorContains(t, err, "missing results", body)
		require.Nil(t, rsp)
	}

	// An explicit empty result set is valid, for example when all queries are hidden.
	client, _ := serve(t, http.StatusOK, `{"results":{}}`)
	rsp, err := client.Query(t.Context(), queryclient.Request{
		From: "now-1h", To: "now", Queries: []queryclient.Query{{RefID: "H", Hide: true}},
	})
	require.NoError(t, err)
	require.Empty(t, rsp.Responses)
}

func TestQueryInvalid(t *testing.T) {
	client, _ := serve(t, http.StatusOK, `{"results":{}}`)
	for name, tc := range map[string]struct {
		req  queryclient.Request
		want string
	}{
		"no queries": {
			req:  queryclient.Request{From: "now-1h", To: "now"},
			want: "query: no queries",
		},
		"no refId": {
			req:  queryclient.Request{From: "now-1h", To: "now", Queries: []queryclient.Query{{}}},
			want: "query: queries[0] has no RefID",
		},
		"a refId used twice": {
			req:  queryclient.Request{From: "now-1h", To: "now", Queries: []queryclient.Query{{RefID: "A"}, {RefID: "A"}}},
			want: `query: RefID "A" is used twice`,
		},
		"no time range": {
			req:  queryclient.Request{Queries: []queryclient.Query{{RefID: "A"}}},
			want: `query "A": no time range: set From and To on the request, or TimeRange on the query`,
		},
		"missing local start": {
			req:  queryclient.Request{Queries: []queryclient.Query{{RefID: "A", TimeRange: &queryclient.TimeRange{To: "now"}}}},
			want: `query "A": incomplete time range`,
		},
		"partial override of a complete request range": {
			req:  queryclient.Request{From: "now-1h", To: "now", Queries: []queryclient.Query{{RefID: "A", TimeRange: &queryclient.TimeRange{From: "now-5m"}}}},
			want: `query "A": incomplete time range`,
		},
		"a model that is not an object": {
			req:  queryclient.Request{From: "now-1h", To: "now", Queries: []queryclient.Query{{RefID: "A", Model: "up"}}},
			want: `query "A": model: not a JSON object`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := client.Query(context.Background(), tc.req)
			require.ErrorContains(t, err, tc.want)
		})
	}
}
