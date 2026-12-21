package plugin

import (
	"strings"
	"testing"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"

	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
)

const legacySettingsRoot = "/namespaces/{namespace}/app/{name}"

func TestDeriveManifestFromPluginJSON(t *testing.T) {
	manifest, err := DeriveManifestFromPluginJSON(strings.NewReader(`{
 "id":"example-app","type":"app","name":"Example","info":{"version":"1.2.3","description":"An example plugin."},
 "backend":true,
 "iam":{"permissions":[{"action":"dashboards:read","scope":"dashboards:uid:*"}]},
 "routes":[{"path":"upstream/:id","method":"GET","url":"https://example.com/{{ .JsonData.host }}"}]
 }`))
	require.NoError(t, err)
	require.Equal(t, "example-app", manifest.ID)
	require.Equal(t, "Example", manifest.Title)
	require.Equal(t, "An example plugin.", manifest.Description)
	require.Equal(t, "1.2.3", manifest.Version)
	require.Equal(t, []sdkmanifest.Permission{{Action: "dashboards:read", Scope: "dashboards:uid:*"}}, manifest.Access.Permissions)
	require.Len(t, manifest.APIs, 1)
	api := manifest.APIs[0]
	require.Equal(t, manifest.ID, api.Group)
	require.Equal(t, "v0alpha1", api.PreferredVersion)
	version := api.Versions[0]
	kind := manifest.APIs[0].Kinds["Settings"]
	require.Equal(t, "app", kind.Resource)
	require.Equal(t, []string{"instance"}, kind.FixedNames)
	require.False(t, *kind.FolderScoped)
	require.NotNil(t, kind.Versions[version.Name].Schema)
	require.Contains(t, version.OpenAPI.Paths, legacySettingsRoot+"/resources/{path:*}")
	op := version.OpenAPI.Paths[legacySettingsRoot+"/proxy/upstream/{id}"].Get
	require.NotNil(t, op)
	require.Equal(t, "proxyGetUpstreamId", op.OperationId)
	require.Equal(t, "Forwarded by the plugin proxy", op.Description)
	target, ok, err := routes.ProxyTargetFromOperation(op)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "https://example.com/{{ .JsonData.host }}", target.URL)
}

func TestDeriveManifestFromPluginJSONFrontend(t *testing.T) {
	manifest, err := DeriveManifestFromPluginJSON(strings.NewReader(`{"id":"example-app","type":"app"}`))
	require.NoError(t, err)
	require.Empty(t, manifest.APIs[0].Versions[0].OpenAPI.Paths)
	require.Empty(t, manifest.Access.Permissions)
}

func TestDeriveManifestFromPluginJSONRejectsUnsupported(t *testing.T) {
	for _, input := range []string{
		`{"id":"example-app","type":"datasource"}`,
		`{"id":"example-app","type":"panel"}`,
		`{"id":"example-app","type":"app","routes":[null]}`,
		`{"id":"example-app","type":"app","routes":[{"path":"foo","method":"GET,POST","url":"https://example.com"}]}`,
		`{"id":"example-app","type":"app","routes":[{"path":"foo/*","url":"https://example.com"},{"path":"foo/bar","url":"https://different.example.com"}]}`,
		`{"id":"example-app","type":"app","routes":[{"path":"foo/:int","url":"https://example.com"}]}`,
		`{}`, `null`, `{`,
	} {
		t.Run(input, func(t *testing.T) {
			_, err := DeriveManifestFromPluginJSON(strings.NewReader(input))
			require.Error(t, err)
		})
	}
}

func TestReadManifestLegacyPermissions(t *testing.T) {
	manifest, err := ReadPluginManifest(strings.NewReader(`{"apiVersion":"app.grafana.app/v1alpha1","kind":"PluginManifest","spec":{"id":"example-app","server":true,"apis":[` + settingsAPIJSON("example-app") + `],"access":{"permissions":[{"action":"dashboards:read","scope":"dashboards:uid:*"}]}}}`))
	require.NoError(t, err)
	require.Equal(t, []sdkmanifest.Permission{{Action: "dashboards:read", Scope: "dashboards:uid:*"}}, manifest.Access.Permissions)
}

