package appmanifest_test

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"strings"
	"testing"

	appcompat "github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/appmanifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func migrationManifest() sdkmanifest.PluginManifest {
	return sdkmanifest.PluginManifest{
		ID: "test-app", Title: "Test", Version: "1.2.3", Server: true,
		Runnables: []sdkmanifest.Runnable{{Target: "watcher", Description: "Watch things"}},
		Access:    sdkmanifest.PluginAccess{Permissions: []sdkmanifest.Permission{{Action: "plugins.app:access", Scope: "plugins:id:test-app"}}},
		APIs: []sdkmanifest.GroupDefinition{
			{Group: "first.ext.grafana.app", PreferredVersion: "v1", Versions: []sdkmanifest.VersionDefinition{{Name: "v1", Served: true}, {Name: "v0alpha1", Rewrite: "v1"}}},
			{Group: "second.ext.grafana.app", PreferredVersion: "v2", Versions: []sdkmanifest.VersionDefinition{{Name: "v2", Served: true}}},
			appcompat.SettingsAPI("test-app"),
		},
	}
}

func TestPluginManifestNativeAndLegacyConversion(t *testing.T) {
	original := migrationManifest()
	original.APIs[0].Versions[0].OpenAPI.Paths = map[string]spec3.PathProps{
		"/large": {Get: &spec3.Operation{Extensions: spec.Extensions{"x-number": jsonv1.Number("9007199254740993")}}},
	}
	var native bytes.Buffer
	require.NoError(t, manifestio.Write(&native, original))
	require.NotContains(t, native.String(), `"kind": "AppManifest"`)
	require.NotContains(t, native.String(), `"kind": "GroupDefinition"`)
	loaded, err := manifestio.Read(bytes.NewReader(native.Bytes()))
	require.NoError(t, err)
	require.Equal(t, original.ID, loaded.ID)
	require.Equal(t, original.Runnables, loaded.Runnables)
	require.Equal(t, original.Access.Permissions, loaded.Access.Permissions)
	require.Equal(t, "v1", loaded.APIs[0].Versions[1].Rewrite)

	legacy, err := appcompat.ExportAppManifests(original)
	require.NoError(t, err)
	require.Len(t, legacy, 3)
	require.Contains(t, string(legacy[0]), `"x-number":9007199254740993`)
	for i, document := range legacy {
		var envelope struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
			Spec       struct {
				Group          string `json:"group"`
				AppName        string `json:"appName"`
				AppDisplayName string `json:"appDisplayName"`
			} `json:"spec"`
		}
		require.NoError(t, json.Unmarshal(document, &envelope))
		require.Equal(t, "apps.grafana.app/v1alpha2", envelope.APIVersion)
		require.Equal(t, "AppManifest", envelope.Kind)
		require.Equal(t, original.APIs[i].Group, envelope.Spec.Group)
		require.Equal(t, original.ID, envelope.Spec.AppName)
		require.Equal(t, original.Title, envelope.Spec.AppDisplayName)
		require.NotContains(t, string(document), "watcher")
		require.NotContains(t, string(document), "plugins.app:access")
	}
	properties := sdkmanifest.PluginManifest{ID: original.ID, Title: original.Title, Server: true, Runnables: original.Runnables}
	restored, err := appcompat.ImportAppManifests(properties, bytes.NewReader(legacy[0]), bytes.NewReader(legacy[1]), bytes.NewReader(legacy[2]))
	require.NoError(t, err)
	require.Empty(t, properties.APIs)
	require.Equal(t, jsonv1.Number("9007199254740993"), restored.APIs[0].Versions[0].OpenAPI.Paths["/large"].Get.Extensions["x-number"])
	require.Len(t, restored.APIs, 3)
	require.Equal(t, properties.Runnables, restored.Runnables)
	require.Empty(t, restored.Access.Permissions) // Plugin-only data is not encoded in AppManifest.
	roundTrip, err := appcompat.ExportAppManifests(restored)
	require.NoError(t, err)
	require.Equal(t, legacy, roundTrip)
	restored.Runnables[0].Description = "Changed"
	require.Equal(t, "Watch things", properties.Runnables[0].Description)
}

