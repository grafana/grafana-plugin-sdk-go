package devserver

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

// apiFixture is a dev server with the test app's manifest, saved resources in a temporary
// directory, and fake handlers.
type apiFixture struct {
	hs          *httptest.Server
	dir         string
	diagnostics *fakeDiagnostics
	data        *fakeData
	route       *fakeRoute
	conversion  *fakeConversion
}

const (
	settingsPath = "/apis/testapp-app/v1/namespaces/default/app"
	widgetsPath  = "/apis/testapp-app/v1/namespaces/default/widgets"
	dsPath       = "/apis/testapp-app.datasource.grafana.app/v0alpha1/namespaces/default/datasources"
	extPath      = "/apis/testapp.ext.grafana.app/v1alpha1"
)

func newAPIFixture(t *testing.T) *apiFixture {
	t.Helper()
	f := &apiFixture{
		dir:         t.TempDir(),
		diagnostics: &fakeDiagnostics{calls: make(chan types.AuthInfo, 1)},
		data:        &fakeData{requests: make(chan *pluginproto.QueryChunkedDataRequest, 1)},
		route:       &fakeRoute{requests: make(chan *pluginproto.CallRouteRequest, 1)},
		conversion:  &fakeConversion{requests: make(chan *pluginproto.ConvertObjectsRequest, 1)},
	}
	writeFiles(t, f.dir, map[string]string{
		"testapp-app/namespaces/default/app/instance.json":                           `{"apiVersion":"testapp-app/v1","kind":"Settings","spec":{"endpoint":"https://example.com"}}`,
		"testapp-app/namespaces/default/app/instance~invalid.json":                   `{"apiVersion":"testapp-app/v1","kind":"Settings","metadata":{"name":"instance","resourceVersion":"7"},"spec":{"endpoint":"https://example.com","retries":-1}}`,
		"testapp-app/namespaces/default/widgets/w1.json":                             `{"apiVersion":"testapp-app/v1","kind":"Widget","metadata":{"resourceVersion":"3"},"spec":{"title":"one","size":"small"}}`,
		"testapp-app/namespaces/default/widgets/w2.json":                             `{"apiVersion":"testapp-app/v1alpha1","kind":"Widget","metadata":{"resourceVersion":"4"},"spec":{"title":"two","size":42}}`,
		"testapp-app/namespaces/default/widgets/w1~big.json":                         `{"apiVersion":"testapp-app/v1","kind":"Widget","spec":{"title":"big one"}}`,
		"testapp-app/namespaces/other/widgets/w9.json":                               `{"apiVersion":"testapp-app/v1","kind":"Widget"}`,
		"testapp-app.datasource.grafana.app/namespaces/default/datasources/ds1.json": `{"apiVersion":"testapp-app.datasource.grafana.app/v0alpha1","kind":"DataSource","spec":{"jsonData":{}}}`,
	})
	addr := startPluginWith(t, plugin.Handlers{QueryChunkedData: f.data, CallRoute: f.route, Conversion: f.conversion}, f.diagnostics)
	f.hs = newTestServerWith(t, addr, WithManifestFile(testAppManifest), WithResourcesDir(f.dir))
	return f
}

// do sends a request to the dev server's /apis and returns the status code and body.
func (f *apiFixture) do(t *testing.T, method, path, body string) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, f.hs.URL+path, strings.NewReader(body))
	require.NoError(t, err)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Test", "yes")
	req.Header.Set("Cookie", "session=browser")
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close() //nolint:errcheck
	out, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return res.StatusCode, res.Header, out
}

func TestAPIsHealth(t *testing.T) {
	f := newAPIFixture(t)

	code, _, body := f.do(t, http.MethodGet, settingsPath+"/instance/health", "")
	require.Equal(t, http.StatusOK, code, string(body))
	var result healthCheckResult
	require.NoError(t, json.Unmarshal(body, &result))
	require.Equal(t, "HealthCheckResult", result.Kind)
	require.Equal(t, "testapp-app/v1", result.APIVersion)
	require.Equal(t, "OK", result.Status)
	require.JSONEq(t, `{"checked":true}`, string(result.Details))
	require.True(t, strings.HasPrefix(result.Message, `ok in default: testapp-app/v1 Settings instance rv "dev-`), result.Message)
	require.Contains(t, result.Message, `"metadata":{"name":"instance","namespace":"default","resourceVersion":"dev-`,
		"the object gets the name, namespace and revision its file leaves to its path")
	info := <-f.diagnostics.calls
	require.Equal(t, "admin", info.GetUsername(), "/apis sends the default token")

	t.Run("variant", func(t *testing.T) {
		code, _, body := f.do(t, http.MethodGet, settingsPath+"/instance~invalid/health", "")
		require.Equal(t, http.StatusOK, code, string(body))
		require.NoError(t, json.Unmarshal(body, &result))
		require.True(t, strings.HasPrefix(result.Message, `ok in default: testapp-app/v1 Settings instance rv "7"`), "the plugin sees the name without the variant: %s", result.Message)
		<-f.diagnostics.calls
	})

	t.Run("data source", func(t *testing.T) {
		code, _, body := f.do(t, http.MethodGet, dsPath+"/ds1/health", "")
		require.Equal(t, http.StatusOK, code, string(body))
		require.NoError(t, json.Unmarshal(body, &result))
		require.Equal(t, "testapp-app.datasource.grafana.app/v0alpha1", result.APIVersion)
		<-f.diagnostics.calls
	})

	t.Run("token file", func(t *testing.T) {
		requests := t.TempDir()
		writeFiles(t, requests, map[string]string{"token/default.json": //nolint:gosec // synthetic claims, not credentials
		`{"sub":"access-policy:grafana","namespace":"default","act":{"sub":"user:5","identifier":"5","type":"user","username":"${{ .Env.WHO }}"}}`})
		s, err := New(strings.TrimPrefix(f.hs.URL, "http://"), WithRequestsDir(requests))
		require.NoError(t, err)
		t.Cleanup(func() { _ = s.Close() })
		s.renderer = renderer{environ: func() []string { return []string{"WHO=carol"} }}
		token, err := s.defaultAccessToken()
		require.NoError(t, err)
		require.NotEmpty(t, token)
		s.renderer = renderer{environ: func() []string { return nil }}
		_, err = s.defaultAccessToken()
		require.Error(t, err, "a missing variable fails the token")
	})
}

