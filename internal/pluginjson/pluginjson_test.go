package pluginjson

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRead(t *testing.T) {
	plugin, err := Read(strings.NewReader(`{
		"id":"example-app", "type":"app", "name":"Example", "backend":true,
		"executable":"gpx_example", "autoEnabled":true,
		"info":{"version":"1.0.0"}, "future":{"number":9007199254740993},
		"roles":[{"role":{"name":"Reader"}}],
		"routes":[{
			"path":"api", "method":"GET,POST", "reqRole":"Admin", "reqAction":"example:read",
			"url":"https://{{ .JsonData.host }}/api", "authType":"jwt",
			"headers":[{"name":"X-Key","content":"{{ .SecureJsonData.key }}"}],
			"urlParams":[{"name":"q","content":"{{ .JsonData.query }}"}],
			"tokenAuth":{"url":"https://example.com/token","params":{"client_id":"id"}},
			"jwtTokenAuth":{"scopes":["read"],"params":{"private_key":"{{ .SecureJsonData.key }}"}},
			"body":{"number":9007199254740993,"template":"{{ .JsonData.value }}"},
			"futureRouteOption":true
		}]
	}`))
	require.NoError(t, err)
	require.Equal(t, "example-app", plugin.ID)
	require.Equal(t, "Example", plugin.Name)
	require.True(t, plugin.Backend)
	require.True(t, plugin.AutoEnabled)
	require.Equal(t, "gpx_example", plugin.Executable)
	require.JSONEq(t, `{"version":"1.0.0"}`, string(plugin.Fields["info"]))
	require.Equal(t, `{"number":9007199254740993}`, string(plugin.Fields["future"]))
	require.JSONEq(t, `[{"role":{"name":"Reader"}}]`, string(plugin.Fields["roles"]))
	require.Len(t, plugin.Routes, 1)
	route := plugin.Routes[0]
	require.Equal(t, "api", route.Path)
	require.Equal(t, "GET,POST", route.Method)
	require.Equal(t, "Admin", string(route.ReqRole))
	require.Equal(t, "example:read", route.ReqAction)
	require.Equal(t, "https://{{ .JsonData.host }}/api", route.URL)
	require.Equal(t, "jwt", route.AuthType)
	require.Equal(t, "{{ .SecureJsonData.key }}", route.Headers[0].Content)
	require.Equal(t, "{{ .JsonData.query }}", route.URLParams[0].Content)
	require.Equal(t, "id", route.TokenAuth.Params["client_id"])
	require.Equal(t, []string{"read"}, route.JwtTokenAuth.Scopes)
	require.Equal(t, `{"number":9007199254740993,"template":"{{ .JsonData.value }}"}`, string(route.Body))
	require.Equal(t, "true", string(route.Fields["futureRouteOption"]))
}

func TestReadTypes(t *testing.T) {
	for _, kind := range []string{"app", "datasource", "panel", "renderer"} {
		t.Run(kind, func(t *testing.T) {
			plugin, err := Read(strings.NewReader(`{"id":"example","type":"` + kind + `","metrics":true,"logs":true,"tracing":true,"alerting":true,"streaming":true,"annotations":true}`))
			require.NoError(t, err)
			require.Equal(t, kind, plugin.Type)
			require.True(t, plugin.Metrics && plugin.Logs && plugin.Tracing && plugin.Alerting && plugin.Streaming && plugin.Annotations)
			require.Nil(t, plugin.Routes)
		})
	}
}

func TestReadIAM(t *testing.T) {
	plugin, err := Read(strings.NewReader(`{
		"id":"example-app", "type":"app",
		"iam":{"permissions":[
			{"action":"datasources:read","scope":"datasources:*"},
			{"action":"orgs:read"}
		],"future":{"number":9007199254740993}}
	}`))
	require.NoError(t, err)
	require.NotNil(t, plugin.IAM)
	require.Equal(t, []Permission{
		{Action: "datasources:read", Scope: "datasources:*"},
		{Action: "orgs:read"},
	}, plugin.IAM.Permissions)
	require.Contains(t, string(plugin.Fields["iam"]), `"number":9007199254740993`)

	for _, input := range []string{
		`{"id":"example-app","type":"app"}`,
		`{"id":"example-app","type":"app","iam":null}`,
	} {
		plugin, err = Read(strings.NewReader(input))
		require.NoError(t, err)
		require.Nil(t, plugin.IAM)
	}
	plugin, err = Read(strings.NewReader(`{"id":"example-app","type":"app","iam":{}}`))
	require.NoError(t, err)
	require.NotNil(t, plugin.IAM)
	require.Empty(t, plugin.IAM.Permissions)
}

func TestReadInvalid(t *testing.T) {
	for _, input := range []string{
		``, `{`, `null`, `[]`, `{}`, `{"id":"example"}`, `{"type":"app"}`,
		`{"id":"example","type":"unknown"}`, `{"id":123,"type":"app"}`,
		`{"id":"example","type":"app","backend":"true"}`,
		`{"id":"example","type":"app","routes":[{"headers":false}]}`,
		`{"id":"example","type":"app","iam":[]}`,
		`{"id":"example","type":"app","iam":{"permissions":{}}}`,
		`{"id":"example","type":"app","iam":{"permissions":[{"action":123}]}}`,
		`{"id":"example","type":"app","iam":{"permissions":[{"scope":false}]}}`,
		`{"id":"example","type":"app"} {}`,
		`{"id":"example","id":"other","type":"app"}`,
	} {
		t.Run(input, func(t *testing.T) {
			plugin, err := Read(strings.NewReader(input))
			require.Error(t, err)
			require.Nil(t, plugin)
		})
	}
}

func TestReadFile(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "plugin.json")
	_, err := ReadFile(filename)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.NoError(t, os.WriteFile(filename, []byte(`{"id":"example","type":"app"}`), 0600))
	plugin, err := ReadFile(filename)
	require.NoError(t, err)
	require.Equal(t, "example", plugin.ID)
	require.NoError(t, os.WriteFile(filename, []byte(`{`), 0600))
	plugin, err = ReadFile(filename)
	require.Nil(t, plugin)
	require.ErrorContains(t, err, filename)
}

type failedReader struct{ err error }

func (r failedReader) Read([]byte) (int, error) { return 0, r.err }

func TestReadError(t *testing.T) {
	errRead := errors.New("read failed")
	_, err := Read(io.MultiReader(strings.NewReader(`{"id":`), failedReader{errRead}))
	require.ErrorIs(t, err, errRead)
}
