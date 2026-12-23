package plugincompat

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginjson"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

// These expectations follow Grafana's MatchRoute/web.Tree behavior. Keep them
// explicit so the compatibility checker is not its own test oracle.
func TestLegacyProxyMatchingReference(t *testing.T) {
	declarations := []*pluginjson.Route{
		{Path: "foo/*", Method: "GET"},
		{Path: "foo/bar", Method: "GET"},
		{Path: "item/:id", Method: "POST"},
		{Path: "middle/*/end", Method: "*"},
	}
	for _, tc := range []struct {
		method, path string
		index        int
		rest         string
		wildcard     bool
	}{
		{"GET", "foo/bar", 0, "bar", true},
		{"GET", "foo/bar/", 0, "bar", true},
		{"GET", "foo/bar/baz", 0, "bar/baz", true},
		{"GET", "foo", -1, "", false},
		{"GET", "foo/", -1, "", false},
		{"HEAD", "foo/bar", -1, "", false},
		{"POST", "item/123", 2, "", false},
		{"POST", "item/123/", 2, "", false},
		{"POST", "item/123/child", -1, "", false},
		{"DELETE", "middle/one/end/", 3, "", false},
		{"DELETE", "middle/one/two/end", -1, "", false},
		{"GET", "foo/a%2Fb", 0, "a/b", true},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			index, rest, wildcard := legacyProxyMatch(declarations, tc.method, tc.path)
			require.Equal(t, tc.index, index)
			require.Equal(t, tc.rest, rest)
			require.Equal(t, tc.wildcard, wildcard)
		})
	}
}

func TestConvertedProxyTrailingSlashes(t *testing.T) {
	for _, path := range []string{"foo", "foo/:id", "foo/*/end", "/foo/"} {
		t.Run(path, func(t *testing.T) {
			manifest, err := DeriveManifestFromPluginJSON(strings.NewReader(fmt.Sprintf(
				`{"id":"example-app","type":"app","routes":[{"path":%q,"method":"POST","url":"https://example.com"}]}`, path)))
			require.NoError(t, err)
			parsed, problems := routes.Parse(manifest.APIs[0], manifest.APIs[0].Versions[0].Name, routes.Options{})
			require.Empty(t, problems)
			mux := http.NewServeMux()
			for _, route := range parsed {
				for method := range routes.Operations(&route.Operations) {
					mux.HandleFunc(method+" /"+route.Pattern, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
				}
			}
			filled := strings.Trim(path, "/")
			filled = strings.ReplaceAll(strings.ReplaceAll(filled, ":id", "value"), "*", "value")
			root := "/namespaces/default/app/instance/proxy/"
			for _, suffix := range []string{"", "/"} {
				response := httptest.NewRecorder()
				mux.ServeHTTP(response, httptest.NewRequest("POST", root+filled+suffix, nil))
				require.Equal(t, http.StatusNoContent, response.Code)
				require.Empty(t, response.Header().Get("Location"))
			}
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, httptest.NewRequest("POST", root+filled+"/child", nil))
			require.Equal(t, http.StatusNotFound, response.Code)
		})
	}
}

func TestProxyCompatibleCatchAll(t *testing.T) {
	for _, path := range []string{"foo/*", "foo/bar/*"} {
		_, err := DeriveManifestFromPluginJSON(strings.NewReader(fmt.Sprintf(
			`{"id":"example-app","type":"app","routes":[{"path":%q,"url":"https://example.com"}]}`, path)))
		require.NoError(t, err)
	}
}

func TestProxyCompatibilityDetectsMissingAlias(t *testing.T) {
	legacy, err := pluginjson.Read(strings.NewReader(`{"id":"example-app","type":"app","routes":[{"path":"foo","method":"GET","url":"https://example.com"}]}`))
	require.NoError(t, err)
	manifest, err := manifestFromPluginJSON(legacy)
	require.NoError(t, err)
	version := manifest.APIs[0].Versions[0]
	delete(version.OpenAPI.Paths, legacySettingsRoot+"/proxy/foo/")
	parsed, problems := routes.Parse(manifest.APIs[0], version.Name, routes.Options{})
	require.Empty(t, problems)
	require.ErrorContains(t, verifyLegacyProxyRoutes(legacy.Routes, legacySettingsRoot, parsed, map[*spec3.Operation]int{version.OpenAPI.Paths[legacySettingsRoot+"/proxy/foo"].Get: 0}), `GET "foo/" changes legacy matching`)
}
