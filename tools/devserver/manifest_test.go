package devserver

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/stretchr/testify/require"
)

func TestManifestCapabilities(t *testing.T) {
	s, err := New("localhost:1", WithManifestFile(testAppManifest), WithResourcesDir(testAppResources))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	response := httptest.NewRecorder()
	s.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://localhost/api/manifest", nil))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	var view manifestView
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &view))
	require.True(t, view.Exists)
	require.True(t, view.Server)
	require.Len(t, view.Runnables, 2)
	require.Equal(t, "watcher", view.Runnables[0].Target)
	require.Equal(t, "reconciler", view.Runnables[1].Target)
	for _, runnable := range view.Runnables {
		require.NotEmpty(t, runnable.Description)
	}
	require.True(t, view.Document.IsValid())
	seen := map[string]bool{}
	for _, api := range view.APIs {
		for _, endpoint := range api.Endpoints {
			seen[endpoint.Category] = true
			if endpoint.Tester == "" {
				require.Nil(t, endpoint.Request)
				require.NotEmpty(t, endpoint.Reason)
				continue
			}
			raw, err := json.Marshal(endpoint.Request)
			require.NoError(t, err)
			require.NoError(t, checkRequest(endpoint.Tester, raw), endpoint.Path)
			switch endpoint.Tester {
			case "http":
				var r httpRequest
				require.NoError(t, json.Unmarshal(raw, &r))
				in, err := r.incoming()
				require.NoError(t, err)
				_, err = s.resolve(t.Context(), in, time.Now())
				if err != nil {
					// The plugin is not running, for conversions of objects saved at another version.
					if e := asAPIError(err); e.Code == http.StatusServiceUnavailable {
						err = nil
					}
				}
				require.NoError(t, err, endpoint.Path)
			case "admission":
				var r admissionRequest
				require.NoError(t, json.Unmarshal(raw, &r))
				_, err = r.build(&pluginproto.AdmissionReviewRequest{})
				require.NoError(t, err)
				require.Contains(t, string(raw), api.Group+"/"+api.Version)
			case "conversion":
				var r conversionRequest
				require.NoError(t, json.Unmarshal(raw, &r))
				_, err = r.build(&pluginproto.ConvertObjectsRequest{})
				require.NoError(t, err)
			default:
				t.Fatalf("unknown tester %q", endpoint.Tester)
			}
			require.NotEqual(t, "CRUD / API server", endpoint.Category)
		}
	}
	templates := map[string]string{}
	for _, api := range view.APIs {
		for _, endpoint := range api.Endpoints {
			if endpoint.Tester == "http" {
				templates[endpoint.Method+" "+endpoint.Path] = endpoint.Resource + " " + endpoint.Template
			}
		}
	}
	require.Equal(t, "app /apis/testapp-app/v1/namespaces/{namespace}/app/{name}/health", templates["GET /apis/testapp-app/v1/namespaces/{namespace}/app/instance/health"])
	require.Equal(t, "app /apis/testapp-app/v1/namespaces/{namespace}/app/{name}/resources/test/example", templates["GET /apis/testapp-app/v1/namespaces/{namespace}/app/instance/resources/test/{path}"])
	require.Equal(t, " /apis/testapp.ext.grafana.app/v1alpha1/namespaces/{namespace}/hello", templates["GET /apis/testapp.ext.grafana.app/v1alpha1/namespaces/{namespace}/hello"])
	var settings manifestKindView
	for _, api := range view.APIs {
		for _, kind := range api.Kinds {
			if kind.Kind == "Settings" {
				settings = kind
			}
		}
	}
	require.Equal(t, manifestKindView{Kind: "Settings", Resource: "app", Namespaced: true, FixedNames: []string{"instance"}}, settings)

	for _, category := range []string{"CRUD / API server", "Custom route", "Health", "Query", "Admission", "Conversion"} {
		require.True(t, seen[category], "missing category %s", category)
	}
}