func TestAPIsQuery(t *testing.T) {
	f := newAPIFixture(t)
	before := time.Now()
	code, _, body := f.do(t, http.MethodPost, dsPath+"/ds1/query", `{
		"from": "now-1h", "to": "now",
		"queries": [
			{"refId": "A", "queryType": "wave", "maxDataPoints": 100, "intervalMs": 1000, "rows": 3},
			{"refId": "B", "timeRange": {"from": "1700000000000", "to": 1700000060000}}
		]
	}`)
	require.Equal(t, http.StatusOK, code, string(body))

	req := <-f.data.requests
	require.Equal(t, pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_JSON, req.GetFormat())
	require.Equal(t, "ds1", req.GetResource().GetName())
	require.Equal(t, "datasources", req.GetResource().GetResource())
	require.Equal(t, "DataSource", req.GetResource().GetKind())
	require.Equal(t, []string{"yes"}, req.GetHeaders()["X-Test"].GetValues())
	require.NotContains(t, req.GetHeaders(), "Cookie", "the browser's cookies stay out")
	require.Len(t, req.GetQueries(), 2)
	a := req.GetQueries()[0]
	require.Equal(t, "wave", a.GetQueryType())
	require.EqualValues(t, 100, a.GetMaxDataPoints())
	require.EqualValues(t, 1000, a.GetIntervalMs())
	require.JSONEq(t, `{"refId":"A","queryType":"wave","maxDataPoints":100,"intervalMs":1000,"rows":3}`, string(a.GetJson()), "the whole query is the model")
	require.InDelta(t, before.Add(-time.Hour).UnixMilli(), a.GetTimeRange().GetFromEpochMs(), 5000)
	b := req.GetQueries()[1]
	require.EqualValues(t, 1700000000000, b.GetTimeRange().GetFromEpochMs())
	require.EqualValues(t, 1700000060000, b.GetTimeRange().GetToEpochMs())

	var result struct {
		Kind       string `json:"kind"`
		APIVersion string `json:"apiVersion"`
		Results    map[string]struct {
			Status int `json:"status"`
			Frames []struct {
				Data struct {
					Values [][]float64 `json:"values"`
				} `json:"data"`
			} `json:"frames"`
			Error       string `json:"error"`
			ErrorSource string `json:"errorSource"`
		} `json:"results"`
	}
	require.NoError(t, json.Unmarshal(body, &result), string(body))
	require.Equal(t, "QueryDataResponse", result.Kind)
	require.Equal(t, "testapp-app.datasource.grafana.app/v0alpha1", result.APIVersion)
	require.Len(t, result.Results["A"].Frames, 1)
	require.Equal(t, [][]float64{{1, 2}}, result.Results["A"].Frames[0].Data.Values, "the chunks are joined")
	require.Empty(t, result.Results["A"].Error)
	require.Equal(t, 500, result.Results["B"].Status)
	require.Equal(t, "boom", result.Results["B"].Error)
	require.Equal(t, "plugin", result.Results["B"].ErrorSource)

	t.Run("bad bodies", func(t *testing.T) {
		for _, body := range []string{
			`{}`,
			`{"queries": []}`,
			`{"queries": [1]}`,
			`{"querys": [{}]}`,
			`{"from": "yesterday", "queries": [{}]}`,
			`not json`,
		} {
			code, _, out := f.do(t, http.MethodPost, dsPath+"/ds1/query", body)
			require.Equal(t, http.StatusBadRequest, code, body)
			require.Contains(t, string(out), `"kind":"Status"`)
		}
		require.Empty(t, f.data.requests)
	})
}

func TestQueryCall(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	req, err := queryCall(incoming{body: []byte(`{"queries": [{}, {"refId": "x", "timeRange": {"from": "now-7d", "to": "now+1w"}}]}`)}, now)
	require.NoError(t, err)
	first := req.GetQueries()[0]
	require.Equal(t, "A", first.GetRefId(), "a query without a refId gets one")
	require.Equal(t, now.Add(-6*time.Hour).UnixMilli(), first.GetTimeRange().GetFromEpochMs(), "Grafana's default range is the last 6 hours")
	require.Equal(t, now.UnixMilli(), first.GetTimeRange().GetToEpochMs())
	second := req.GetQueries()[1]
	require.Equal(t, now.Add(-7*24*time.Hour).UnixMilli(), second.GetTimeRange().GetFromEpochMs())
	require.Equal(t, now.Add(7*24*time.Hour).UnixMilli(), second.GetTimeRange().GetToEpochMs())

	for _, value := range []string{`"now-30s"`, `"now-5m"`, `"now-2h"`, `"2026-01-02T03:04:05Z"`, `1700000000000`, `"1700000000000"`} {
		_, err := parseTime(jsontext.Value(value), now)
		require.NoError(t, err, value)
	}
	for _, value := range []string{`"now-5y"`, `"now-"`, `"tomorrow"`, `true`} {
		_, err := parseTime(jsontext.Value(value), now)
		require.Error(t, err, value)
	}
}

