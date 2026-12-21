package devserver

import (
	"encoding/json/v2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

const chainManifest = `{
 "apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest",
 "spec":{"id":"example-datasource","server":true,"apis":[{
   "group":"example.ext.grafana.app","preferredVersion":"v2",
   "versions":[{"name":"v0","served":true},{"name":"v1","served":true},{"name":"v2","served":true}],
   "kinds":{"Thing":{"resource":"things","plural":"Things","versions":{
     "v0":{"schemas":{"Thing":{"type":"object","properties":{"spec":{"type":"object"}}}}},
     "v1":{"schemas":{"Thing":{"type":"object","properties":{"spec":{"type":"object"}}}}},
     "v2":{"schemas":{"Thing":{"type":"object","properties":{"spec":{"type":"object"}}}}}
   },
     "hooks":{"conversions":[
       {"engine":"plugin"},
       {"source":"v0","target":"v1","engine":"noop"},
       {"source":"v1","target":"v2","engine":"risor","script":"{...object, spec: {value: 42, from: object.apiVersion}}"}
     ]}
   }}
 }]}
}`

func TestConversionTesterReload(t *testing.T) {
	file := filepath.Join(t.TempDir(), "plugin.api.json")
	write := func(content string) {
		t.Helper()
		require.NoError(t, os.WriteFile(file, []byte(content), 0600))
	}
	write(chainManifest)
	fake := &fakeConversion{requests: make(chan *pluginproto.ConvertObjectsRequest, 4)}
	s, err := New(startPluginWith(t, plugin.Handlers{Conversion: fake}, nil), WithManifestFile(file))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	hs := newHTTPServer(t, s)
	send := func() callResponse {
		t.Helper()
		code, out := post(t, hs.URL+"/api/conversion", `{"request":{"target":{"version":"v2"},"uid":"abc",
			"objects":[{"kind":"Thing","apiVersion":"example.ext.grafana.app/v0","spec":{"n":1}}]}}`)
		require.Equal(t, http.StatusOK, code)
		return out
	}
	check := func(value string) {
		t.Helper()
		out := send()
		require.Equal(t, "OK", out.Code, out.Message)
		var result conversionResult
		require.NoError(t, json.Unmarshal(out.Response, &result))
		require.Equal(t, "abc", result.UID)
		require.Len(t, result.Converted, 1)
		require.JSONEq(t, `{"kind":"Thing","apiVersion":"example.ext.grafana.app/v2","spec":{"value":`+value+`,"from":"example.ext.grafana.app/v1"}}`, string(result.Converted[0].Object))
	}
	check("42")
	first, err := s.readManifest()
	require.NoError(t, err)
	view := get[manifestView](t, hs.URL+"/api/manifest")
	var pairs []string
	for _, api := range view.APIs {
		for _, ep := range api.Endpoints {
			if ep.Tester == "conversion" {
				pairs = append(pairs, ep.Path)
			}
		}
	}
	require.Len(t, pairs, 6)
	require.Contains(t, pairs, "Thing v0 → v2")
	same, err := s.readManifest()
	require.NoError(t, err)
	require.Same(t, first, same)
	require.Empty(t, fake.requests)

	// A same-length edit must replace the compiled program.
	write(strings.Replace(chainManifest, "42", "43", 1))
	check("43")
	write(strings.Replace(chainManifest, "value: 42", "value: (", 1))
	require.NotEqual(t, "OK", send().Code)
	require.Len(t, get[manifestView](t, hs.URL+"/api/manifest").ScriptWarnings, 1)
	write("{")
	require.NotEqual(t, "OK", send().Code)
	require.Empty(t, fake.requests)

	// A plugin step in a chain gets only its own edge, then Risor runs locally.
	write(strings.Replace(chainManifest, `"noop"`, `"plugin"`, 1))
	check("42")
	require.Len(t, fake.requests, 1)
	require.Equal(t, "v1", (<-fake.requests).GetTarget().GetVersion())
	require.NoError(t, os.Remove(file))
	require.Equal(t, "OK", send().Code)
	require.Len(t, fake.requests, 1)
	require.Equal(t, "v2", (<-fake.requests).GetTarget().GetVersion())
}

func TestConcurrentManifestLoad(t *testing.T) {
	s, err := New("localhost:1", WithManifestFile(testAppManifest))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	const n = 12
	loaded := make(chan *loadedManifest, n)
	for range n {
		go func() {
			m, err := s.readManifest()
			if err != nil {
				t.Error(err)
			}
			loaded <- m
		}()
	}
	first := <-loaded
	require.NotNil(t, first)
	for range n - 1 {
		require.Same(t, first, <-loaded)
	}
}