func TestManifestRefresh(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "plugin.api.json")
	s, err := New("localhost:1", WithManifestFile(filename))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	get := func(code int) string {
		response := httptest.NewRecorder()
		s.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://localhost/api/manifest", nil))
		require.Equal(t, code, response.Code, response.Body.String())
		return response.Body.String()
	}
	require.Contains(t, get(200), `"exists":false`)
	require.NoError(t, os.WriteFile(filename, []byte(`{"broken":true}`), 0600))
	require.Contains(t, get(422), `"error"`)
	raw, err := os.ReadFile("../../testapp/pkg/plugin.api.json")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filename, raw, 0600)) // #nosec G703 -- filename is inside t.TempDir.
	require.Contains(t, get(200), `"exists":true`)
	invalid := strings.Replace(string(raw), "object.spec.size > 0", "bad(", 1)
	require.NoError(t, os.WriteFile(filename, []byte(invalid), 0600)) // #nosec G703 -- fixture inside t.TempDir.
	var view manifestView
	require.NoError(t, json.Unmarshal([]byte(get(200)), &view))
	require.Len(t, view.ScriptWarnings, 1)
	require.Contains(t, view.ScriptWarnings[0], "hooks.validation[1].versions.v1alpha1.script")
	// Invalid admission scripts must not disable conversion or fall back to a callback.
	hs := newHTTPServer(t, s)
	const widget = `{"apiVersion":"testapp-app/v1alpha1","kind":"Widget","spec":{"title":"Hello","size":42}}`
	_, out := post(t, hs.URL+"/api/conversion", `{"request":{"target":{"version":"v1"},"objects":[`+widget+`]}}`)
	require.Equal(t, "OK", out.Code, out.Message)
	require.Contains(t, string(out.Response), `"size":"medium"`)
	_, out = post(t, hs.URL+"/api/admission", `{"request":{"operation":"CREATE","object":`+widget+`}}`)
	require.Contains(t, out.Message, "admission Widget validation[1]")
	require.NotEmpty(t, view.APIs)
	require.NoError(t, os.Remove(filename))
	require.Contains(t, get(200), `"exists":false`)
}

func TestManifestAdmissionWildcard(t *testing.T) {
	api := sdkmanifest.GroupDefinition{Group: "test-app"}
	version := sdkmanifest.VersionDefinition{Name: "v1", Served: true}
	api.Kinds = map[string]sdkmanifest.KindDefinition{"Widget": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v1": {}}, Resource: "widgets",
		Hooks: sdkmanifest.KindHooks{Validation: []sdkmanifest.AdmissionHook{{Default: &sdkmanifest.HookHandler{Engine: "plugin"}, Operations: []sdkmanifest.AdmissionOperation{sdkmanifest.AdmissionOperationAny}}}},
	}}
	api.Versions = []sdkmanifest.VersionDefinition{version}
	view, err := describeManifestVersion(api, version, nil)
	require.NoError(t, err)
	count := 0
	for _, endpoint := range view.Endpoints {
		if endpoint.Category != "Admission" {
			continue
		}
		count++
		require.Equal(t, "widgets", endpoint.Resource, "the page lists admission under its kind's resource")
		if strings.HasSuffix(endpoint.Path, "CONNECT") {
			require.Empty(t, endpoint.Tester)
		} else {
			require.Equal(t, "admission", endpoint.Tester)
		}
	}
	require.Equal(t, 4, count)
}

func TestManifestProxyIsInformational(t *testing.T) {
	manifest, err := manifestio.FromPluginJSON(strings.NewReader(`{"id":"example-app","name":"Example","type":"app","info":{"version":"1.0.0"},"routes":[{"path":"upstream","url":"https://example.com","method":"GET"}]}`))
	require.NoError(t, err)
	api := manifest.APIs[0]
	view, err := describeManifestVersion(api, api.Versions[0], nil)
	require.NoError(t, err)
	found := false
	for _, endpoint := range view.Endpoints {
		if !strings.Contains(endpoint.Path, "/proxy/") {
			continue
		}
		found = true
		require.Equal(t, "Proxy", endpoint.Category)
		require.Empty(t, endpoint.Tester)
		require.Nil(t, endpoint.Request)
	}
	require.True(t, found)
}

func TestManifestSettingsPresetUsesSingleton(t *testing.T) {
	kind := sdkmanifest.KindDefinition{Resource: "app"}
	object := manifestObject("example-app", "v1", "Settings", kind)
	require.Equal(t, map[string]string{"name": "instance", "namespace": "default"}, object["metadata"])
}