func TestAPIsRoutes(t *testing.T) {
	f := newAPIFixture(t)

	t.Run("on a widget", func(t *testing.T) {
		code, header, body := f.do(t, http.MethodGet, widgetsPath+"/w1/describe?verbose=true", "")
		require.Equal(t, 201, code)
		require.Equal(t, "text/plain", header.Get("Content-Type"))
		require.Equal(t, "admin "+widgetsPath+"/w1/describe?verbose=true\xff\xfe", string(body), "the chunks are streamed through")
		req := <-f.route.requests
		require.Equal(t, "testapp-app", req.GetGroup())
		require.Equal(t, "v1", req.GetVersion())
		require.Equal(t, "default", req.GetNamespace())
		require.Equal(t, "describe", req.GetPath())
		require.Equal(t, "w1", req.GetResource().GetName())
		require.Equal(t, "3", req.GetResource().GetRv())
		require.Equal(t, "widgets", req.GetResource().GetResource())
		require.Contains(t, string(req.GetResource().GetRaw()), `"title":"one"`)
	})

	t.Run("on a variant", func(t *testing.T) {
		code, _, body := f.do(t, http.MethodGet, widgetsPath+"/w1~big/describe", "")
		require.Equal(t, 201, code)
		require.Equal(t, "admin "+widgetsPath+"/w1/describe\xff\xfe", string(body), "the plugin sees the name without the variant")
		req := <-f.route.requests
		require.Equal(t, "w1", req.GetResource().GetName())
		require.Contains(t, string(req.GetResource().GetRaw()), `"title":"big one"`)
	})

	t.Run("on an object saved at another version", func(t *testing.T) {
		code, _, _ := f.do(t, http.MethodGet, widgetsPath+"/w2/describe", "")
		require.Equal(t, 201, code)
		require.Empty(t, f.conversion.requests)
		req := <-f.route.requests
		require.Contains(t, string(req.GetResource().GetRaw()), `"apiVersion":"testapp-app/v1"`)
		require.Equal(t, "v1", req.GetResource().GetVersion())
	})

	t.Run("on the settings, with a path", func(t *testing.T) {
		code, _, _ := f.do(t, http.MethodGet, settingsPath+"/instance/resources/test/a/b", "")
		require.Equal(t, 201, code)
		req := <-f.route.requests
		require.Equal(t, "resources/test/{path:*}", req.GetPath())
		require.Equal(t, settingsPath+"/instance/resources/test/a/b", req.GetUrl())
		require.Equal(t, "app", req.GetResource().GetResource())
	})

	t.Run("on the settings, with decrypted secure values", func(t *testing.T) {
		writeFiles(t, f.dir, map[string]string{"testapp-app/namespaces/default/app/instance~secret.json": `{"apiVersion":"testapp-app/v1","kind":"Settings","spec":{"endpoint":"https://example.com"},` +
			`"secure":{"apiToken":{"name":"token-1","__decrypted":"${{ env ` + "`DEVSERVER_TEST_UNSET` `from-default`" + ` }}"},"other":{"name":"other-1"}}}`})
		code, _, _ := f.do(t, http.MethodGet, settingsPath+"/instance~secret/resources/test", "")
		require.Equal(t, 201, code)
		req := <-f.route.requests
		require.Equal(t, map[string]string{"apiToken": "from-default"}, req.GetResource().GetDecryptedSecureValues())
		require.Contains(t, string(req.GetResource().GetRaw()), `"secure":{"apiToken":{"name":"token-1"},"other":{"name":"other-1"}}`, "the stored object has no decrypted values")

		code, _, body := f.do(t, http.MethodGet, settingsPath+"/instance~secret", "")
		require.Equal(t, http.StatusOK, code, string(body))
		require.NotContains(t, string(body), "__decrypted")
		require.NotContains(t, string(body), "from-default")

		writeFiles(t, f.dir, map[string]string{"testapp-app/namespaces/default/app/instance~unset.json": `{"apiVersion":"testapp-app/v1","kind":"Settings",` +
			`"secure":{"apiToken":{"name":"token-1","__decrypted":"${{ .Env.DEVSERVER_TEST_UNSET }}"}}}`})
		code, _, body = f.do(t, http.MethodGet, settingsPath+"/instance~unset/resources/test", "")
		require.Equal(t, http.StatusBadRequest, code, string(body))
		require.Contains(t, string(body), "secure.apiToken.__decrypted")
	})

	t.Run("below a data source's resources, undeclared", func(t *testing.T) {
		code, _, _ := f.do(t, http.MethodGet, dsPath+"/ds1/resources/tables?q=x", "")
		require.Equal(t, 201, code)
		req := <-f.route.requests
		require.Equal(t, "resources/tables", req.GetPath())
		require.Equal(t, dsPath+"/ds1/resources/tables?q=x", req.GetUrl())
		require.Equal(t, "ds1", req.GetResource().GetName())
	})

	t.Run("on the version", func(t *testing.T) {
		code, _, _ := f.do(t, http.MethodGet, extPath+"/namespaces/default/hello?name=bob", "")
		require.Equal(t, 201, code)
		req := <-f.route.requests
		require.Equal(t, "testapp.ext.grafana.app", req.GetGroup())
		require.Equal(t, "hello", req.GetPath())
		require.Equal(t, extPath+"/namespaces/default/hello?name=bob", req.GetUrl())
		require.False(t, req.HasResource())
	})

	t.Run("trailing slash on a route", func(t *testing.T) {
		code, _, _ := f.do(t, http.MethodGet, extPath+"/namespaces/default/hello/", "")
		require.Equal(t, http.StatusNotFound, code, "only hello without a slash is declared")

		path := settingsPath + "/instance/resources/test/a/?q=x"
		code, _, _ = f.do(t, http.MethodGet, path, "")
		require.Equal(t, http.StatusCreated, code)
		req := <-f.route.requests
		require.Equal(t, "resources/test/{path:*}", req.GetPath())
		require.Equal(t, path, req.GetUrl())
	})

	t.Run("cluster-scoped, with a body", func(t *testing.T) {
		code, _, _ := f.do(t, http.MethodPost, extPath+"/echo", `{"message":"hi"}`)
		require.Equal(t, 201, code)
		req := <-f.route.requests
		require.Empty(t, req.GetNamespace())
		require.Equal(t, "POST", req.GetMethod())
		require.Equal(t, `{"message":"hi"}`, string(req.GetBody()))
	})

	t.Run("a rewrite version", func(t *testing.T) {
		code, _, _ := f.do(t, http.MethodGet, "/apis/testapp.ext.grafana.app/v0alpha1/namespaces/default/hello", "")
		require.Equal(t, 201, code)
		req := <-f.route.requests
		require.Equal(t, "v1alpha1", req.GetVersion(), "a rewrite version calls its target")
		require.Equal(t, extPath+"/namespaces/default/hello", req.GetUrl())
	})
}

