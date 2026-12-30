package openapi

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	v1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
)

func TestServedVersionsPreferredInMiddle(t *testing.T) {
	manifest := &sdkmanifest.GroupDefinition{
		Group:            "example.ext.grafana.app",
		PreferredVersion: "v2",
		Versions: []sdkmanifest.VersionDefinition{
			{Name: "v1", Served: true},
			{Name: "v2", Served: true},
			{Name: "v3", Served: true},
			{Name: "v4"},
		},
	}
	require.Equal(t, []string{"v2", "v1", "v3"}, ServedVersions(manifest))
	doc, err := Build(manifest, "", BuildOptions{})
	require.NoError(t, err)
	require.Equal(t, "example.ext.grafana.app/v2", doc.Info.Title)
}

func TestBuildMatchesGrafana(t *testing.T) {
	for _, name := range []string{"testapp", "cluster", "dashboard"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile("testdata/served/" + name + "-manifest.json") // #nosec G304 -- fixed fixture names above
			require.NoError(t, err)
			var manifest v1alpha1.PluginManifest
			require.NoError(t, json.Unmarshal(raw, &manifest))
			data, err := manifest.Spec.Apis[0].ToGroupDefinition()
			require.NoError(t, err)
			before, err := json.Marshal(data, json.Deterministic(true))
			require.NoError(t, err)
			version := ""
			if name == "testapp" {
				version = "v1"
			}
			doc, err := Build(&data, version, BuildOptions{BuildVersion: "13.4.0-local", PluginID: manifest.Spec.Id})
			require.NoError(t, err)
			got, err := json.Marshal(doc, json.Deterministic(true))
			require.NoError(t, err)
			_, err = openapi3.NewLoader().LoadFromData(got)
			require.NoError(t, err)
			expected := name
			if name == "testapp" {
				expected = "testapp-v1"
			}
			want, err := os.ReadFile("testdata/served/" + expected + ".json") // #nosec G304 -- fixed fixture names above
			require.NoError(t, err)
			require.JSONEq(t, string(want), string(got))
			after, err := json.Marshal(data, json.Deterministic(true))
			require.NoError(t, err)
			require.Equal(t, string(before), string(after), "Build must not mutate the manifest")
		})
	}
}

func TestBuildValidation(t *testing.T) {
	_, err := Build(nil, "", BuildOptions{})
	require.ErrorContains(t, err, "manifest is required")
	manifest := smallServedManifest(t)
	_, err = Build(&manifest, "v9", BuildOptions{})
	require.ErrorContains(t, err, "does not serve")
	manifest.Versions[0].Served = false
	manifest.PreferredVersion = ""
	_, err = Build(&manifest, "", BuildOptions{})
	require.ErrorContains(t, err, "no served versions")
}

func TestBuildRejectsUnresolvedReferences(t *testing.T) {
	manifest := routesOnlyManifest(t)
	delete(manifest.Versions[0].OpenAPI.Components.Schemas, "Hello")
	_, err := Build(&manifest, "v1", BuildOptions{})
	require.ErrorContains(t, err, "resolve served OpenAPI references")
}

// Small in-memory inputs cover variations that do not need a full Grafana snapshot.
func smallServedManifest(t *testing.T) sdkmanifest.GroupDefinition {
	t.Helper()
	var spec v1alpha1.PluginManifestGroupDefinition
	require.NoError(t, json.Unmarshal([]byte(`{"group":"example.grafana.app","versions":[{"name":"v1","served":true}],"preferredVersion":"v1","kinds":{"Widget":{"resource":"widgets","versions":{"v1":{"schemas":{"Widget":{"type":"object","properties":{"spec":{"type":"object"}}}}}}}}}`), &spec))
	manifest, err := spec.ToGroupDefinition()
	require.NoError(t, err)
	return manifest
}

