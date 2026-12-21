package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func TestMatchProxyPathForwarding(t *testing.T) {
	version := sdkmanifest.VersionDefinition{Name: "v1", OpenAPI: sdkmanifest.VersionOpenAPI{Paths: map[string]spec3.PathProps{
		"/proxy/items/{path:*}": {Get: &spec3.Operation{}},
	}}}
	parsed, problems := parseTestVersion(version, nil, Options{})
	require.Empty(t, problems)
	mux := http.NewServeMux()
	for _, route := range parsed {
		mux.HandleFunc("GET /"+route.Pattern, func(w http.ResponseWriter, r *http.Request) {
			rest, matched := MatchProxyPath(route, r.URL.EscapedPath())
			if !matched {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("X-Forwarded-Path", rest)
			w.WriteHeader(http.StatusNoContent)
		})
	}
	for _, tc := range []struct {
		path, rest string
		status     int
	}{
		{"/proxy/items/one", "one", 204},
		{"/proxy/items/one/", "one", 204},
		{"/proxy/items/one/two/", "one/two", 204},
		{"/proxy/items/a%2Fb/", "a/b", 204},
		{"/proxy/items/a%252Fb", "a%2Fb", 204},
		{"/proxy/items/", "", 404},
	} {
		t.Run(tc.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, httptest.NewRequest("GET", tc.path, nil))
			require.Equal(t, tc.status, response.Code)
			require.Equal(t, tc.rest, response.Header().Get("X-Forwarded-Path"))
		})
	}
}

func TestMatchProxyPath(t *testing.T) {
	for _, tc := range []struct {
		declared, path, rest string
		matched              bool
	}{
		{"/proxy/{id}", "/proxy/123/", "", true},
		{"/proxy/{id}", "/proxy/123/child", "", false},
		{"/proxy/hello%20world", "/proxy/hello%20world", "", true},
		{"/proxy/{path:*}", "/proxy/bad%escape", "", false},
		{"/proxy/{path:*}", "/other/value", "", false},
		{"/proxy/{path}", "/proxy/a/b/", "a/b", true},
	} {
		rest, matched := MatchProxyPath(Route{Declared: tc.declared}, tc.path)
		require.Equal(t, tc.matched, matched)
		require.Equal(t, tc.rest, rest)
	}
}
