package openapi

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/stretchr/testify/require"
)

func healthKind(t *testing.T, kind, resource, scope string) sdkapp.ResolvedKind {
	t.Helper()
	s, err := sdkapp.VersionSchemaFromMap(map[string]any{
		kind: map[string]any{"type": "object", "properties": map[string]any{"spec": map[string]any{"type": "object", "properties": map[string]any{"endpoint": map[string]any{"type": "string"}}}}},
	}, kind)
	require.NoError(t, err)
	details, err := sdkapp.VersionSchemaFromMap(map[string]any{
		"HealthCheckDetails": map[string]any{"type": "object", "required": []string{"application"}, "properties": map[string]any{
			"application": map[string]any{"type": "string"}, "features": map[string]any{"$ref": "#/components/schemas/Features"},
		}},
		"Features": map[string]any{"type": "object", "properties": map[string]any{"rulerApiEnabled": map[string]any{"type": "boolean"}}},
	}, "HealthCheckDetails")
	require.NoError(t, err)
	var cluster *sdkapp.ClusterScopedKind
	if scope == "Cluster" {
		cluster = &sdkapp.ClusterScopedKind{}
	}
	return sdkapp.ResolvedKind{
		Kind:   kind,
		Plural: kind + "s", Resource: resource, ClusterScoped: cluster,
		Schema: s, Health: &sdkapp.ManifestVersionKindHealth{Details: details},
	}
}

func setTestKind(m *sdkapp.GroupDefinition, k sdkapp.ResolvedKind) {
	k.Versions = map[string]sdkapp.VersionedKindDefinition{m.Versions[0].Name: k.VersionedKindDefinition}
	m.Kinds = map[string]sdkapp.KindDefinition{k.Kind: k.KindDefinition}
}

func TestTypedKindHealth(t *testing.T) {
	for _, tc := range []struct{ kind, resource, scope, path string }{
		{"Settings", "app", "Namespaced", "/namespaces/{namespace}/app/instance/health"},
		{"DataSource", "datasources", "Namespaced", "/namespaces/{namespace}/datasources/{name}/health"},
		{"Widget", "widgets", "Namespaced", "/namespaces/{namespace}/widgets/{name}/health"},
		{"Cluster", "clusters", "Cluster", "/clusters/{name}/health"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			m := settingsManifest(t)
			setTestKind(&m, healthKind(t, tc.kind, tc.resource, tc.scope))
			before, err := json.Marshal(m, json.Deterministic(true))
			require.NoError(t, err)
			doc, err := Build(&m, "", BuildOptions{})
			require.NoError(t, err)
			op := doc.Paths.Paths["/apis/example-app/v1"+tc.path].Get
			require.Equal(t, "get"+tc.kind+"Health", op.OperationId)
			responseRef := op.Responses.StatusCodeResponses[200].Content["application/json"].Schema.Ref.String()
			result := doc.Components.Schemas[strings.TrimPrefix(responseRef, "#/components/schemas/")]
			require.Equal(t, []any{"HealthCheckResult"}, result.Properties["kind"].Enum)
			require.Equal(t, []any{"example-app/v1"}, result.Properties["apiVersion"].Enum)
			for _, field := range []string{"status", "code", "message", "details"} {
				require.Contains(t, result.Properties, field)
			}
			details := result.Properties["details"]
			require.Equal(t, "#/components/schemas/example-app.v1."+tc.kind+"HealthCheckDetails", details.Ref.String())
			detailSchema := doc.Components.Schemas["example-app.v1."+tc.kind+"HealthCheckDetails"]
			require.Equal(t, []string{"application"}, detailSchema.Required)
			features := detailSchema.Properties["features"]
			require.Contains(t, doc.Components.Schemas[strings.TrimPrefix(features.Ref.String(), "#/components/schemas/")].Properties, "rulerApiEnabled")
			after, err := json.Marshal(m, json.Deterministic(true))
			require.NoError(t, err)
			require.Equal(t, string(before), string(after))
		})
	}
}

