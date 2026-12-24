package openapi

import (
	"encoding/json/v2"
	"strings"
	"testing"

	v1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

func settingsManifest(t *testing.T) sdkmanifest.GroupDefinition {
	t.Helper()
	var object v1alpha1.PluginManifestGroupDefinition
	require.NoError(t, json.Unmarshal([]byte(`{"group":"example-app","versions":[{"name":"v1","served":true}],"preferredVersion":"v1","kinds":{"Settings":{"resource":"app","versions":{"v1":{"schemas":{"Settings":{"type":"object","properties":{"spec":{"properties":{"url":{"format":"uri","type":"string"},"retries":{"type":"integer"}},"type":"object","required":["url"]}}}},"health":{}}}}}}`), &object))
	m, err := object.ToGroupDefinition()
	require.NoError(t, err)
	return m
}

func TestAppSettingsContract(t *testing.T) {
	m := settingsManifest(t)
	before, err := json.Marshal(m, json.Deterministic(true))
	require.NoError(t, err)
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	root := "/apis/example-app/v1"
	item := root + "/namespaces/{namespace}/app/instance"
	require.Len(t, doc.Paths.Paths, 4)
	require.Contains(t, doc.Paths.Paths, root+"/")
	require.NotNil(t, doc.Paths.Paths[item].Get)
	require.NotNil(t, doc.Paths.Paths[item].Put)
	require.NotNil(t, doc.Paths.Paths[item].Patch)
	require.NotNil(t, doc.Paths.Paths[item].Delete)
	require.Nil(t, doc.Paths.Paths[item].Post)
	require.Contains(t, doc.Paths.Paths, item+"/health")
	require.Contains(t, doc.Paths.Paths, item+"/resources")
	for path, p := range doc.Paths.Paths {
		require.NotContains(t, path, "{name}")
		for _, param := range p.Parameters {
			require.NotEqual(t, "name", param.Name)
		}
	}
	settings := doc.Components.Schemas[settingsModel]
	require.Equal(t, []any{"example-app/v1"}, settings.Properties["apiVersion"].Enum)
	specProperty := settings.Properties["spec"]
	require.Equal(t, "#/components/schemas/SettingsSpec", specProperty.Ref.String())
	spec := doc.Components.Schemas["SettingsSpec"]
	for spec.Ref.String() != "" {
		spec = doc.Components.Schemas[strings.TrimPrefix(spec.Ref.String(), "#/components/schemas/")]
	}
	require.Equal(t, []string{"url"}, spec.Required)
	require.Equal(t, "uri", spec.Properties["url"].Format)
	require.Contains(t, spec.Properties, "retries")
	after, err := json.Marshal(m, json.Deterministic(true))
	require.NoError(t, err)
	require.Equal(t, string(before), string(after))
}

func TestAppSettingsCustomRoutes(t *testing.T) {
	m := settingsManifest(t)
	m.Versions[0].OpenAPI.Paths = map[string]spec3.PathProps{}
	require.NoError(t, json.Unmarshal([]byte(`{"namespaces/{namespace}/app/{name}/resources/check":{"get":{"operationId":"checkSettings","responses":{"200":{"description":"OK"}}}}}`), &m.Versions[0].OpenAPI.Paths))
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	p := doc.Paths.Paths["/apis/example-app/v1/namespaces/{namespace}/app/instance/resources/check"]
	require.NotNil(t, p)
	require.Equal(t, "checkSettings", p.Get.OperationId)
	for _, param := range p.Get.Parameters {
		require.NotEqual(t, "name", param.Name)
	}
	require.NotContains(t, doc.Paths.Paths, "/apis/example-app/v1/namespaces/{namespace}/app/instance/resources")
}

func TestAppSettingsValidation(t *testing.T) {
	for _, tc := range []struct{ kind, scope string }{{"Other", "Namespaced"}, {"Settings", "Cluster"}} {
		m := settingsManifest(t)
		k := m.Kinds["Settings"]
		if tc.scope == "Cluster" {
			k.ClusterScoped = &sdkmanifest.ClusterScopedKind{}
		}
		if tc.kind != "Settings" {
			v := k.Versions["v1"]
			schemas := v.Schema.AsOpenAPI3SchemasMap()
			schemas[tc.kind] = schemas["Settings"]
			delete(schemas, "Settings")
		}
		m.Kinds = map[string]sdkmanifest.KindDefinition{tc.kind: k}
		_, err := Build(&m, "", BuildOptions{})
		require.ErrorContains(t, err, "resource app must declare namespaced kind Settings")
	}
	m := settingsManifest(t)
	versions := m.Kinds["Settings"].Versions
	k := versions["v1"]
	k.Schema = nil
	versions["v1"] = k
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	require.True(t, doc.Components.Schemas["SettingsSpec"].AdditionalProperties.Allows)
	// A Settings kind with a different resource remains an ordinary kind.
	d := m.Kinds["Settings"]
	d.Resource = "settings"
	m.Kinds["Settings"] = d
	doc, err = Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	require.Contains(t, doc.Paths.Paths, "/apis/example-app/v1/namespaces/{namespace}/settings/{name}")
}

func TestAppSettingsSecureValues(t *testing.T) {
	for _, schemaLess := range []bool{false, true} {
		m := settingsManifest(t)
		kind := m.Kinds["Settings"].Versions["v1"]
		if schemaLess {
			kind.Schema = nil
		}
		kind.SecureValues = []sdkmanifest.SecureValue{{Key: "token", Description: "API token"}}
		m.Kinds["Settings"].Versions["v1"] = kind
		doc, err := Build(&m, "", BuildOptions{})
		require.NoError(t, err)
		secure := doc.Components.Schemas[settingsModel].Properties["secure"]
		require.Contains(t, secure.Properties, "token")
		require.False(t, secure.AdditionalProperties.Allows)
	}
}

func TestAppSettingsUnmodifiedGrafanaContract(t *testing.T) {
	m := settingsManifest(t)
	m.Group = "test-app-with-backend"
	m.Versions[0].Name = "v0alpha1"
	m.PreferredVersion = "v0alpha1"
	versions := m.Kinds["Settings"].Versions
	k := versions["v1"]
	delete(versions, "v1")
	k.Schema = nil
	versions["v0alpha1"] = k
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	raw, err := servedContracts.ReadFile("contracts/app-settings.json")
	require.NoError(t, err)
	var want routeContract
	require.NoError(t, json.Unmarshal(raw, &want))
	got, err := json.Marshal(routeContract{Paths: doc.Paths.Paths, Schemas: doc.Components.Schemas})
	require.NoError(t, err)
	expected, err := json.Marshal(want)
	require.NoError(t, err)
	require.JSONEq(t, string(expected), string(got))
}

func TestAppSettingsProxyRoute(t *testing.T) {
	m := settingsManifest(t)
	require.NoError(t, json.Unmarshal([]byte(`{"namespaces/{namespace}/app/{name}/proxy/check":{"get":{"operationId":"proxyCheck","responses":{"200":{"description":"OK"}}}}}`), &m.Versions[0].OpenAPI.Paths))
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	p := doc.Paths.Paths["/apis/example-app/v1/namespaces/{namespace}/app/instance/proxy/check"]
	require.NotNil(t, p)
	require.Equal(t, "proxyCheck", p.Get.OperationId)
}

func TestAppSettingsRouterProxyContract(t *testing.T) {
	m := settingsManifest(t)
	require.NoError(t, json.Unmarshal([]byte(`{"namespaces/{namespace}/app/{name}/proxy/check":{"get":{"operationId":"proxyCheck","x-grafana-proxy":{"url":"https://example.com"},"responses":{"200":{"description":"OK"}}}}}`), &m.Versions[0].OpenAPI.Paths))
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	p := doc.Paths.Paths["/apis/example-app/v1/namespaces/{namespace}/app/instance/proxy/check"]
	require.NotNil(t, p)
	require.NotContains(t, p.Get.Extensions, "x-grafana-proxy")
}

func TestDataSourceOnlyCustomizesJSONData(t *testing.T) {
	m := settingsManifest(t)
	def, ds := healthKind(t, "DataSource", "datasources", "Namespaced")
	ds.Schema = nil
	setTestKind(&m, "DataSource", def, ds)
	base, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	shared := base.Components.Schemas["DataSourceSpec"]
	require.ElementsMatch(t, []string{"title", "jsonData"}, shared.Required)

	for _, referenced := range []bool{false, true} {
		pluginSpec := map[string]any{
			"type": "object", "required": []string{"extra"},
			"properties": map[string]any{
				"title": map[string]any{"type": "integer"},
				"extra": map[string]any{"type": "string"},
				"jsonData": map[string]any{"type": "object", "properties": map[string]any{
					"region": map[string]any{"$ref": "#/components/schemas/Region"},
				}},
			},
		}
		props := map[string]any{"spec": pluginSpec}
		schemas := map[string]any{
			"DataSource": map[string]any{"type": "object", "properties": props},
			"Region":     map[string]any{"type": "string", "enum": []string{"east", "west"}},
		}
		if referenced {
			schemas["spec"] = pluginSpec
			props["spec"] = map[string]any{"$ref": "#/components/schemas/spec"}
		}
		ds.Schema, err = sdkmanifest.RawSchemaFromMap(schemas, "DataSource")
		setTestKind(&m, "DataSource", def, ds)
		require.NoError(t, err)
		doc, err := Build(&m, "", BuildOptions{})
		require.NoError(t, err)
		got := doc.Components.Schemas["DataSourceSpec"]
		ref := got.Properties["jsonData"].Properties["region"]
		name := strings.TrimPrefix(ref.Ref.String(), "#/components/schemas/")
		require.Contains(t, doc.Components.Schemas, name)
		require.Equal(t, []any{"east", "west"}, doc.Components.Schemas[name].Enum)
		got.Properties["jsonData"] = shared.Properties["jsonData"]
		require.Equal(t, shared, got)
	}
}

func TestLegacySettingsOperationIDs(t *testing.T) {
	m := settingsManifest(t)
	const root = "/namespaces/{namespace}/app/{name}/"
	unnamed := &spec3.Operation{}
	paths := map[string]spec3.PathProps{
		root + "proxy/fleet-management-api/set-k8s-instrumentation": {Post: unnamed},
		root + "resources/things/{id}/{path:*}":                     {Get: unnamed},
		root + "resources/a-b":                                      {Get: unnamed},
		root + "resources/a_b":                                      {Get: unnamed},
		root + "resources/custom":                                   {Get: &spec3.Operation{OperationId: "resourcesGetAB"}},
	}
	m.Versions[0].OpenAPI.Paths = paths
	_, err := Build(&m, "", BuildOptions{})
	require.ErrorContains(t, err, "operationId")
	group, err := manifestio.SettingsFromPluginJSON(strings.NewReader(`{"id":"old-plugin","type":"app"}`), paths)
	require.NoError(t, err)
	require.Equal(t, "old-plugin", group.Group)
	m.Versions[0].OpenAPI.Paths = group.Versions[0].OpenAPI.Paths
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	const item = "/apis/example-app/v1/namespaces/{namespace}/app/instance/"
	get := func(path string) *spec3.Path {
		t.Helper()
		require.Contains(t, doc.Paths.Paths, item+path)
		return doc.Paths.Paths[item+path]
	}
	require.Equal(t, "proxyPostFleetManagementApiSetK8sInstrumentation", get("proxy/fleet-management-api/set-k8s-instrumentation").Post.OperationId)
	route := get("resources/things/{id}/{path}")
	require.Equal(t, "resourcesGetThingsIdPath", route.Get.OperationId)
	require.Len(t, route.Parameters, 2)
	require.Equal(t, "resourcesGetAB", get("resources/custom").Get.OperationId)
	require.Equal(t, "resourcesGetAB2", get("resources/a-b").Get.OperationId)
	require.Equal(t, "resourcesGetAB3", get("resources/a_b").Get.OperationId)
	require.Empty(t, unnamed.OperationId)
}

func TestSettingsGeneratedSchemaPrecedence(t *testing.T) {
	m := settingsManifest(t)
	m.Versions[0].OpenAPI.Components.Schemas = map[string]spec.Schema{
		"SettingsSpec": *spec.StringProperty(), "Custom": *spec.StringProperty(),
	}
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	require.Contains(t, doc.Components.Schemas["SettingsSpec"].Properties, "url")
	require.Equal(t, spec.StringProperty(), doc.Components.Schemas["Custom"])
}

func TestAppSettingsReservedForThePlugin(t *testing.T) {
	m := settingsManifest(t)
	_, err := Build(&m, "", BuildOptions{PluginID: "example-app"})
	require.NoError(t, err, "the plugin's own Settings API")
	for _, group := range []string{"example.ext.grafana.app", "example.ext.grafana.com", "example-app.datasource.grafana.app"} {
		m := settingsManifest(t)
		m.Group = group
		_, err := Build(&m, "", BuildOptions{})
		require.ErrorContains(t, err, "resource app is the plugin's Settings", group)
	}
}
