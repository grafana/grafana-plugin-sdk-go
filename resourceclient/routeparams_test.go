package resourceclient

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

func TestQueryValues(t *testing.T) {
	type params struct {
		Name     *string  `json:"name,omitempty"`
		Limit    *int     `json:"limit,omitempty"`
		Download *bool    `json:"download,omitempty"`
		Tags     []string `json:"tags,omitempty"`
		Offset   int      `json:"offset"`
	}
	name, limit, download := "grafana", 20, false

	values, err := QueryValues(params{Name: &name, Limit: &limit, Download: &download, Tags: []string{"a", "b"}})
	require.NoError(t, err)
	require.Equal(t, url.Values{
		"name":     {"grafana"},
		"limit":    {"20"},
		"download": {"false"},
		"tags":     {"a", "b"},
		"offset":   {"0"},
	}, values)

	values, err = QueryValues(params{})
	require.NoError(t, err)
	require.Equal(t, url.Values{"offset": {"0"}}, values, "unset optional parameters are left out")

	_, err = QueryValues(struct {
		Filter map[string]string `json:"filter"`
	}{Filter: map[string]string{"a": "b"}})
	require.ErrorContains(t, err, `query parameter "filter"`)
}

func TestExpandRoutePath(t *testing.T) {
	for _, tc := range []struct {
		path    string
		params  map[string]string
		want    string
		wantErr string
	}{
		{path: "/files/{file}", params: map[string]string{"file": "report.csv"}, want: "files/report.csv"},
		{path: "/files/{file}/raw", params: map[string]string{"file": "a b"}, want: "files/a b/raw"},
		{path: "/tree/{rest...}", params: map[string]string{"rest": "a/b/c"}, want: "tree/a/b/c"},
		{path: "/tree/{rest:*}", params: map[string]string{"rest": "a/b"}, want: "tree/a/b"},
		{path: "/tree/{path}", params: map[string]string{"path": "a/b"}, want: "tree/a/b"},
		{path: "/static", params: map[string]string{}, want: "static"},
		{path: "/files/{file}", params: map[string]string{}, wantErr: `path parameter "file" needs a value`},
		{path: "/files/{file}", params: map[string]string{"file": ""}, wantErr: `path parameter "file" needs a value`},
		{path: "/files/{file}", params: map[string]string{"file": "../x"}, wantErr: "cannot hold a slash"},
		{path: "/files/{file}", params: map[string]string{"file": "a", "other": "b"}, wantErr: `has no parameter "other"`},
	} {
		got, err := expandRoutePath(tc.path, tc.params)
		if tc.wantErr != "" {
			require.ErrorContains(t, err, tc.wantErr, tc.path)
			continue
		}
		require.NoError(t, err, tc.path)
		require.Equal(t, tc.want, got, tc.path)
	}
}

// A route request fills its path parameters, and each one is escaped as a path segment.
func TestRouteRequestPathParams(t *testing.T) {
	client, server := getClientTestSetup(testKind)
	defer server.Close()
	var got string
	server.responseFunc = func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.EscapedPath()
		_, _ = w.Write([]byte("{}"))
	}
	_, err := client.SubresourceRequest(context.Background(), resource.Identifier{Namespace: "ns", Name: "w1"}, resource.CustomRouteRequestOptions{
		Path:       "/files/{file}",
		Verb:       http.MethodGet,
		PathParams: map[string]string{"file": "a b?.csv"},
	})
	require.NoError(t, err)
	require.Equal(t, "/apis/group/version/namespaces/ns/"+testSchema.Resource()+"/w1/files/a%20b%3F.csv", got)
}