func TestDataSourceSettingsContract(t *testing.T) {
	m := settingsManifest(t)
	datasource := healthKind(t, "DataSource", "datasources", "Namespaced")
	datasource.Query = &sdkapp.ManifestVersionKindQuery{}
	datasource.Versions = map[string]sdkapp.VersionedKindDefinition{m.Versions[0].Name: datasource.VersionedKindDefinition}
	m.Kinds[datasource.Kind] = datasource.KindDefinition
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	root := "/apis/example-app/v1/namespaces/{namespace}/datasources"
	require.Contains(t, doc.Paths.Paths, root)
	require.NotNil(t, doc.Paths.Paths[root].Post)
	require.Contains(t, doc.Paths.Paths, root+"/{name}")
	for _, sub := range []string{"health", "query", "resources", "access"} {
		require.Contains(t, doc.Paths.Paths, root+"/{name}/"+sub)
	}
	for _, sub := range []string{"status", "search", "trash", "list-keys"} {
		require.NotContains(t, doc.Paths.Paths, root+"/{name}/"+sub)
	}
	require.Contains(t, doc.Paths.Paths, "/apis/example-app/v1/namespaces/{namespace}/app/instance")
	require.NotContains(t, doc.Paths.Paths, root+"/instance")
	shared := doc.Components.Schemas["DataSourceSpec"]
	require.NotContains(t, shared.Properties, "endpoint")
	require.Contains(t, shared.Properties, "title")
	require.True(t, shared.Properties["jsonData"].AdditionalProperties.Allows)
	require.NotContains(t, doc.Paths.Paths, root+"/{name}/resources/scenarios")
}

func TestKindHealthConfiguration(t *testing.T) {
	for _, tc := range []struct{ kind, resource string }{{"Settings", "app"}, {"DataSource", "datasources"}, {"Widget", "widgets"}} {
		for _, endpoint := range []bool{true, false} {
			t.Run(tc.kind+"/"+fmt.Sprint(endpoint), func(t *testing.T) {
				m := settingsManifest(t)
				kind := healthKind(t, tc.kind, tc.resource, "Namespaced")
				kind.Schema = nil // An endpoint endpoint does not require a details schema.
				kind.Health = &sdkapp.ManifestVersionKindHealth{Endpoint: new(endpoint)}
				setTestKind(&m, kind)
				doc, err := Build(&m, "", BuildOptions{})
				if !endpoint && tc.resource != "widgets" {
					require.ErrorContains(t, err, "requires health.endpoint to be true")
					return
				}

				require.NoError(t, err)
				item := "/{name}"
				if tc.resource == "app" {
					item = "/instance"
				}
				path := "/apis/example-app/v1/namespaces/{namespace}/" + tc.resource + item + "/health"
				if !endpoint {
					require.NotContains(t, doc.Paths.Paths, path)
					return
				}
				require.Contains(t, doc.Paths.Paths, path)
				content := doc.Paths.Paths[path].Get.Responses.StatusCodeResponses[200].Content
				media := content["application/json"]
				if media == nil {
					media = content["*/*"]
				}
				require.NotNil(t, media)
				responseRef := media.Schema.Ref.String()
				result := doc.Components.Schemas[strings.TrimPrefix(responseRef, "#/components/schemas/")]
				require.Contains(t, result.Properties, "details")
			})
		}
	}
}

func TestHealthDetailsWithoutResourceSchema(t *testing.T) {
	m := settingsManifest(t)
	kind := healthKind(t, "Settings", "app", "Namespaced")
	kind.Schema = nil
	setTestKind(&m, kind)
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	require.Contains(t, doc.Components.Schemas["example-app.v1.SettingsHealthCheckDetails"].Properties, "features")
	require.Contains(t, doc.Components.Schemas, "example-app.v1.SettingsHealthFeatures")
}

func TestHealthDetailsRequireRootSchema(t *testing.T) {
	m := settingsManifest(t)
	kind := healthKind(t, "Settings", "app", "Namespaced")
	delete(kind.Health.Details.AsOpenAPI3SchemasMap(), "HealthCheckDetails")
	setTestKind(&m, kind)
	_, err := Build(&m, "", BuildOptions{})
	require.ErrorContains(t, err, "must contain HealthCheckDetails")
}

func TestDatasourceWithoutQueryDeclaration(t *testing.T) {
	m := settingsManifest(t)
	setTestKind(&m, healthKind(t, "DataSource", "datasources", "Namespaced"))
	doc, err := Build(&m, "", BuildOptions{})
	require.NoError(t, err)
	root := "/apis/example-app/v1/namespaces/{namespace}/datasources/{name}"
	require.NotContains(t, doc.Paths.Paths, root+"/query")
	require.Contains(t, doc.Paths.Paths, root+"/health")
	require.Contains(t, doc.Paths.Paths, root+"/resources")
}

func TestQueryRejectsOtherKinds(t *testing.T) {
	for _, kind := range []struct{ name, resource string }{{"Widget", "widgets"}, {"Settings", "app"}, {"DataSource", "sources"}, {"Widget", "datasources"}} {
		t.Run(kind.name+"/"+kind.resource, func(t *testing.T) {
			m := settingsManifest(t)
			k := healthKind(t, kind.name, kind.resource, "Namespaced")
			k.Query = &sdkapp.ManifestVersionKindQuery{}
			setTestKind(&m, k)
			_, err := Build(&m, "", BuildOptions{})
			require.ErrorContains(t, err, "query is only supported for datasources/DataSource")
		})
	}
}
