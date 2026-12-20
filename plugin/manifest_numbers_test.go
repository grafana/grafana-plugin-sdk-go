package plugin

import (
	"bytes"
	jsonv1 "encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

func TestWriteManifestPreservesOperationExtensionNumbers(t *testing.T) {
	number := jsonv1.Number("9007199254740993")
	paths := map[string]spec3.PathProps{
		"/number": {Get: &spec3.Operation{Extensions: spec.Extensions{"x-number": number}}},
	}
	for _, kindRoute := range []bool{false, true} {
		version := sdkapp.ManifestVersion{Name: "v1", Served: true, Kinds: map[string]sdkapp.ManifestVersionKind{"Settings": settingsKind()}}
		defs := settingsAPI("sample-app").Kinds
		if kindRoute {
			defs["Widget"] = sdkapp.KindDefinition{Plural: "Widgets", Resource: "widgets", Namespaced: true}
			version.Kinds["Widget"] = sdkapp.ManifestVersionKind{Routes: paths}
		} else {
			version.OpenAPI.Paths = paths
		}
		manifest := sdkapp.PluginManifest{ID: "sample-app", APIs: []sdkapp.GroupDefinition{{Group: "sample-app", Kinds: defs, Versions: []sdkapp.ManifestVersion{version}}}}
		var out bytes.Buffer
		require.NoError(t, WritePluginManifest(manifest, &out))
		require.Contains(t, out.String(), `"x-number": 9007199254740993`)
		require.NotContains(t, out.String(), `"9007199254740993"`)
		loaded, err := ReadPluginManifest(&out)
		require.NoError(t, err)
		found := false
		for _, path := range loaded.APIs[0].Versions[0].OpenAPI.Paths {
			if path.Get != nil && path.Get.Extensions["x-number"] != nil {
				require.Equal(t, number, path.Get.Extensions["x-number"])
				found = true
			}
		}
		require.True(t, found)
	}
}