func routesOnlyManifest(t *testing.T) sdkmanifest.GroupDefinition {
	t.Helper()
	manifest := smallServedManifest(t)
	version := &manifest.Versions[0]

	manifest.Kinds = nil
	require.NoError(t, json.Unmarshal([]byte(`{
  "paths":{"/namespaces/{namespace}/hello":{"get":{
   "operationId":"hello","responses":{"200":{"description":"OK","content":{
    "application/json":{"schema":{"$ref":"#/components/schemas/Hello"}}
   }}}
  }}},
  "components":{"schemas":{"Hello":{"type":"object","properties":{"message":{"type":"string"}}}}}
 }`), &version.OpenAPI))
	return manifest
}

func buildFocusedDocument(t *testing.T, manifest sdkmanifest.GroupDefinition) *spec3.OpenAPI {
	t.Helper()
	before, err := json.Marshal(manifest, json.Deterministic(true))
	require.NoError(t, err)
	doc, err := Build(&manifest, "v1", BuildOptions{})
	require.NoError(t, err)
	raw, err := json.Marshal(doc)
	require.NoError(t, err)
	_, err = openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err, "all schema references must resolve")
	after, err := json.Marshal(manifest, json.Deterministic(true))
	require.NoError(t, err)
	require.Equal(t, string(before), string(after), "Build must not mutate its input")
	return doc
}

func TestBuildEndpointOptOuts(t *testing.T) {
	raw, err := os.ReadFile("testdata/served/dashboard-manifest.json")
	require.NoError(t, err)
	var object v1alpha1.PluginManifest
	require.NoError(t, json.Unmarshal(raw, &object))
	for _, endpoint := range []string{"search", "trash", "hybrid", "keys"} {
		t.Run(endpoint, func(t *testing.T) {
			manifest, err := object.Spec.Apis[0].ToGroupDefinition()
			require.NoError(t, err)
			kind := manifest.Kinds["Dashboard"]
			switch endpoint {
			case "search":
				kind.Capabilities.Search.Endpoint = new(false)
			case "trash":
				kind.Capabilities.Search.Trash = new(false)
			case "hybrid":
				kind.Capabilities.Search.Hybrid = new(false)
			case "keys":
				kind.Capabilities.Storage = &sdkmanifest.Storage{ListKeys: new(false)}
			}
			manifest.Kinds["Dashboard"] = kind
			doc := buildFocusedDocument(t, manifest)
			root := "/apis/dashboard.grafana.app/v1/"
			for name, path := range map[string]string{"search": "search", "trash": "trash", "hybrid": "search/hybrid"} {
				_, exists := doc.Paths.Paths[root+"namespaces/{namespace}/dashboards/"+path]
				require.Equal(t, name != endpoint, exists, path)
			}
			require.NotContains(t, doc.Paths.Paths, root+"namespaces/{namespace}/dashboards/list-keys", "list-keys is cluster scoped only")
			_, exists := doc.Paths.Paths[root+"dashboards/list-keys"]
			require.Equal(t, endpoint != "keys", exists, "cluster list-keys")
			require.Contains(t, doc.Paths.Paths, root+"namespaces/{namespace}/dashboards/{name}")
		})
	}
}

func TestBuildWithoutStatus(t *testing.T) {
	doc := buildFocusedDocument(t, smallServedManifest(t))
	root := "/apis/example.grafana.app/v1/namespaces/{namespace}/widgets/{name}"
	require.Contains(t, doc.Paths.Paths, root)
	require.NotContains(t, doc.Paths.Paths, root+"/status")
}

func TestBuildRoutesOnly(t *testing.T) {
	doc := buildFocusedDocument(t, routesOnlyManifest(t))
	require.Len(t, doc.Paths.Paths, 1, "no discovery or resource routes")
	route := doc.Paths.Paths["/apis/example.grafana.app/v1/namespaces/{namespace}/hello"]
	require.NotNil(t, route)
	require.Equal(t, "hello", route.Get.OperationId)
	require.Len(t, route.Get.Parameters, 1)
	require.Equal(t, "namespace", route.Get.Parameters[0].Name)
	require.True(t, route.Get.Parameters[0].Required)
	require.Equal(t, "#/components/schemas/Hello", route.Get.Responses.StatusCodeResponses[200].Content["application/json"].Schema.Ref.String())
	require.Len(t, doc.Components.Schemas, 1)
	require.Equal(t, []string{"string"}, []string(doc.Components.Schemas["Hello"].Properties["message"].Type))
}

