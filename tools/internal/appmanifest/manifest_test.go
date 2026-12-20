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
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

func migrationManifest() sdkapp.PluginManifest {
	return sdkapp.PluginManifest{
		ID: "test-app", Title: "Test", Version: "1.2.3", Server: true,
		Runnables: []sdkapp.Runnable{{Target: "watcher", Description: "Watch things"}},
		Access:    sdkapp.PluginAccess{Permissions: []sdkapp.Permission{{Action: "plugins.app:access", Scope: "plugins:id:test-app"}}},
		APIs: []sdkapp.GroupDefinition{
			{Group: "first.ext.grafana.app", PreferredVersion: "v1", Versions: []sdkapp.ManifestVersion{{Name: "v1", Served: true}, {Name: "v0alpha1", Rewrite: "v1"}}},
			{Group: "second.ext.grafana.app", PreferredVersion: "v2", Versions: []sdkapp.ManifestVersion{{Name: "v2", Served: true}}},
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
	require.NoError(t, plugin.WritePluginManifest(original, &native))
	require.NotContains(t, native.String(), `"kind": "AppManifest"`)
	require.Equal(t, 3, strings.Count(native.String(), `"kind": "GroupDefinition"`))
	loaded, err := plugin.ReadPluginManifest(bytes.NewReader(native.Bytes()))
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
	properties := sdkapp.PluginManifest{ID: original.ID, Title: original.Title, Server: true, Runnables: original.Runnables}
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

func TestAppManifestImportIsAtomic(t *testing.T) {
	original := migrationManifest()
	legacy, err := appcompat.ExportAppManifests(original)
	require.NoError(t, err)
	properties := sdkapp.PluginManifest{ID: original.ID}
	for _, readers := range [][]jsontext.Value{
		{legacy[0], legacy[0]},
		{legacy[0], jsontext.Value(`{"kind":"AppManifest","apiVersion":"apps.grafana.app/v1alpha1","spec":{}}`)},
	} {
		got, err := appcompat.ImportAppManifests(properties, bytes.NewReader(readers[0]), bytes.NewReader(readers[1]))
		require.Error(t, err)
		require.Equal(t, sdkapp.PluginManifest{}, got)
		require.Empty(t, properties.APIs)
	}
	_, err = appcompat.ImportAppManifests(original, bytes.NewReader(legacy[0]))
	require.ErrorContains(t, err, "duplicate group")
	require.Len(t, original.APIs, 3)
}

func TestZeroAPIManifestExport(t *testing.T) {
	// An app plugin declares its Settings kind, so only a datasource plugin has no APIs.
	manifest := sdkapp.PluginManifest{ID: "test-datasource", Runnables: []sdkapp.Runnable{{Target: "watcher"}}}
	documents, err := appcompat.ExportAppManifests(manifest)
	require.NoError(t, err)
	require.Empty(t, documents)
	var native bytes.Buffer
	require.NoError(t, plugin.WritePluginManifest(manifest, &native))
	loaded, err := plugin.ReadPluginManifest(&native)
	require.NoError(t, err)
	require.Empty(t, loaded.APIs)
	require.Equal(t, manifest.Runnables, loaded.Runnables)
}

func TestGroupDefinitionVersionSelection(t *testing.T) {
	var native bytes.Buffer
	require.NoError(t, plugin.WritePluginManifest(migrationManifest(), &native))
	raw := native.String()
	// Change only the nested definition's format version, not the PluginManifest's.
	raw = strings.Replace(raw, `"apiVersion": "app.grafana.app/v1alpha1"`, `"apiVersion": "app.grafana.app/v99"`, 2)
	raw = strings.Replace(raw, `"apiVersion": "app.grafana.app/v99"`, `"apiVersion": "app.grafana.app/v1alpha1"`, 1)
	_, err := plugin.ReadPluginManifest(strings.NewReader(raw))
	require.ErrorContains(t, err, `unsupported GroupDefinition apiVersion "app.grafana.app/v99"`)
}

func TestImportDefaultsPreferredToConcreteVersion(t *testing.T) {
	raw := `{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"test-app","group":"test-app","versions":[{"name":"v1","served":true,"kinds":[` + appcompat.LegacySettingsKind + `]},{"name":"v0alpha1","rewrite":"v1"}]}}`
	manifest, err := appcompat.ImportAppManifests(sdkapp.PluginManifest{ID: "test-app"}, strings.NewReader(raw))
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
			manifest, err := appcompat.ImportAppManifests(sdkapp.PluginManifest{ID: "test-app"}, strings.NewReader(raw))
			require.Error(t, err)
			require.Empty(t, manifest.ID)
		})
	}
}

// bookmarkPlugin returns the plugin properties for testdata/bookmark.json, with the Settings
// kind the AppManifest does not declare.
func bookmarkPlugin() sdkapp.PluginManifest {
	return sdkapp.PluginManifest{ID: "example-bookmark-app", APIs: []sdkapp.GroupDefinition{appcompat.SettingsAPI("example-bookmark-app")}}
}

func TestImportAppExamplesBookmark(t *testing.T) {
	raw, err := os.ReadFile("testdata/bookmark.json")
	require.NoError(t, err)
	manifest, err := appcompat.ImportAppManifests(bookmarkPlugin(), bytes.NewReader(raw))
	require.NoError(t, err)
	require.Len(t, manifest.APIs, 2)
	api := manifest.APIs[1]
	require.Equal(t, "examplebookmarkapp.ext.grafana.app", api.Group)
	require.Equal(t, "Bookmark", api.Versions[0].Kinds[0].Kind)
	require.Equal(t, "Namespaced", api.Versions[0].Kinds[0].Scope)
	require.Equal(t, new(false), api.Versions[0].Kinds[0].FolderScoped)
	require.Len(t, manifest.Roles.Declare, 3)
	require.Equal(t, api.Group, manifest.Roles.Declare["example-bookmark-app:reader"].Kinds[0].Group)
	documents, err := appcompat.ExportAppManifests(manifest)
	require.NoError(t, err)
	require.Len(t, documents, 2)
	restored, err := appcompat.ImportAppManifests(sdkapp.PluginManifest{ID: manifest.ID}, bytes.NewReader(documents[0]), bytes.NewReader(documents[1]))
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
	properties := sdkapp.PluginManifest{ID: "test-app"}
	result, err := appcompat.ImportAppManifests(properties, bytes.NewReader(documents[0]), nil)
	require.ErrorContains(t, err, "AppManifest[1]: reader is nil")
	require.Equal(t, sdkapp.PluginManifest{}, result)
	require.Empty(t, properties.APIs)
}
