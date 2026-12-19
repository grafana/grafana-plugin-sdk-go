package plugin

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

func migrationManifest() Manifest {
	return Manifest{
		ID: "test-app", Name: "Test", Version: "1.2.3", Server: true,
		Runnables:   []ManifestRunnable{{Target: "watcher", Description: "Watch things"}},
		Permissions: []Permission{{Action: "plugins.app:access", Scope: "plugins:id:test-app"}},
		APIs: []app.APIDefinition{
			{AppName: "first", Group: "first.ext.grafana.app", PreferredVersion: "v1", Versions: []app.ManifestVersion{{Name: "v1", Served: true}, {Name: "v0alpha1", Rewrite: "v1"}}},
			{AppName: "second", Group: "second.ext.grafana.app", Versions: []app.ManifestVersion{{Name: "v2", Served: true}}},
		},
	}
}

func TestPluginManifestNativeAndLegacyConversion(t *testing.T) {
	original := migrationManifest()
	original.APIs[0].Versions[0].OpenAPI.Paths = map[string]spec3.PathProps{
		"/large": {Get: &spec3.Operation{VendorExtensible: spec.VendorExtensible{Extensions: spec.Extensions{"x-number": jsonv1.Number("9007199254740993")}}}},
	}
	var native bytes.Buffer
	require.NoError(t, original.WritePluginManifest(&native))
	require.NotContains(t, native.String(), `"kind": "AppManifest"`)
	require.Equal(t, 2, strings.Count(native.String(), `"kind": "APIDefinition"`))
	loaded, err := ReadPluginManifest(bytes.NewReader(native.Bytes()))
	require.NoError(t, err)
	require.Equal(t, original.ID, loaded.ID)
	require.Equal(t, original.Runnables, loaded.Runnables)
	require.Equal(t, original.Permissions, loaded.Permissions)
	require.Equal(t, "v1", loaded.APIs[0].Versions[1].Rewrite)

	legacy, err := loaded.ExportAppManifests()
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
	properties := Manifest{ID: original.ID, Server: true, Runnables: original.Runnables}
	restored, err := properties.ImportAppManifests(bytes.NewReader(legacy[0]), bytes.NewReader(legacy[1]))
	require.NoError(t, err)
	require.Empty(t, properties.APIs)
	require.Len(t, restored.APIs, 2)
	require.Equal(t, properties.Runnables, restored.Runnables)
	require.Empty(t, restored.Permissions) // Plugin-only data is not encoded in AppManifest.
	roundTrip, err := restored.ExportAppManifests()
	require.NoError(t, err)
	require.Equal(t, legacy, roundTrip)
	restored.Runnables[0].Description = "Changed"
	require.Equal(t, "Watch things", properties.Runnables[0].Description)
}

func TestAppManifestImportIsAtomic(t *testing.T) {
	original := migrationManifest()
	legacy, err := original.ExportAppManifests()
	require.NoError(t, err)
	properties := Manifest{ID: original.ID}
	for _, readers := range [][]jsontext.Value{
		{legacy[0], legacy[0]},
		{legacy[0], jsontext.Value(`{"kind":"AppManifest","apiVersion":"apps.grafana.app/v1alpha1","spec":{}}`)},
	} {
		got, err := properties.ImportAppManifests(bytes.NewReader(readers[0]), bytes.NewReader(readers[1]))
		require.Error(t, err)
		require.Equal(t, Manifest{}, got)
		require.Empty(t, properties.APIs)
	}
	_, err = original.ImportAppManifests(bytes.NewReader(legacy[0]))
	require.ErrorContains(t, err, "duplicate group")
	require.Len(t, original.APIs, 2)
}

func TestZeroAPIManifestExport(t *testing.T) {
	manifest := Manifest{ID: "test-app", Runnables: []ManifestRunnable{{Target: "watcher"}}}
	documents, err := manifest.ExportAppManifests()
	require.NoError(t, err)
	require.Empty(t, documents)
	var native bytes.Buffer
	require.NoError(t, manifest.WritePluginManifest(&native))
	loaded, err := ReadPluginManifest(&native)
	require.NoError(t, err)
	require.Empty(t, loaded.APIs)
	require.Equal(t, manifest.Runnables, loaded.Runnables)
}

func TestAPIDefinitionVersionSelection(t *testing.T) {
	var native bytes.Buffer
	require.NoError(t, migrationManifest().WritePluginManifest(&native))
	raw := native.String()
	// Change only the nested definition's format version, not the PluginManifest's.
	raw = strings.Replace(raw, `"apiVersion": "plugins.grafana.app/v1alpha1"`, `"apiVersion": "plugins.grafana.app/v99"`, 2)
	raw = strings.Replace(raw, `"apiVersion": "plugins.grafana.app/v99"`, `"apiVersion": "plugins.grafana.app/v1alpha1"`, 1)
	_, err := ReadPluginManifest(strings.NewReader(raw))
	require.ErrorContains(t, err, `unsupported APIDefinition apiVersion "plugins.grafana.app/v99"`)
}