func TestSavedKindMismatch(t *testing.T) {
	f := newAPIFixture(t)
	writeFiles(t, f.dir, map[string]string{
		"testapp-app/namespaces/default/widgets/w1.json": `{"apiVersion":"testapp-app/v1","kind":"Settings"}`,
	})
	for _, path := range []string{widgetsPath + "/w1", widgetsPath, "/apis/testapp-app/v1alpha1/namespaces/default/widgets/w1"} {
		code, _, body := f.do(t, http.MethodGet, path, "")
		require.Equal(t, http.StatusInternalServerError, code, path)
		require.Contains(t, string(body), "w1.json")
		require.Contains(t, string(body), "expected kind")
	}
	require.Empty(t, f.conversion.requests, "reject the wrong kind before conversion")
}

func TestAPIsDiscovery(t *testing.T) {
	f := newAPIFixture(t)
	const root = "/apis/testapp-app/v1"
	code, _, body := f.do(t, http.MethodGet, root+"/", "")
	require.Equal(t, http.StatusOK, code, string(body))
	var doc struct {
		Kind         string `json:"kind"`
		APIVersion   string `json:"apiVersion"`
		GroupVersion string `json:"groupVersion"`
		Resources    []struct {
			Name         string   `json:"name"`
			SingularName string   `json:"singularName"`
			Namespaced   bool     `json:"namespaced"`
			Kind         string   `json:"kind"`
			Verbs        []string `json:"verbs"`
		} `json:"resources"`
	}
	require.NoError(t, json.Unmarshal(body, &doc))
	require.Equal(t, "APIResourceList", doc.Kind)
	require.Equal(t, "v1", doc.APIVersion)
	require.Equal(t, "testapp-app/v1", doc.GroupVersion)
	var names []string
	for _, r := range doc.Resources {
		names = append(names, r.Name)
	}
	require.Equal(t, []string{"app", "widgetlayouts", "widgetpresets", "widgets", "widgets/status"}, names)
	require.False(t, doc.Resources[2].Namespaced)
	widget := doc.Resources[3]
	require.True(t, widget.Namespaced)
	require.Equal(t, "Widget", widget.Kind)
	require.Equal(t, "widget", widget.SingularName)
	require.Equal(t, []string{"create", "delete", "deletecollection", "get", "list", "patch", "update", "watch"}, widget.Verbs)
	require.Equal(t, []string{"get", "patch", "update"}, doc.Resources[4].Verbs)

	code, _, withoutSlash := f.do(t, http.MethodGet, root, "")
	require.Equal(t, http.StatusOK, code)
	require.JSONEq(t, string(body), string(withoutSlash))
	events := postStream(t, f.hs.URL+"/api/http", `{"request":{"path":"`+root+`/"}}`)
	require.Len(t, events, 2)
	require.Equal(t, "discovery", events[0].Call.Call)
	require.JSONEq(t, string(body), string(events[1].Result.Response))

	code, _, body = f.do(t, http.MethodGet, extPath, "")
	require.Equal(t, http.StatusOK, code)
	require.JSONEq(t, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"testapp.ext.grafana.app/v1alpha1","resources":[]}`, string(body))
	require.Empty(t, f.route.requests)
}

func TestAPIsReadSaved(t *testing.T) {
	f := newAPIFixture(t)

	code, _, body := f.do(t, http.MethodGet, widgetsPath+"/w1", "")
	require.Equal(t, http.StatusOK, code, string(body))
	require.JSONEq(t, `{"apiVersion":"testapp-app/v1","kind":"Widget","metadata":{"name":"w1","namespace":"default","resourceVersion":"3"},"spec":{"title":"one","size":"small"}}`, string(body))

	code, _, body = f.do(t, http.MethodGet, "/apis/testapp-app/v1alpha1/namespaces/default/widgets/w1", "")
	require.Equal(t, http.StatusOK, code, string(body))
	require.Contains(t, string(body), `"apiVersion":"testapp-app/v1alpha1"`, "converted to the version in the path")
	require.Empty(t, f.conversion.requests)
	require.Contains(t, string(body), `"size":5`)

	code, _, body = f.do(t, http.MethodGet, widgetsPath, "")
	require.Equal(t, http.StatusOK, code, string(body))
	var list struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
		Items      []struct {
			APIVersion string `json:"apiVersion"`
			Metadata   struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal(body, &list))
	require.Equal(t, "testapp-app/v1", list.APIVersion)
	require.Equal(t, "WidgetList", list.Kind)
	require.Len(t, list.Items, 2, "variants and other namespaces are left out")
	require.Equal(t, "w1", list.Items[0].Metadata.Name)
	require.Equal(t, "w2", list.Items[1].Metadata.Name)
	require.Equal(t, "testapp-app/v1", list.Items[1].APIVersion)
	require.Empty(t, f.conversion.requests)
	require.Contains(t, string(body), `"size":"medium"`)

	code, _, body = f.do(t, http.MethodGet, "/apis/testapp-app/v1/namespaces/empty/widgets", "")
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, string(body), `"items":[]`)
}

func TestAPIsReadStatus(t *testing.T) {
	f := newAPIFixture(t)
	writeFiles(t, f.dir, map[string]string{
		"testapp-app/namespaces/default/widgets/w1~ready.json": `{"apiVersion":"testapp-app/v1","kind":"Widget","spec":{"title":"ready"},"status":{"observedGeneration":3}}`,
	})
	for _, name := range []string{"w1", "w1~ready", "w2"} {
		path := widgetsPath + "/" + name
		code, _, object := f.do(t, http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, code)
		code, _, status := f.do(t, http.MethodGet, path+"/status", "")
		require.Equal(t, http.StatusOK, code, string(status))
		require.JSONEq(t, string(object), string(status))
	}
	require.Empty(t, f.route.requests)
}

func TestAPIsErrors(t *testing.T) {
	f := newAPIFixture(t)
	for _, tc := range []struct {
		method, path string
		code         int
		message      string
	}{
		{"GET", "/apis/unknown.grafana.app/v1/things", 404, "API group unknown.grafana.app"},
		{"GET", "/apis/testapp-app/v9/namespaces/default/widgets", 404, "testapp-app/v9"},
		{"POST", "/apis/testapp-app/v1/", 405, "use GET"},
		{"GET", "/apis/testapp-app", 400, "/apis/{group}/{version}"},
		{"GET", settingsPath + "/instance/status", 404, "no such route"},
		{"GET", "/apis/testapp-app/v1/namespaces/default/widgets/w1/nope", 404, "no such route"},
		{"GET", "/apis/testapp-app/v1/namespaces/default/widgets/w1/health", 404, "no such route"},
		{"GET", "/apis/testapp-app/v1/namespaces/default/nothing", 404, "no such route"},
		{"GET", "/apis/testapp-app/v1/namespaces/default/widgets/missing", 404, "testapp-app/namespaces/default/widgets/missing.json"},
		{"GET", "/apis/testapp-app/v1/namespaces/default/widgets/missing/describe", 404, "no saved object"},
		{"GET", "/apis/testapp-app/v1/namespaces/default/app/instance/proxy/something", 501, "Grafana's proxy"},
		{"POST", "/apis/testapp-app/v1/namespaces/default/widgets", 405, "does not store objects"},
		{"PUT", "/apis/testapp-app/v1/namespaces/default/widgets/w1", 405, "does not store objects"},
		{"DELETE", "/apis/testapp-app/v1/namespaces/default/widgets/w1", 405, "does not store objects"},
		{"POST", dsPath + "/ds1/health", 405, "use GET"},
		{"GET", dsPath + "/ds1/query", 405, "use POST"},
		{"GET", "/apis/testapp-app/v1/namespaces/default/widgets/w1/..%2F..%2Fx", 404, ""},
	} {
		code, _, body := f.do(t, tc.method, tc.path, "")
		require.Equal(t, tc.code, code, "%s %s: %s", tc.method, tc.path, body)
		var st kubeStatus
		require.NoError(t, json.Unmarshal(body, &st), string(body))
		require.Equal(t, "Status", st.Kind)
		require.Equal(t, "Failure", st.Status)
		require.Equal(t, tc.code, st.Code)
		require.Contains(t, st.Message, tc.message, "%s %s", tc.method, tc.path)
	}
	require.Empty(t, f.route.requests)

	t.Run("without a manifest", func(t *testing.T) {
		hs := newTestServerWith(t, "localhost:1", WithResourcesDir(f.dir))
		res, err := http.Get(hs.URL + widgetsPath) //nolint:noctx
		require.NoError(t, err)
		_ = res.Body.Close()
		require.Equal(t, http.StatusInternalServerError, res.StatusCode)
	})
}

func TestHTTPEvents(t *testing.T) {
	f := newAPIFixture(t)

	t.Run("route", func(t *testing.T) {
		events := postStream(t, f.hs.URL+"/api/http", `{
			"request": {"method": "post", "path": "`+extPath+`/echo", "headers": {"Accept": ["application/json"]}, "body": {"message": "hi"}},
			"accessToken": {"sub": "access-policy:grafana", "namespace": "default", "act": {"sub": "user:1", "identifier": "1", "type": "user", "username": "alice"}}
		}`)
		req := <-f.route.requests
		require.Equal(t, "POST", req.GetMethod())
		require.Equal(t, `{"message":"hi"}`, string(req.GetBody()))
		require.Equal(t, []string{"application/json"}, req.GetHeaders()["Content-Type"].GetValues(), "a JSON body is sent as JSON")
		require.Equal(t, []string{"application/json"}, req.GetHeaders()["Accept"].GetValues())

		require.Len(t, events, 4)
		call := events[0].Call
		require.Equal(t, "route", call.Call)
		require.Equal(t, "testapp.ext.grafana.app", call.Group)
		require.Equal(t, "v1alpha1", call.Version)
		require.Equal(t, "/echo", call.Route)
		var first, second routeChunk
		require.NoError(t, unmarshalChunk(events[1], &first))
		require.Equal(t, int32(201), first.Code)
		require.Equal(t, "alice "+extPath+"/echo", first.Body)
		require.NoError(t, unmarshalChunk(events[2], &second))
		require.Equal(t, []byte{0xff, 0xfe}, second.BodyBase64)
		result := events[3].Result
		require.Equal(t, "OK", result.Code)
		require.Equal(t, 2, result.Chunks)
		require.NotEmpty(t, result.AccessToken)
	})

	t.Run("health of a variant", func(t *testing.T) {
		events := postStream(t, f.hs.URL+"/api/http", `{"request": {"path": "`+settingsPath+`/instance~invalid/health"}}`)
		require.Nil(t, <-f.diagnostics.calls, "no token: no identity")
		require.Len(t, events, 2)
		call := events[0].Call
		require.Equal(t, "health", call.Call)
		require.Equal(t, "Settings", call.Kind)
		require.Equal(t, []savedRef{{File: "testapp-app/namespaces/default/app/instance~invalid.json", Name: "instance", Variant: "invalid", ResourceVersion: "7"}}, call.Objects)
		result := events[1].Result
		require.Equal(t, "OK", result.Code)
		require.Contains(t, string(result.Response), "HEALTH_STATUS_OK")
		require.JSONEq(t, `{"checked":true}`, string(result.Details))
	})

	t.Run("query", func(t *testing.T) {
		events := postStream(t, f.hs.URL+"/api/http", `{"request": {"method": "POST", "path": "`+dsPath+`/ds1/query", "body": {"queries": [{"refId": "B"}]}}}`)
		<-f.data.requests
		require.Equal(t, "query", events[0].Call.Call)
		require.Len(t, events, 5)
		var failed queryChunk
		require.NoError(t, unmarshalChunk(events[3], &failed))
		require.Equal(t, queryChunk{RefID: "B", Status: 500, Error: "boom", ErrorSource: "plugin"}, failed)
		require.Equal(t, 3, events[4].Result.Chunks)
	})

	t.Run("list, converted", func(t *testing.T) {
		events := postStream(t, f.hs.URL+"/api/http", `{"request": {"path": "`+widgetsPath+`"}}`)
		require.Empty(t, f.conversion.requests)
		call := events[0].Call
		require.Equal(t, "list", call.Call)
		require.Len(t, call.Objects, 2)
		require.Equal(t, "v1alpha1", call.Objects[1].ConvertedFrom)
		require.Contains(t, string(events[1].Result.Response), `"kind":"WidgetList"`)
	})

	t.Run("not implemented by the plugin", func(t *testing.T) {
		hs := newTestServerWith(t, startPlugin(t, &fakeDiagnostics{}), WithManifestFile(testAppManifest), WithResourcesDir(f.dir))
		events := postStream(t, hs.URL+"/api/http", `{"request": {"method": "POST", "path": "`+dsPath+`/ds1/query", "body": {"queries": [{}]}}}`)
		require.Len(t, events, 2)
		require.Equal(t, "Unimplemented", events[1].Result.Code)
	})

	t.Run("unresolved", func(t *testing.T) {
		res, err := http.Post(f.hs.URL+"/api/http", "application/json", strings.NewReader(`{"request": {"path": "`+widgetsPath+`/missing"}}`)) //nolint:noctx
		require.NoError(t, err)
		defer res.Body.Close() //nolint:errcheck
		require.Equal(t, http.StatusNotFound, res.StatusCode)
		var out struct {
			Error  string     `json:"error"`
			Status kubeStatus `json:"status"`
		}
		require.NoError(t, json.UnmarshalRead(res.Body, &out))
		require.Contains(t, out.Error, "no saved object")
		require.Equal(t, "NotFound", out.Status.Reason)
	})

	t.Run("an edited resource", func(t *testing.T) {
		events := postStream(t, f.hs.URL+"/api/http", `{"request": {"path": "`+settingsPath+`/instance~new/health",
			"resource": {"apiVersion": "testapp-app/v1", "kind": "Settings", "spec": {"endpoint": "https://edited.example.com"}}}}`)
		require.Nil(t, <-f.diagnostics.calls)
		call := events[0].Call
		require.Equal(t, "testapp-app/namespaces/default/app/instance~new.json (edited)", call.Objects[0].File, "an edited object needs no saved file")
		require.Equal(t, "new", call.Objects[0].Variant)
		require.Contains(t, string(events[1].Result.Response), `\"spec\":{\"endpoint\":\"https://edited.example.com\"}`)

		for _, body := range []string{
			`{"request": {"path": "` + settingsPath + `/instance/health", "resource": {"apiVersion": "testapp-app/v1", "kind": "Widget"}}}`,
			`{"request": {"path": "` + settingsPath + `/instance/health", "resource": [1]}}`,
			`{"request": {"path": "` + settingsPath + `/instance/health", "resource": {"apiVersion": "other/v1", "kind": "Settings"}}}`,
			`{"request": {"path": "` + widgetsPath + `", "resource": {"apiVersion": "testapp-app/v1", "kind": "Widget"}}}`,
			`{"request": {"path": "` + extPath + `/namespaces/default/hello", "resource": {"apiVersion": "testapp-app/v1", "kind": "Widget"}}}`,
		} {
			res, err := http.Post(f.hs.URL+"/api/http", "application/json", strings.NewReader(body)) //nolint:noctx
			require.NoError(t, err)
			_ = res.Body.Close()
			require.Equal(t, http.StatusBadRequest, res.StatusCode, body)
		}
	})

	t.Run("bad requests", func(t *testing.T) {
		for _, body := range []string{`{}`, `{"request": {"path": "/apis/g/v1", "parent": {}}}`, `{"request": [1]}`} {
			code, _ := post(t, f.hs.URL+"/api/http", body)
			require.Equal(t, http.StatusBadRequest, code, body)
		}
	})
}