func TestMixedRoutesSurviveAppManifestRoundTrip(t *testing.T) {
	original := migrationManifest()
	group := &original.APIs[0]
	group.Versions[0].OpenAPI.Paths = map[string]spec3.PathProps{
		"/hello": {Get: &spec3.Operation{OperationId: "hello"}},
	}
	group.Kinds = map[string]sdkmanifest.KindDefinition{
		"Widget": {Resource: "widgets", Plural: "Widgets", Versions: map[string]sdkmanifest.VersionedKindDefinition{
			"v1": {Routes: map[string]spec3.PathProps{"/describe": {Get: &spec3.Operation{OperationId: "describeWidget"}}}},
		}},
		"Global": {Resource: "globals", Plural: "Globals", ClusterScoped: &sdkmanifest.ClusterScopedKind{}, Versions: map[string]sdkmanifest.VersionedKindDefinition{
			"v1": {Routes: map[string]spec3.PathProps{"/inspect": {Post: &spec3.Operation{OperationId: "inspectGlobal"}}}},
		}},
	}

	documents, err := appcompat.ExportAppManifests(original)
	require.NoError(t, err)
	require.Len(t, group.Versions[0].OpenAPI.Paths, 1)
	require.Contains(t, group.Kinds["Widget"].Versions["v1"].Routes, "/describe")

	base := sdkmanifest.PluginManifest{ID: original.ID, Server: true, APIs: []sdkmanifest.GroupDefinition{appcompat.SettingsAPI(original.ID)}}
	restored, err := appcompat.ImportAppManifests(base, bytes.NewReader(documents[0]))
	require.NoError(t, err)
	paths := restored.APIs[1].Versions[0].OpenAPI.Paths
	require.Len(t, paths, 3)
	require.Equal(t, "hello", paths["/hello"].Get.OperationId)
	require.Equal(t, "describeWidget", paths["/namespaces/{namespace}/widgets/{name}/describe"].Get.OperationId)
	require.Equal(t, "inspectGlobal", paths["/globals/{name}/inspect"].Post.OperationId)
	require.Equal(t, 1, bytes.Count(documents[0], []byte("describeWidget")))
}

func TestAppManifestImportIsAtomic(t *testing.T) {
	original := migrationManifest()
	legacy, err := appcompat.ExportAppManifests(original)
	require.NoError(t, err)
	properties := sdkmanifest.PluginManifest{ID: original.ID}
	for _, readers := range [][]jsontext.Value{
		{legacy[0], legacy[0]},
		{legacy[0], jsontext.Value(`{"kind":"AppManifest","apiVersion":"apps.grafana.app/v1alpha1","spec":{}}`)},
	} {
		got, err := appcompat.ImportAppManifests(properties, bytes.NewReader(readers[0]), bytes.NewReader(readers[1]))
		require.Error(t, err)
		require.Equal(t, sdkmanifest.PluginManifest{}, got)
		require.Empty(t, properties.APIs)
	}
	_, err = appcompat.ImportAppManifests(original, bytes.NewReader(legacy[0]))
	require.ErrorContains(t, err, "duplicate group")
	require.Len(t, original.APIs, 3)
}

func TestZeroAPIManifestExport(t *testing.T) {
	// An app plugin declares its Settings kind, so only a datasource plugin has no APIs.
	manifest := sdkmanifest.PluginManifest{ID: "test-datasource", Runnables: []sdkmanifest.Runnable{{Target: "watcher"}}}
	documents, err := appcompat.ExportAppManifests(manifest)
	require.NoError(t, err)
	require.Empty(t, documents)
	var native bytes.Buffer
	require.NoError(t, manifestio.Write(&native, manifest))
	loaded, err := manifestio.Read(&native)
	require.NoError(t, err)
	require.Empty(t, loaded.APIs)
	require.Equal(t, manifest.Runnables, loaded.Runnables)
}