func TestManifestWithoutServerKeepsLocalHooks(t *testing.T) {
	raw, err := os.ReadFile("../../testapp/pkg/plugin.api.json")
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, json.Unmarshal(raw, &document))
	spec := document["spec"].(map[string]any)
	spec["server"] = false
	for _, api := range spec["apis"].([]any) {
		group := api.(map[string]any)
		kinds, _ := group["kinds"].(map[string]any)
		for _, entry := range kinds {
			definition, _ := entry.(map[string]any)["hooks"].(map[string]any)
			if definition == nil {
				continue
			}
			delete(definition, "mutation")
			if v, ok := definition["validation"].([]any); ok {
				definition["validation"] = v[1:]
			}
			rules, _ := definition["conversions"].([]any)
			local := rules[:0]
			for _, rule := range rules {
				if rule.(map[string]any)["engine"] != "plugin" {
					local = append(local, rule)
				}
			}
			if len(rules) > 0 {
				definition["conversions"] = local
			}
		}
	}
	raw, err = json.Marshal(document)
	require.NoError(t, err)
	filename := filepath.Join(t.TempDir(), "plugin.api.json")
	require.NoError(t, os.WriteFile(filename, raw, 0600)) // #nosec G703 -- fixture inside t.TempDir.
	s, err := New("localhost:1", WithManifestFile(filename))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	response := httptest.NewRecorder()
	s.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://localhost/api/manifest", nil))
	require.Equal(t, http.StatusOK, response.Code)
	var view manifestView
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &view))
	require.False(t, view.Server)
	require.NotEmpty(t, view.APIs)
	local := map[string]int{}
	for _, api := range view.APIs {
		for _, endpoint := range api.Endpoints {
			if endpoint.Category == "Admission" || endpoint.Category == "Conversion" {
				require.Equal(t, strings.ToLower(endpoint.Category), endpoint.Tester)
				local[endpoint.Tester]++
				continue
			}
			require.Empty(t, endpoint.Tester)
			require.Nil(t, endpoint.Request)
			require.NotEmpty(t, endpoint.Reason)
		}
	}
	require.Equal(t, map[string]int{"admission": 2, "conversion": 2}, local)
}

func TestManifestShowsSkippedRoutes(t *testing.T) {
	raw, err := os.ReadFile("../../testapp/pkg/plugin.api.json")
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, json.Unmarshal(raw, &document))
	var api map[string]any
	for _, candidate := range document["spec"].(map[string]any)["apis"].([]any) {
		spec := candidate.(map[string]any)
		if spec["group"] == "testapp.ext.grafana.app" {
			api = spec
		}
	}
	require.NotNil(t, api)
	var version map[string]any
	for _, candidate := range api["versions"].([]any) {
		v := candidate.(map[string]any)
		if v["name"] == "v1alpha1" {
			version = v
			break
		}
	}
	require.NotNil(t, version)
	paths := version["openapi"].(map[string]any)["paths"].(map[string]any)
	paths["/bad-route"] = map[string]any{"get": 123}
	paths["/bad-ref"] = map[string]any{"get": map[string]any{"responses": map[string]any{"200": map[string]any{"$ref": "#/components/responses/Missing"}}}}
	raw, err = json.Marshal(document)
	require.NoError(t, err)
	filename := filepath.Join(t.TempDir(), "plugin.api.json")
	require.NoError(t, os.WriteFile(filename, raw, 0600)) // #nosec G703 -- fixture inside t.TempDir.
	s, err := New("localhost:1", WithManifestFile(filename))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	response := httptest.NewRecorder()
	s.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://localhost/api/manifest", nil))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var view manifestView
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &view))
	require.Len(t, view.Problems, 2)
	require.Equal(t, "/bad-route", view.Problems[0].Path)
	require.Equal(t, "/bad-ref", view.Problems[1].Path)
	var found bool
	for _, api := range view.APIs {
		if api.Version == "v1alpha1" {
			require.NotEmpty(t, api.Endpoints)
			found = true
		}
	}
	require.True(t, found)
	for _, api := range view.APIs {
		for _, endpoint := range api.Endpoints {
			require.NotContains(t, endpoint.Path, "/bad-")
		}
	}
	after, err := os.ReadFile(filename) // #nosec G304 -- fixture inside t.TempDir.
	require.NoError(t, err)
	require.Equal(t, string(raw), string(after))
}

func TestOpenAPI(t *testing.T) {
	s, err := New("localhost:1", WithManifestFile(testAppManifest))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	handler := s.Handler()
	get := func(path string, status int) string {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil))
		require.Equal(t, status, response.Code, path)
		return response.Body.String()
	}
	require.Contains(t, get("/swagger/", http.StatusOK), "swagger-ui")
	var doc struct {
		OpenAPI    string         `json:"openapi"`
		Paths      map[string]any `json:"paths"`
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	raw := get("/api/openapi/testapp-app/v1", http.StatusOK)
	require.NoError(t, json.Unmarshal([]byte(raw), &doc))
	require.True(t, strings.HasPrefix(doc.OpenAPI, "3."))
	require.Contains(t, doc.Paths, "/apis/testapp-app/v1/namespaces/{namespace}/app/instance/health")
	require.NotEmpty(t, doc.Components.Schemas)
	get("/api/openapi/testapp-app/unknown", http.StatusNotFound)
	get("/api/openapi/unknown/v1", http.StatusNotFound)
}