func TestSavedRevisionIncludesDecryptedTemplate(t *testing.T) {
	read := func(value string) savedObject {
		t.Helper()
		raw := `{"apiVersion":"testapp-app/v1","kind":"Settings","secure":{"token":{"name":"token","__decrypted":"` + value + `"}}}`
		obj, err := editedObject("testapp-app", "default", "app", "instance", []byte(raw))
		require.NoError(t, err)
		require.NotContains(t, string(obj.raw), "__decrypted")
		require.NotContains(t, string(obj.raw), value)
		return obj
	}
	first := read("${{ .Env.FIRST }}")
	require.Equal(t, first.RV, read("${{ .Env.FIRST }}").RV)
	require.NotEqual(t, first.RV, read("${{ .Env.SECOND }}").RV)
}

func TestSavedResources(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"g.grafana.app/namespaces/default/things/a.json":      `{"apiVersion":"g.grafana.app/v1","kind":"Thing","metadata":{"resourceVersion":"5"}}`,
		"g.grafana.app/namespaces/default/things/a~v2.json":   `{"apiVersion":"g.grafana.app/v1","kind":"Thing"}`,
		"g.grafana.app/clusters/c.json":                       `{"apiVersion":"g.grafana.app/v1","kind":"Cluster"}`,
		"g.grafana.app/namespaces/default/things/wrong.json":  `{"apiVersion":"other.grafana.app/v1","kind":"Thing"}`,
		"g.grafana.app/namespaces/default/things/named.json":  `{"apiVersion":"g.grafana.app/v1","kind":"Thing","metadata":{"name":"other"}}`,
		"g.grafana.app/namespaces/default/things/ns.json":     `{"apiVersion":"g.grafana.app/v1","kind":"Thing","metadata":{"namespace":"other"}}`,
		"g.grafana.app/namespaces/default/things/nokind.json": `{"apiVersion":"g.grafana.app/v1"}`,
		"g.grafana.app/namespaces/default/things/array.json":  `[1]`,
		"g.grafana.app/namespaces/default/things/broken.json": `{`,
		"g.grafana.app/namespaces/default/things/~x.json":     `{"apiVersion":"g.grafana.app/v1","kind":"Thing"}`,
		"g.grafana.app/stray.json":                            `{}`,
		"g.grafana.app/namespaces/default/things/notes.txt":   `ignored`,
	})
	resp, err := readSavedResources(dir)
	require.NoError(t, err)
	require.True(t, resp.Exists)
	byFile := map[string]savedObject{}
	for _, o := range resp.Resources {
		byFile[o.File] = o
	}
	require.Len(t, byFile, 11)

	a := byFile["g.grafana.app/namespaces/default/things/a.json"]
	require.Empty(t, a.Error)
	require.Equal(t, savedObject{File: a.File, Group: "g.grafana.app", Namespace: "default", Resource: "things", Name: "a", APIVersion: "g.grafana.app/v1", Kind: "Thing", RV: "5", Content: a.Content, raw: a.raw}, a)
	require.JSONEq(t, `{"apiVersion":"g.grafana.app/v1","kind":"Thing","metadata":{"name":"a","namespace":"default","resourceVersion":"5"}}`, string(a.raw))
	require.JSONEq(t, `{"apiVersion":"g.grafana.app/v1","kind":"Thing","metadata":{"resourceVersion":"5"}}`, string(a.Content), "the file as written")
	require.Empty(t, byFile["g.grafana.app/namespaces/default/things/broken.json"].Content)
	variant := byFile["g.grafana.app/namespaces/default/things/a~v2.json"]
	require.Equal(t, "a", variant.Name)
	require.Equal(t, "v2", variant.Variant)
	require.Equal(t, "a~v2", variant.pathName())
	require.Regexp(t, `^dev-[0-9a-f]{12}$`, variant.RV, "without a resourceVersion, a hash of the file")
	cluster := byFile["g.grafana.app/clusters/c.json"]
	require.Empty(t, cluster.Error)
	require.Empty(t, cluster.Namespace)
	require.JSONEq(t, `{"apiVersion":"g.grafana.app/v1","kind":"Cluster","metadata":{"name":"c","resourceVersion":"`+cluster.RV+`"}}`, string(cluster.raw))

	for file, message := range map[string]string{
		"wrong.json":  "not in the folder's group",
		"named.json":  `metadata.name is "other"`,
		"ns.json":     `metadata.namespace is "other"`,
		"nokind.json": "no kind",
		"array.json":  "must be a JSON object",
		"broken.json": "",
		"~x.json":     "no object name",
	} {
		o := byFile["g.grafana.app/namespaces/default/things/"+file]
		require.NotEmpty(t, o.Error, file)
		require.Contains(t, o.Error, message, file)
	}
	require.Contains(t, byFile["g.grafana.app/stray.json"].Error, "not in <group>/namespaces/")

	again, err := readSavedResources(dir)
	require.NoError(t, err)
	i := slices.IndexFunc(again.Resources, func(o savedObject) bool { return o.File == variant.File })
	require.Equal(t, variant.RV, again.Resources[i].RV, "the hash is stable")

	_, err = readSaved(dir, "g.grafana.app", "default", "things", "missing")
	require.ErrorIs(t, err, fs.ErrNotExist)
	_, err = readSaved(dir, "g.grafana.app", "default", "things", "broken")
	require.Error(t, err)
	_, err = readSaved(dir, "..", "default", "things", "a")
	require.Error(t, err)

	t.Run("missing directory", func(t *testing.T) {
		resp, err := readSavedResources(filepath.Join(dir, "nope"))
		require.NoError(t, err)
		require.False(t, resp.Exists)
		require.Empty(t, resp.Resources)
	})
}