func TestBuildKindRoutes(t *testing.T) {
	manifest := smallServedManifest(t)
	version := &manifest.Versions[0]
	modern := routesOnlyManifest(t).Versions[0].OpenAPI
	version.OpenAPI.Paths = map[string]spec3.PathProps{"/hello": modern.Paths["/namespaces/{namespace}/hello"]}
	version.OpenAPI.Components = modern.Components
	k := manifest.Kinds["Widget"].Versions[version.Name]
	require.NoError(t, json.Unmarshal([]byte(`{"reload":{"post":{"operationId":"reload","responses":{"204":{"description":"No content"}}}}}`), &k.Routes))
	manifest.Kinds["Widget"].Versions[version.Name] = k
	doc := buildFocusedDocument(t, manifest)
	root := "/apis/example.grafana.app/v1/"
	require.Equal(t, "hello", doc.Paths.Paths[root+"hello"].Get.OperationId)
	require.Contains(t, doc.Components.Schemas, "Hello")
	reload := doc.Paths.Paths[root+"namespaces/{namespace}/widgets/{name}/reload"]
	require.NotNil(t, reload)
	require.Equal(t, "reload", reload.Post.OperationId)
	require.Equal(t, []string{"Widget"}, reload.Post.Tags)
	require.Len(t, reload.Post.Parameters, 2)
	require.Equal(t, "namespace", reload.Post.Parameters[0].Name)
	require.Equal(t, "name", reload.Post.Parameters[1].Name)
}

func TestBuildSchemaless(t *testing.T) {
	manifest := smallServedManifest(t)
	manifest.Kinds["Widget"].Versions[manifest.Versions[0].Name] = sdkmanifest.VersionedKindDefinition{}
	doc := buildFocusedDocument(t, manifest)
	const name = "example.grafana.app.v1.Widget"
	root := "/apis/example.grafana.app/v1/namespaces/{namespace}/widgets"
	require.Equal(t, "#/components/schemas/"+name+"List", doc.Paths.Paths[root].Get.Responses.StatusCodeResponses[200].Content["application/json"].Schema.Ref.String())
	require.Equal(t, "#/components/schemas/"+name, doc.Paths.Paths[root+"/{name}"].Get.Responses.StatusCodeResponses[200].Content["application/json"].Schema.Ref.String())
	require.NotContains(t, doc.Paths.Paths, root+"/{name}/status")
	widget := doc.Components.Schemas[name]
	require.NotNil(t, widget)
	require.Contains(t, widget.Properties, "metadata")
	require.Contains(t, widget.Required, "spec")
	spec := widget.Properties["spec"]
	require.Equal(t, []string{"object"}, []string(spec.Type))
	require.True(t, spec.AdditionalProperties.Allows)
	for schema := range doc.Components.Schemas {
		require.NotContains(t, schema, "unstructured.Unstructured")
	}
}

func TestBuildPreservesKindVersionSuffix(t *testing.T) {
	for _, schemaless := range []bool{false, true} {
		t.Run(fmt.Sprintf("schemaless=%t", schemaless), func(t *testing.T) {
			manifest := smallServedManifest(t)
			def := manifest.Kinds["Widget"]
			kind := def.Versions[manifest.Versions[0].Name]
			manifest.Versions[0].Name = "v2alpha1"
			manifest.PreferredVersion = "v2alpha1"
			schemas := maps.Clone(kind.SchemaOrDefault("Widget").AsOpenAPI3SchemasMap())
			schemas["ThingV1"] = schemas["Widget"]
			delete(schemas, "Widget")
			var err error
			kind.Schema, err = sdkmanifest.RawSchemaFromMap(schemas, "ThingV1")
			require.NoError(t, err)
			if schemaless {
				kind.Schema = nil
			}
			def.Resource = "things"
			setTestKind(&manifest, "ThingV1", def, kind)
			doc, err := Build(&manifest, "v2alpha1", BuildOptions{})
			require.NoError(t, err)
			path := doc.Paths.Paths["/apis/example.grafana.app/v2alpha1/namespaces/{namespace}/things/{name}"]
			require.NotNil(t, path)
			require.Equal(t, "getThingV1", path.Get.OperationId)
		})
	}
}