func TestPluginManifestVersionSelection(t *testing.T) {
	var native bytes.Buffer
	require.NoError(t, manifestio.Write(&native, migrationManifest()))
	require.Equal(t, 1, strings.Count(native.String(), `"apiVersion": "app.grafana.app/v1alpha1"`))
	raw := strings.Replace(native.String(), `"apiVersion": "app.grafana.app/v1alpha1"`, `"apiVersion": "app.grafana.app/v99"`, 1)
	_, err := manifestio.Read(strings.NewReader(raw))
	require.ErrorContains(t, err, `unsupported PluginManifest apiVersion "app.grafana.app/v99"`)
}

func TestImportDefaultsPreferredToConcreteVersion(t *testing.T) {
	raw := `{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"test-app","group":"test-app","versions":[{"name":"v1","served":true,"kinds":[` + appcompat.LegacySettingsKind + `]},{"name":"v0alpha1","rewrite":"v1"}]}}`
	manifest, err := appcompat.ImportAppManifests(sdkmanifest.PluginManifest{ID: "test-app"}, strings.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, "v1", manifest.APIs[0].PreferredVersion)
	require.Equal(t, "v1", manifest.APIs[0].Versions[1].Rewrite)
}

func TestImportRejectsLossyDeclarations(t *testing.T) {
	for name, spec := range map[string]string{
		"unknown role field": `"roles":{"reader":{"title":"Reader","description":"Read","unknownGrant":true}}`,
		"unknown field":      `"unknownCapability":true`,
		"conflicting grant":  `"roles":{"reader":{"title":"Reader","description":"Read","kinds":[{"kind":"Widget","permissionSet":"viewer","verbs":["delete"]}]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			raw := `{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"test-app","group":"test-app","versions":[],` + spec + `}}`
			manifest, err := appcompat.ImportAppManifests(sdkmanifest.PluginManifest{ID: "test-app"}, strings.NewReader(raw))
			require.Error(t, err)
			require.Empty(t, manifest.ID)
		})
	}
}

// bookmarkPlugin returns the plugin properties for testdata/bookmark.json, with the Settings
// kind the AppManifest does not declare.
func bookmarkPlugin() sdkmanifest.PluginManifest {
	return sdkmanifest.PluginManifest{ID: "example-bookmark-app", APIs: []sdkmanifest.GroupDefinition{appcompat.SettingsAPI("example-bookmark-app")}}
}

func TestImportAppExamplesBookmark(t *testing.T) {
	raw, err := os.ReadFile("testdata/bookmark.json")
	require.NoError(t, err)
	manifest, err := appcompat.ImportAppManifests(bookmarkPlugin(), bytes.NewReader(raw))
	require.NoError(t, err)
	require.Len(t, manifest.APIs, 2)
	api := manifest.APIs[1]
	require.Equal(t, "examplebookmarkapp.ext.grafana.app", api.Group)
	require.Contains(t, api.Kinds, "Bookmark")
	require.Nil(t, api.Kinds["Bookmark"].ClusterScoped)
	require.Equal(t, new(false), api.Kinds["Bookmark"].FolderScoped)
	require.Len(t, manifest.Roles.Declare, 3)
	require.Equal(t, api.Group, manifest.Roles.Declare["example-bookmark-app:reader"].Kinds[0].Group)
	documents, err := appcompat.ExportAppManifests(manifest)
	require.NoError(t, err)
	require.Len(t, documents, 2)
	restored, err := appcompat.ImportAppManifests(sdkmanifest.PluginManifest{ID: manifest.ID}, bytes.NewReader(documents[0]), bytes.NewReader(documents[1]))
	require.NoError(t, err)
	require.Equal(t, manifest, restored)
}

func TestExportIsDeterministic(t *testing.T) {
	raw, err := os.ReadFile("testdata/bookmark.json")
	require.NoError(t, err)
	manifest, err := appcompat.ImportAppManifests(bookmarkPlugin(), bytes.NewReader(raw))
	require.NoError(t, err)
	first, err := appcompat.ExportAppManifests(manifest)
	require.NoError(t, err)
	for range 32 {
		next, err := appcompat.ExportAppManifests(manifest)
		require.NoError(t, err)
		require.Len(t, next, len(first))
		for i := range first {
			require.Equal(t, string(first[i]), string(next[i]), "unchanged declarations must produce identical generated files")
		}
	}
}

func TestImportRejectsNilReader(t *testing.T) {
	documents, err := appcompat.ExportAppManifests(migrationManifest())
	require.NoError(t, err)
	properties := sdkmanifest.PluginManifest{ID: "test-app"}
	result, err := appcompat.ImportAppManifests(properties, bytes.NewReader(documents[0]), nil)
	require.ErrorContains(t, err, "AppManifest[1]: reader is nil")
	require.Equal(t, sdkmanifest.PluginManifest{}, result)
	require.Empty(t, properties.APIs)
}

func TestImportKindsWithoutSchemas(t *testing.T) {
	widget := func(schemas string) string {
		return `{"kind":"Widget","plural":"Widgets","scope":"Namespaced"` + schemas + `}`
	}
	for name, schemas := range map[string]string{
		"none":  ``,
		"empty": `,"schemas":{}`,
		// The default schema, as an app-sdk manifest spells it, is read as no schema.
		"default": `,"schemas":{"Widget":{"type":"object","required":["spec"],"properties":{"spec":{"type":"object","additionalProperties":true}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			raw := `{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"test-app","group":"test-app","versions":[{"name":"v1","served":true,"kinds":[` + appcompat.LegacySettingsKind + `,` + widget(schemas) + `]}]}}`
			manifest, err := appcompat.ImportAppManifests(sdkmanifest.PluginManifest{ID: "test-app"}, strings.NewReader(raw))
			require.NoError(t, err)
			version := manifest.APIs[0].Kinds["Widget"].Versions["v1"]
			require.Nil(t, version.Schema)

			// app-sdk requires a schema: the export writes the default, which reads back as none.
			docs, err := appcompat.ExportAppManifests(manifest)
			require.NoError(t, err)
			require.Len(t, docs, 1)
			var doc struct {
				Spec struct {
					Versions []struct {
						Kinds []struct {
							Kind    string         `json:"kind"`
							Schemas map[string]any `json:"schemas"`
						} `json:"kinds"`
					} `json:"versions"`
				} `json:"spec"`
			}
			require.NoError(t, json.Unmarshal(docs[0], &doc))
			var exported map[string]any
			for _, k := range doc.Spec.Versions[0].Kinds {
				if k.Kind == "Widget" {
					exported = k.Schemas
				}
			}
			want, err := json.Marshal(sdkmanifest.DefaultSchema("Widget").AsOpenAPI3SchemasMap())
			require.NoError(t, err)
			got, err := json.Marshal(exported)
			require.NoError(t, err)
			require.JSONEq(t, string(want), string(got))
			again, err := appcompat.ImportAppManifests(sdkmanifest.PluginManifest{ID: "test-app"}, bytes.NewReader(docs[0]))
			require.NoError(t, err)
			require.Nil(t, again.APIs[0].Kinds["Widget"].Versions["v1"].Schema)
		})
	}
	raw := `{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"test-app","group":"test-app","versions":[{"name":"v1","served":true,"kinds":[` + appcompat.LegacySettingsKind + `,` + widget(`,"schemas":{"Widget":{"type":"object"}}`) + `]}]}}`
	_, err := appcompat.ImportAppManifests(sdkmanifest.PluginManifest{ID: "test-app"}, strings.NewReader(raw))
	require.ErrorContains(t, err, `schema "Widget" must have a spec property`)
}