func TestResourcesEndpoint(t *testing.T) {
	hs := newTestServerWith(t, "localhost:1", WithManifestFile(testAppManifest), WithResourcesDir(testAppResources))
	resp := get[resourcesResponse](t, hs.URL+"/api/resources")
	require.True(t, resp.Exists)
	requests := map[string][]string{}
	for _, o := range resp.Resources {
		require.Empty(t, o.Error, o.File)
		for _, r := range o.Requests {
			requests[o.File] = append(requests[o.File], r.Method+" "+r.Path)
		}
	}
	require.Equal(t, []string{
		"GET " + settingsPath + "/instance",
		"GET " + settingsPath + "/instance/health",
		"GET " + settingsPath + "/instance/resources/test",
		"GET " + settingsPath + "/instance/resources/test/example",
	}, requests["testapp-app/namespaces/default/app/instance.json"], "proxy routes are left out")
	require.Equal(t, []string{
		"GET " + settingsPath + "/instance~invalid",
		"GET " + settingsPath + "/instance~invalid/health",
		"GET " + settingsPath + "/instance~invalid/resources/test",
		"GET " + settingsPath + "/instance~invalid/resources/test/example",
	}, requests["testapp-app/namespaces/default/app/instance~invalid.json"])
	require.Equal(t, []string{
		"GET " + widgetsPath + "/w1",
		"GET " + widgetsPath + "/w1/describe",
	}, requests["testapp-app/namespaces/default/widgets/w1.json"])
	require.Equal(t, []string{
		"GET /apis/testapp-app/v1alpha1/namespaces/default/widgets/w2",
	}, requests["testapp-app/namespaces/default/widgets/w2.json"], "requests at the version the object is saved at")
	require.Equal(t, []string{
		"GET " + dsPath + "/ds1",
		"GET " + dsPath + "/ds1/health",
		"POST " + dsPath + "/ds1/query",
	}, requests["testapp-app.datasource.grafana.app/namespaces/default/datasources/ds1.json"])
}

