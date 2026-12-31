package testapp

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	appv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	sdkroutes "github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/manifestdata"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1"
	testappv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1alpha1"
	datasourcev0alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappappdatasource/v0alpha1"
)

func TestDataSourceSpec(t *testing.T) {
	var spec datasourcev0alpha1.DataSourceSpec
	require.NoError(t, json.Unmarshal([]byte(`{
		"title":"Example", "access":"proxy", "jsonData":{"region":"west"}
	}`), &spec))
	require.Equal(t, "Example", spec.Title)
	require.Equal(t, "proxy", string(*spec.Access))
	require.Nil(t, spec.Url)
	require.Equal(t, "west", *spec.JsonData.Region)
}

func TestWidgetLayoutWithoutSchema(t *testing.T) {
	// WidgetLayout declares no schema, so its version has the default one, and its spec is a map.
	group := manifestdata.PluginManifest().APIs[0]
	version := group.Kinds["WidgetLayout"].Versions["v1"]
	require.Nil(t, version.Schema)
	require.Equal(t, sdkmanifest.DefaultSchema("WidgetLayout"), version.SchemaOrDefault("WidgetLayout"))

	data, err := os.ReadFile("../../testdata/resources/testapp-app/namespaces/default/widgetlayouts/main.json")
	require.NoError(t, err)
	var layout testappv1.WidgetLayout
	require.NoError(t, json.Unmarshal(data, &layout))
	require.Equal(t, "main", layout.GetName())
	require.InDelta(t, 3, layout.Spec["columns"], 0)
}

func TestWidgetNoteFromGoTypes(t *testing.T) {
	version := manifestdata.PluginManifest().APIs[0].Kinds["WidgetNote"].Versions["v1alpha1"]
	require.NotNil(t, version.Schema)
	spec := version.Schema.AsOpenAPI3SchemasMap()["spec"].(map[string]any)
	require.ElementsMatch(t, []any{"widget", "text"}, spec["required"])
	require.Equal(t, []any{"info", "warning"}, spec["properties"].(map[string]any)["severity"].(map[string]any)["enum"])

	data, err := os.ReadFile("../../testdata/resources/testapp-app/namespaces/default/widgetnotes/welcome.json")
	require.NoError(t, err)
	note := testappv1alpha1.NewWidgetNote()
	require.NoError(t, json.Unmarshal(data, note))
	require.Equal(t, testappv1alpha1.NoteSeverityInfo, note.Spec.Severity)
	cpy := note.DeepCopy()
	cpy.Spec.Text = "changed"
	require.NotEqual(t, cpy.Spec, note.Spec)

	// Kubernetes' generators must not take the client for an API type.
	client, err := os.ReadFile("../apis/testappapp/v1alpha1/widgetnote_client_gen.go")
	require.NoError(t, err)
	require.Contains(t, string(client), "// +k8s:deepcopy-gen=false\n// +k8s:openapi-gen=false\ntype WidgetNoteClient struct")

	field := testappv1alpha1.WidgetNoteKind().SelectableFields[0]
	value, err := field.FieldValueFunc(note)
	require.NoError(t, err)
	require.Equal(t, "w1", value)
}

func TestEmbeddedPluginManifest(t *testing.T) {
	config := newConfig(t)
	require.Equal(t, "testapp-app", config.Manifest.ID)
	require.True(t, config.Manifest.Server)
	var targets []string
	for _, runnable := range config.Manifest.Runnables {
		targets = append(targets, runnable.Target)
		require.NotEmpty(t, runnable.Description)
	}
	require.ElementsMatch(t, []string{"watcher", "reconciler"}, targets)
	require.NoError(t, config.Manifest.Validate())
	require.Len(t, config.Runnables, len(config.Manifest.Runnables))
	for i, runner := range config.Runnables {
		require.Equal(t, config.Manifest.Runnables[i].Target, runner.Target())
	}
	require.Len(t, config.Manifest.APIs, 3)
	groups := make(map[string]bool)
	for _, got := range config.Manifest.APIs {
		groups[got.Group] = true
		if got.Group == "testapp-app.datasource.grafana.app" {
			query := got.Kinds["DataSource"].Versions["v0alpha1"].Query
			require.NotNil(t, query)
			require.Len(t, query.QueryTypes, 1)
			require.Equal(t, "wave", query.QueryTypes[0].Name)
			require.Contains(t, query.QueryTypes[0].Schema["properties"], "rows")
			require.Len(t, query.Examples, 1)
			saved, err := json.Marshal(query.Examples[0].SaveModel)
			require.NoError(t, err)
			require.JSONEq(t, `{"rows":10}`, string(saved))
		}
	}
	require.Equal(t, map[string]bool{
		"testapp-app":                        true,
		"testapp.ext.grafana.app":            true,
		"testapp-app.datasource.grafana.app": true,
	}, groups)
}

