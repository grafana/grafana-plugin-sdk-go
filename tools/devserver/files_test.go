package devserver

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
}

func TestFiles(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{ //nolint:gosec // request file names and synthetic requests, not credentials
		"token/viewer.json":     `{"sub": "access-policy:grafana", "act": {"username": "${{ .Env.USER }}"}}`,
		"token/admin.json":      `{"sub": "access-policy:grafana"}`,
		"http/health.json":      `{"path": "/apis/g/v1/namespaces/default/app/instance/health"}`,
		"http/bad-field.json":   `{"path": "/apis/g/v1/hello", "parent": {}}`,
		"http/not-apis.json":    `{"path": "/api/health"}`,
		"http/slow.json":        `{"method": "POST", "path": "/apis/g/v1/namespaces/default/datasources/ds1/query", "body": {"queries": [{"refId": "A", "delayMs": 1000}]}}`,
		"http/hello.json":       `{"path": "/apis/g/v1/hello", "headers": {"X-Key": ["${{ .Env.KEY }}"]}}`,
		"http/broken.json":      `{"path": `,
		"admission/array.json":  `[1]`,
		"conversion/to-v1.json": `{"target": {"version": "v1"}, "objects": []}`,
		"conversion/notes.txt":  `ignored`,
		"unknown/thing.json":    `{}`,
	})
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "http", "nested.json"), 0o750))

	s, err := New("localhost:1", WithRequestsDir(dir))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	resp, err := readRequestFiles(s.requestsDir)
	require.NoError(t, err)
	require.True(t, resp.Exists)
	require.Equal(t, dir, resp.Dir)
	require.ElementsMatch(t, requestKinds, keys(resp.Files))

	names := func(kind string) []string {
		var out []string
		for _, f := range resp.Files[kind] {
			out = append(out, f.Name)
		}
		return out
	}
	require.Equal(t, []string{"admin", "viewer"}, names("token"))
	require.Equal(t, []string{"bad-field", "broken", "health", "hello", "not-apis", "slow"}, names("http"))
	require.Equal(t, []string{"to-v1"}, names("conversion"))

	byPath := map[string]requestFile{}
	for _, files := range resp.Files {
		for _, f := range files {
			byPath[f.Path] = f
		}
	}
	require.Empty(t, byPath["token/viewer.json"].Error)
	require.Contains(t, byPath["token/viewer.json"].Content, "${{ .Env.USER }}", "templates are served as written")
	for _, ok := range []string{"http/health.json", "http/hello.json", "http/slow.json"} {
		require.Empty(t, byPath[ok].Error, ok)
	}
	for _, bad := range []string{"http/bad-field.json", "http/not-apis.json", "http/broken.json"} {
		require.NotEmpty(t, byPath[bad].Error, bad)
	}
	require.Equal(t, "a request file holds a JSON object", byPath["admission/array.json"].Error)

	t.Run("served", func(t *testing.T) {
		hs := newTestServerWith(t, "localhost:1", WithRequestsDir(dir))
		got := get[filesResponse](t, hs.URL+"/api/files")
		require.Len(t, got.Files["token"], 2)
	})

	t.Run("missing directory", func(t *testing.T) {
		resp, err := readRequestFiles(filepath.Join(dir, "nope"))
		require.NoError(t, err)
		require.False(t, resp.Exists)
		require.Empty(t, resp.Files["http"])
	})
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestRenderedOnSend checks that a call renders the templates in the request and in the
// access token claims, and that a missing variable fails the call before it is sent.
func TestRenderedOnSend(t *testing.T) {
	route := &fakeRoute{requests: make(chan *pluginproto.CallRouteRequest, 1)}
	addr := startPluginWith(t, plugin.Handlers{CallRoute: route}, nil)
	s, err := New(addr, WithManifestFile(testAppManifest))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	s.renderer = renderer{environ: func() []string { return []string{"KEY=k-123", "WHO=alice"} }}
	hs := newHTTPServer(t, s)

	const hello = "/apis/testapp.ext.grafana.app/v1alpha1/namespaces/default/hello"
	events := postStream(t, hs.URL+"/api/http", `{
		"request": {"path": "`+hello+`", "headers": {"X-Key": ["${{ .Env.KEY }}"]}},
		"accessToken": {"sub": "access-policy:grafana", "namespace": "default",
			"act": {"sub": "user:1", "identifier": "1", "type": "user", "username": "${{ .Env.WHO }}"}}
	}`)
	req := <-route.requests
	require.Equal(t, []string{"k-123"}, req.GetHeaders()["X-Key"].GetValues())
	var first routeChunk
	require.NoError(t, unmarshalChunk(events[1], &first))
	require.Contains(t, first.Body, "alice ")

	code, _ := post(t, hs.URL+"/api/http", `{"request": {"path": "`+hello+`", "body": "${{ .Env.MISSING }}"}}`)
	require.Equal(t, http.StatusBadRequest, code)
	code, _ = post(t, hs.URL+"/api/http", `{"request": {"path": "`+hello+`"}, "accessToken": {"sub": "${{ .Env.MISSING }}"}}`)
	require.Equal(t, http.StatusBadRequest, code)
	require.Empty(t, route.requests)
}