func TestConversionDispatch(t *testing.T) {
	fake := &fakeConversion{requests: make(chan *pluginproto.ConvertObjectsRequest, 1)}
	s, err := New(startPluginWith(t, plugin.Handlers{Conversion: fake}, nil), WithManifestFile(testAppManifest))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	manifest, err := s.readManifest()
	require.NoError(t, err)
	api := manifest.groups["testapp-app"]
	object := func(version, size string) savedObject {
		o := savedObject{Name: "w", Group: api.Group, Namespace: "default", Resource: "widgets"}
		require.NoError(t, o.read([]byte(`{"apiVersion":"testapp-app/`+version+`","kind":"Widget","spec":{"title":"example","size":`+size+`}}`)))
		return o
	}
	old := object("v1alpha1", "42")
	same := object("v1", `"large"`)
	other := object("v0", "5")
	batch := []savedObject{other, old, same}
	out, _, err := api.atVersion(t.Context(), batch, "v1", "Widget", "default")
	require.NoError(t, err)
	require.Len(t, fake.requests, 1)
	require.Equal(t, [][]byte{other.raw}, (<-fake.requests).GetObjects())
	require.Contains(t, string(out[0]), `"size":5`)
	require.Contains(t, string(out[1]), `"size":"medium"`)
	require.Equal(t, same.raw, out[2])
	_, _, err = api.atVersion(t.Context(), []savedObject{object("v1alpha1", `"bad"`)}, "v1", "Widget", "default")
	require.Error(t, err)
	require.Empty(t, fake.requests)
	wrong := old
	wrong.Kind = "Other"
	_, _, err = api.atVersion(t.Context(), []savedObject{wrong}, "v1", "Widget", "default")
	require.Error(t, err)
	require.Empty(t, fake.requests)
	copyAPI := api.DeepCopy()
	for i, d := range copyAPI.Kinds {
		d.Hooks.Conversions = nil
		copyAPI.Kinds[i] = d
	}
	api = s.compileGroup(copyAPI)
	out, _, err = api.atVersion(t.Context(), []savedObject{old}, "v1", "Widget", "default")
	require.NoError(t, err)
	require.Contains(t, string(out[0]), `"apiVersion":"testapp-app/v1"`)
	require.Contains(t, string(out[0]), `"size":42`)
	require.Empty(t, fake.requests)
}