// TestLegacyPluginManifest demonstrates explicitly configuring the same runner
// with a manifest converted from a legacy app plugin.json.
func TestLegacyPluginManifest(t *testing.T) {
	config := newConfig(t)
	legacy, err := os.ReadFile("testdata/plugin.json")
	require.NoError(t, err)
	manifest, err := manifestio.FromPluginJSON(bytes.NewReader(legacy))
	require.NoError(t, err)
	require.NoError(t, manifestio.ValidatePluginJSON(manifest, bytes.NewReader(legacy)))
	manifest.Runnables = config.Manifest.Runnables
	config.Manifest = manifest
	require.NoError(t, config.Manifest.Validate())
	require.Len(t, config.Runnables, len(config.Manifest.Runnables))
	for i, runner := range config.Runnables {
		require.Equal(t, config.Manifest.Runnables[i].Target, runner.Target())
	}
	require.Equal(t, "testapp-app", config.Manifest.APIs[0].Group)
	require.Contains(t, config.Manifest.APIs[0].Kinds, "Settings")
	require.Equal(t, "app", config.Manifest.APIs[0].Kinds["Settings"].Resource)
	require.Equal(t, "dashboards:read", config.Manifest.Access.Permissions[0].Action)
}

func TestOperatorStateByKind(t *testing.T) {
	group := manifestdata.PluginManifest().APIs[0]
	require.Equal(t, "testapp-app", group.Group)
	for _, version := range []string{"v1", "v1alpha1"} {
		schema := group.Kinds["Widget"].Versions[version].Schema
		require.Contains(t, schema.AsOpenAPI3SchemasMap(), "OperatorState")
		status, ok := schema.AsOpenAPI3SchemasMap()["status"].(map[string]any)
		require.True(t, ok)
		require.Contains(t, status["properties"], "operatorStates")
		require.Contains(t, status["properties"], "additionalFields")
		if version == "v1" {
			require.Contains(t, status["properties"], "observedGeneration")
		}
	}
	for _, kind := range []string{"WidgetPreset", "Settings"} {
		schema := group.Kinds[kind].Versions["v1"].Schema
		require.NotContains(t, schema.AsOpenAPI3SchemasMap(), "OperatorState")
		require.NotContains(t, schema.AsOpenAPI3SchemasMap(), "status")
	}
}

func TestPluginManifest(t *testing.T) {
	local := manifestdata.PluginManifest()
	require.NoError(t, local.Validate())
	disk, err := manifestio.Load("../plugin.api.json")
	require.NoError(t, err)
	localJSON, err := json.Marshal(local)
	require.NoError(t, err)
	diskJSON, err := json.Marshal(disk)
	require.NoError(t, err)
	require.JSONEq(t, string(diskJSON), string(localJSON))
	var extension int
	for i, api := range local.APIs {
		if api.Group == "testapp.ext.grafana.app" {
			extension = i
		}
	}
	require.Equal(t, "v1alpha1", local.APIs[extension].Versions[0].Rewrite)
	var imported bool
	for _, version := range local.APIs[extension].Versions {
		if version.Name == "v1alpha1" {
			op := version.OpenAPI.Paths["/greet/{person}"].Get
			require.Equal(t, "greetPerson", op.OperationId)
			require.Equal(t, "greetings", op.Extensions[sdkroutes.ExtensionAuthzResource])
			require.Equal(t, "get", op.Extensions[sdkroutes.ExtensionAuthzVerb])
			schema, ok := version.OpenAPI.Components.Schemas["greeting.Greeting"]
			require.True(t, ok)
			require.Equal(t, []string{"message"}, schema.Required)
			require.ElementsMatch(t, []string{"string"}, schema.Properties["message"].Type)
			imported = true
		}
	}
	require.True(t, imported)

	require.False(t, local.APIs[extension].Versions[0].Served)
	local.APIs[extension].Versions[0].Rewrite = "changed"
	local.Runnables[0].Description = "changed"
	local.Roles.Declare = map[string]sdkmanifest.Role{"changed": {}}
	for i := range local.APIs[extension].Versions {
		version := &local.APIs[extension].Versions[i]
		for _, path := range version.OpenAPI.Paths {
			if path.Get != nil {
				path.Get.Summary = "changed"
			}
		}
	}
	for _, def := range local.APIs[0].Kinds {
		for _, kind := range def.Versions {
			if kind.Schema != nil {
				kind.Schema.AsOpenAPI3SchemasMap()["changed"] = true
			}
		}
	}

	again := manifestdata.PluginManifest()
	require.Equal(t, "v1alpha1", again.APIs[extension].Versions[0].Rewrite)
	againJSON, err := json.Marshal(again)
	require.NoError(t, err)
	require.JSONEq(t, string(diskJSON), string(againJSON))
}

