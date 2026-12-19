package app_test

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"testing"

	appcompat "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkapi "github.com/grafana/grafana-plugin-sdk-go/v3/api"
)

func migrationManifest() sdkapi.PluginManifest {
	return sdkapi.PluginManifest{
		ID: "test-app", Name: "Test", Version: "1.2.3", Server: true,
		Runnables:   []sdkapi.Runnable{{Target: "watcher", Description: "Watch things"}},
		Permissions: []sdkapi.Permission{{Action: "plugins.app:access", Scope: "plugins:id:test-app"}},
		APIs: []sdkapi.GroupDefinition{
			{AppName: "first", Group: "first.ext.grafana.app", PreferredVersion: "v1", Versions: []sdkapi.ManifestVersion{{Name: "v1", Served: true}, {Name: "v0alpha1", Rewrite: "v1"}}},
			{AppName: "second", Group: "second.ext.grafana.app", Versions: []sdkapi.ManifestVersion{{Name: "v2", Served: true}}},
		},
	}
}

func TestPluginManifestNativeAndLegacyConversion(t *testing.T) {
	original := migrationManifest()
	original.APIs[0].Versions[0].OpenAPI.Paths = map[string]spec3.PathProps{
		"/large": {Get: &spec3.Operation{VendorExtensible: spec.VendorExtensible{Extensions: spec.Extensions{"x-number": jsonv1.Number("9007199254740993")}}}},
	}
	var native bytes.Buffer
	require.NoError(t, plugin.WritePluginManifest(original, &native))
	require.NotContains(t, native.String(), `"kind": "AppManifest"`)
	require.Equal(t, 2, strings.Count(native.String(), `"kind": "GroupDefinition"`))
	loaded, err := plugin.ReadPluginManifest(bytes.NewReader(native.Bytes()))
	require.NoError(t, err)
	require.Equal(t, original.ID, loaded.ID)
	require.Equal(t, original.Runnables, loaded.Runnables)
	require.Equal(t, original.Permissions, loaded.Permissions)
	require.Equal(t, "v1", loaded.APIs[0].Versions[1].Rewrite)

	legacy, err := appcompat.ExportAppManifests(loaded)
	require.NoError(t, err)
	require.Len(t, legacy, 2)
	require.Contains(t, string(legacy[0]), "9007199254740993")
	for i, document := range legacy {
		var envelope struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
			Spec       struct {
				Group string `json:"group"`
			} `json:"spec"`
		}
		require.NoError(t, json.Unmarshal(document, &envelope))
		require.Equal(t, "apps.grafana.app/v1alpha2", envelope.APIVersion)
		require.Equal(t, "AppManifest", envelope.Kind)
		require.Equal(t, original.APIs[i].Group, envelope.Spec.Group)
		require.NotContains(t, string(document), "watcher")
		require.NotContains(t, string(document), "plugins.app:access")
	}
	properties := sdkapi.PluginManifest{ID: original.ID, Server: true, Runnables: original.Runnables}
	restored, err := appcompat.ImportAppManifests(properties, bytes.NewReader(legacy[0]), bytes.NewReader(legacy[1]))
	require.NoError(t, err)
	require.Empty(t, properties.APIs)
	require.Len(t, restored.APIs, 2)
	require.Equal(t, properties.Runnables, restored.Runnables)
	require.Empty(t, restored.Permissions) // Plugin-only data is not encoded in AppManifest.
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
	properties := sdkapi.PluginManifest{ID: original.ID}
	for _, readers := range [][]jsontext.Value{
		{legacy[0], legacy[0]},
		{legacy[0], jsontext.Value(`{"kind":"AppManifest","apiVersion":"apps.grafana.app/v1alpha1","spec":{}}`)},
	} {
		got, err := appcompat.ImportAppManifests(properties, bytes.NewReader(readers[0]), bytes.NewReader(readers[1]))
		require.Error(t, err)
		require.Equal(t, sdkapi.PluginManifest{}, got)
		require.Empty(t, properties.APIs)
	}
	_, err = appcompat.ImportAppManifests(original, bytes.NewReader(legacy[0]))
	require.ErrorContains(t, err, "duplicate group")
	require.Len(t, original.APIs, 2)
}

func TestZeroAPIManifestExport(t *testing.T) {
	manifest := sdkapi.PluginManifest{ID: "test-app", Runnables: []sdkapi.Runnable{{Target: "watcher"}}}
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
	raw = strings.Replace(raw, `"apiVersion": "api.grafana.app/v1alpha1"`, `"apiVersion": "api.grafana.app/v99"`, 2)
	raw = strings.Replace(raw, `"apiVersion": "api.grafana.app/v99"`, `"apiVersion": "api.grafana.app/v1alpha1"`, 1)
	_, err := plugin.ReadPluginManifest(strings.NewReader(raw))
	require.ErrorContains(t, err, `unsupported GroupDefinition apiVersion "api.grafana.app/v99"`)
}