func TestBuildWithoutSchemasInJSON(t *testing.T) {
	var wire v1alpha1.PluginManifestGroupDefinition
	require.NoError(t, json.Unmarshal([]byte(`{"group":"example.grafana.app","versions":[{"name":"v1","served":true}],"preferredVersion":"v1","kinds":{
		"Widget":{"resource":"widgets","versions":{"v1":{}}},
		"Gadget":{"resource":"gadgets","versions":{"v1":{"schemas":{"Gadget":{"type":"object","properties":{
			"spec":{"type":"object","properties":{"title":{"type":"string"}}},
			"status":{"type":"object","properties":{"ready":{"type":"boolean"}}}}}}}}}}}`), &wire))
	manifest, err := wire.ToGroupDefinition()
	require.NoError(t, err)
	require.Nil(t, manifest.Kinds["Widget"].Versions["v1"].Schema)
	doc := buildFocusedDocument(t, manifest)

	widget := doc.Components.Schemas["example.grafana.app.v1.Widget"]
	require.NotNil(t, widget)
	require.ElementsMatch(t, []string{"apiVersion", "kind", "metadata", "spec"}, widget.Required)
	require.ElementsMatch(t, []string{"apiVersion", "kind", "metadata", "spec"}, slices.Collect(maps.Keys(widget.Properties)))
	require.Equal(t, []any{map[string]any{"group": "example.grafana.app", "version": "v1", "kind": "Widget"}}, widget.Extensions["x-kubernetes-group-version-kind"])
	require.Contains(t, doc.Components.Schemas, "example.grafana.app.v1.WidgetList")

	// The create example follows the default schema.
	root := "/apis/example.grafana.app/v1/namespaces/{namespace}/"
	create := doc.Paths.Paths[root+"widgets"].Post
	require.NotNil(t, create)
	for _, media := range create.RequestBody.Content {
		example, ok := media.Example.(map[string]any)
		require.True(t, ok)
		require.Equal(t, "example.grafana.app/v1", example["apiVersion"])
		require.Equal(t, map[string]any{}, example["spec"])
	}
	require.NotContains(t, doc.Paths.Paths, root+"widgets/{name}/status")
	require.Contains(t, doc.Paths.Paths, root+"gadgets/{name}/status")
}

func TestBuildRejectsReservedKindNames(t *testing.T) {
	rename := func(m *sdkmanifest.GroupDefinition, from, to string) {
		k := m.Kinds[from]
		v := k.Versions["v1"]
		schemas := v.Schema.AsOpenAPI3SchemasMap()
		schemas[to] = schemas[from]
		delete(schemas, from)
		k.Resource = strings.ToLower(to) + "s"
		delete(m.Kinds, from)
		m.Kinds[to] = k
	}
	for _, tc := range []struct{ kind, want string }{
		{"Status", "registers a type named Status in every group"},
		{"WatchEvent", "registers a type named WatchEvent in every group"},
		{"ListOptions", "registers a type named ListOptions in every group"},
		{"APIGroup", "registers a type named APIGroup in every group"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			m := smallServedManifest(t)
			rename(&m, "Widget", tc.kind)
			_, err := Build(&m, "", BuildOptions{})
			require.ErrorContains(t, err, tc.want)
		})
	}

	t.Run("list of another kind", func(t *testing.T) {
		m := smallServedManifest(t)
		other := smallServedManifest(t)
		rename(&other, "Widget", "WidgetList")
		m.Kinds["WidgetList"] = other.Kinds["WidgetList"]
		_, err := Build(&m, "", BuildOptions{})
		require.ErrorContains(t, err, "kind Widget: its list type WidgetList is also a kind")
	})

	t.Run("other names", func(t *testing.T) {
		m := smallServedManifest(t)
		rename(&m, "Widget", "StatusReport")
		_, err := Build(&m, "", BuildOptions{})
		require.NoError(t, err)
	})
}