func TestKindCapabilities(t *testing.T) {
	widget := manifestdata.PluginManifest().APIs[0].Kinds["Widget"]
	require.Equal(t, "apps", widget.Capabilities.UI.Icon)
	require.Equal(t, 1, widget.Capabilities.Embed.ReembedVersion)
	require.Len(t, widget.Versions, 2)
	for _, version := range widget.Versions {
		require.Equal(t, "spec.title", version.Embed.Fields[0].Path)
	}
}

// The host consumes route authz requirements; role grants name the same permission.
func TestWidgetRouteAuthorizationDeclaration(t *testing.T) {
	manifest := manifestdata.PluginManifest()
	reader := manifest.Roles.Declare["testapp-app:reader"]
	require.Contains(t, reader.Kinds, sdkmanifest.RoleKind{Group: "testapp-app", Kind: "Widget", PermissionSet: new("viewer")})
	var found bool
	for _, group := range manifest.APIs {
		if group.Group != "testapp-app" {
			continue
		}
		for _, version := range group.Versions {
			if version.Name != "v1" {
				continue
			}
			parsed, problems := sdkroutes.Parse(group, version.Name, sdkroutes.Options{})
			require.Empty(t, problems)
			for _, route := range parsed {
				if route.Operations.Get == nil || route.Operations.Get.OperationId != "describeWidget" {
					continue
				}
				check, ok := route.Authz["GET"]
				require.True(t, ok)
				require.Equal(t, "widgets", check.Resource)
				require.Equal(t, "describe", route.Subresource)
				require.Empty(t, check.Subresource)
				require.Equal(t, "get", check.Verb)
				found = true
			}
		}
	}
	require.True(t, found, "the declared route must carry the permission granted to the reader role")
}

func TestWidgetDiscovery(t *testing.T) {
	m := manifestdata.PluginManifest()
	response, err := appv1alpha1.NewKindDefinition(m, "testapp-app", "Widget")
	require.NoError(t, err)
	require.Equal(t, m.ID, response.Spec.Plugin)
	require.Equal(t, "testapp-app", response.Spec.Group)
	require.Equal(t, "Widget", response.Spec.Kind)
	require.Contains(t, response.Spec.Versions, "v1")
	require.Contains(t, response.Spec.Versions, "v1alpha1")
	require.NotNil(t, response.Spec.Hooks)
	require.Contains(t, response.Spec.Versions["v1"].Routes, "/describe")

	var written bytes.Buffer
	require.NoError(t, manifestio.Write(&written, m))
	var doc struct {
		Spec struct {
			APIs []struct {
				Group string                    `json:"group"`
				Kinds map[string]map[string]any `json:"kinds"`
			} `json:"apis"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(written.Bytes(), &doc))
	for _, api := range doc.Spec.APIs {
		if api.Group == response.Spec.Group {
			want := api.Kinds["Widget"]
			require.NotNil(t, want)
			require.NotContains(t, want, "plugin")
			require.NotContains(t, want, "group")
			require.NotContains(t, want, "kind")
			want["plugin"], want["group"], want["kind"] = m.ID, api.Group, "Widget"
			got, err := json.Marshal(response.Spec)
			require.NoError(t, err)
			expected, err := json.Marshal(want)
			require.NoError(t, err)
			require.JSONEq(t, string(expected), string(got))
			return
		}
	}
	t.Fatal("missing Widget API group")
}