func TestLegacyProxyFirstDeclarationWins(t *testing.T) {
	manifest, err := DeriveManifestFromPluginJSON(strings.NewReader(`{"id":"example-app","type":"app","routes":[
 {"path":"foo/:id","method":"GET","url":"https://first.example.com"},
 {"path":"foo/:other","method":"HEAD","url":"https://second.example.com"},
 {"path":"foo/:id","method":"POST","url":"https://post.example.com"}]}`))
	require.NoError(t, err)
	props := manifest.APIs[0].Versions[0].OpenAPI.Paths[legacySettingsRoot+"/proxy/foo/{id}"]
	require.Equal(t, "proxyHeadFooId", props.Head.OperationId)
	target, _, err := routes.ProxyTargetFromOperation(props.Head)
	require.NoError(t, err)
	require.Equal(t, "https://second.example.com", target.URL)
	target, _, err = routes.ProxyTargetFromOperation(props.Post)
	require.NoError(t, err)
	require.Equal(t, "https://post.example.com", target.URL)
}

func TestDeriveSettingsFromPluginJSON(t *testing.T) {
	const source = `{"id":"example-app","type":"app","backend":true,"routes":[{"path":"items/:id","method":"GET","url":"https://example.com"}]}`
	manifest, err := DeriveManifestFromPluginJSON(strings.NewReader(source))
	require.NoError(t, err)
	group, err := DeriveSettingsFromPluginJSON(strings.NewReader(source), nil)
	require.NoError(t, err)
	require.Equal(t, manifest.APIs[0], group)

	const resource = legacySettingsRoot + "/resources/list"
	declared := map[string]spec3.PathProps{resource: {Get: &spec3.Operation{OperationId: "proxyGetItemsId"}}}
	group, err = DeriveSettingsFromPluginJSON(strings.NewReader(source), declared)
	require.NoError(t, err)
	paths := group.Versions[0].OpenAPI.Paths
	require.NotContains(t, paths, legacySettingsRoot+"/resources/{path:*}")
	require.Equal(t, "proxyGetItemsId", paths[resource].Get.OperationId)
	require.Equal(t, "proxyGetItemsId2", paths[legacySettingsRoot+"/proxy/items/{id}"].Get.OperationId)
	require.Len(t, declared, 1)

	const old = `{"id":"test-app-with-backend","type":"app"}`
	_, err = DeriveManifestFromPluginJSON(strings.NewReader(old))
	require.Error(t, err)
	group, err = DeriveSettingsFromPluginJSON(strings.NewReader(old), nil)
	require.NoError(t, err)
	require.Equal(t, "test-app-with-backend", group.Group)
	_, err = DeriveSettingsFromPluginJSON(strings.NewReader(old), map[string]spec3.PathProps{"resources/unscoped": {}})
	require.ErrorContains(t, err, "unsupported settings path")
}

func TestLegacyProxyParameterNames(t *testing.T) {
	const source = `{"id":"example-app","type":"app","routes":[{"path":"orgs/:name/:123/:id/:id/*","method":"GET","url":"https://example.com"}]}`
	m, err := DeriveManifestFromPluginJSON(strings.NewReader(source))
	require.NoError(t, err)
	path := legacySettingsRoot + "/proxy/orgs/{name_}/{_123}/{id}/{id_4}/{path:*}"
	op := m.APIs[0].Versions[0].OpenAPI.Paths[path].Get
	require.NotNil(t, op)
	for i, name := range []string{"name_", "_123", "id", "id_4", "path"} {
		require.Equal(t, name, op.Parameters[i].Name)
	}
}
