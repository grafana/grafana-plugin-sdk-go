package plugin

import (
	"encoding/json/v2"
	"strings"
	"testing"

	internalserve "github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"github.com/stretchr/testify/require"
)

func partialDocument(paths string) string {
	return `{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-app","server":true,"apis":[{"apiVersion":"app.grafana.app/v1alpha1","kind":"GroupDefinition","spec":{"appName":"example-app","group":"example-app","versions":[{"name":"v1","served":true,"kinds":[` + settingsKindJSON + `],"openapi":{"paths":` + paths + `}}]}}]}}`
}

func TestPartialManifestRoutes(t *testing.T) {
	for _, bad := range []string{
		`"/bad":{"get":123}`,
		`"/bad":null`,
		`"/bad/{oops":{"get":{}}`,
		`"/bad":{"get":{"x-grafana-declared-authz-verb":"bogus"}}`,
	} {
		t.Run(bad, func(t *testing.T) {
			raw := partialDocument(`{"/good":{"get":{}},` + bad + `}`)
			strict, err := ReadPluginManifest(strings.NewReader(raw))
			require.Error(t, err)
			require.Empty(t, strict.ID)
			var problems []ManifestRouteProblem
			m, err := ReadPluginManifest(strings.NewReader(raw), WithPartialRoutes(func(p ManifestRouteProblem) { problems = append(problems, p) }))
			require.NoError(t, err)
			require.NotEmpty(t, problems)
			require.Equal(t, "example-app", problems[0].Group)
			require.Equal(t, "v1", problems[0].Version)
			require.NoError(t, m.Validate())
			paths := m.APIs[0].Versions[0].OpenAPI.Paths
			require.Len(t, paths, 1)
			require.Contains(t, paths, "/good")
			require.NoError(t, routes.Validate(&m.APIs[0], routes.Options{}))
		})
	}
}

func TestPartialManifestMethods(t *testing.T) {
	raw := partialDocument(`{"/mixed":{"get":{},"post":{"x-grafana-declared-authz-verb":"bad"}}}`)
	var problems []ManifestRouteProblem
	m, err := ReadPluginManifest(strings.NewReader(raw), WithPartialRoutes(func(p ManifestRouteProblem) { problems = append(problems, p) }))
	require.NoError(t, err)
	require.Len(t, problems, 1)
	require.Equal(t, "POST", problems[0].Method)
	props := m.APIs[0].Versions[0].OpenAPI.Paths["/mixed"]
	require.NotNil(t, props.Get)
	require.Nil(t, props.Post)
}

func TestPartialManifestStillRejectsStructure(t *testing.T) {
	for _, raw := range []string{`{`, strings.Replace(partialDocument(`{}`), `"id":"example-app"`, `"id":"INVALID"`, 1), strings.Replace(partialDocument(`{}`), `"group":"example-app"`, `"group":"foreign"`, 1)} {
		m, err := ReadPluginManifest(strings.NewReader(raw), WithPartialRoutes(func(ManifestRouteProblem) {}))
		require.Error(t, err)
		require.Empty(t, m.ID)
	}
	_, err := ReadPluginManifest(strings.NewReader(partialDocument(`{}`)), WithPartialRoutes(nil))
	require.ErrorContains(t, err, "diagnostic callback")
}

func TestPartialLegacyRoutes(t *testing.T) {
	raw := `{"type":"app","id":"example-app","backend":true,"routes":[{"path":"one","url":"https://one.example.com"},{"path":"broken","url":123},null,{"path":"bad","method":"BANANA","url":"https://bad.example.com"},{"path":"two","url":"https://two.example.com"}]}`
	_, err := DeriveManifestFromPluginJSON(strings.NewReader(raw))
	require.Error(t, err)
	var problems []ManifestRouteProblem
	m, err := DeriveManifestFromPluginJSON(strings.NewReader(raw), WithPartialRoutes(func(p ManifestRouteProblem) { problems = append(problems, p) }))
	require.NoError(t, err)
	require.Len(t, problems, 3)
	paths := m.APIs[0].Versions[0].OpenAPI.Paths
	require.Contains(t, paths, legacySettingsRoot+"/proxy/one")
	require.Contains(t, paths, legacySettingsRoot+"/proxy/two")
	require.Contains(t, paths, legacySettingsRoot+"/resources")
	require.NotContains(t, paths, legacySettingsRoot+"/proxy/bad")
	require.Error(t, ValidatePluginJSON(m, strings.NewReader(raw)), "compatibility checks stay strict")
}

func TestPartialManifestStartsValidServer(t *testing.T) {
	m, err := ReadPluginManifest(strings.NewReader(partialDocument(`{"/good":{"get":{}},"/bad/{":{"get":{}}}`)), WithPartialRoutes(func(ManifestRouteProblem) {}))
	require.NoError(t, err)
	old := manage
	t.Cleanup(func() { manage = old })
	started := false
	manage = func(internalserve.Options) error { started = true; return nil }
	t.Setenv("GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION", "true")
	t.Setenv("GF_JWKS", "")
	t.Setenv("GF_JWKS_URL", "")
	t.Setenv("GF_APP_TARGET", "all")
	require.NoError(t, (RunOpts{Manifest: m}).Run())
	require.True(t, started)
}

func TestPartialModernPathsDoNotReviveLegacy(t *testing.T) {
	var raw map[string]any
	require.NoError(t, json.Unmarshal([]byte(partialDocument(`{"/bad":null}`)), &raw))
	spec := raw["spec"].(map[string]any)
	api := spec["apis"].([]any)[0].(map[string]any)["spec"].(map[string]any)
	v := api["versions"].([]any)[0].(map[string]any)
	v["routes"] = map[string]any{"cluster": map[string]any{"old": map[string]any{"get": map[string]any{}}}}
	data, err := json.Marshal(raw)
	require.NoError(t, err)
	m, err := ReadPluginManifest(strings.NewReader(string(data)), WithPartialRoutes(func(ManifestRouteProblem) {}))
	require.ErrorContains(t, err, "routes is not supported in JSON")
	require.Empty(t, m.APIs)
}
