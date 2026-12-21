package plugin

import (
	"bytes"
	jsonv1 "encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func TestWriteManifestPreservesOperationExtensionNumbers(t *testing.T) {
	number := jsonv1.Number("9007199254740993")
	paths := map[string]spec3.PathProps{
		"/number": {Get: &spec3.Operation{Extensions: spec.Extensions{"x-number": number}}},
	}
	for _, kindRoute := range []bool{false, true} {
		version := sdkmanifest.VersionDefinition{Name: "v0alpha1", Served: true}
		defs := settingsAPI("sample-app").Kinds
		if kindRoute {
			defs["Widget"] = sdkmanifest.KindDefinition{Plural: "Widgets", Resource: "widgets", Versions: map[string]sdkmanifest.VersionedKindDefinition{version.Name: {Routes: paths}}}
		} else {
			version.OpenAPI.Paths = paths
		}
		manifest := sdkmanifest.PluginManifest{ID: "sample-app", APIs: []sdkmanifest.GroupDefinition{{Group: "sample-app", Kinds: defs, Versions: []sdkmanifest.VersionDefinition{version}}}}
		var out bytes.Buffer
		require.NoError(t, WritePluginManifest(manifest, &out))
		require.Contains(t, out.String(), `"x-number": 9007199254740993`)
		require.NotContains(t, out.String(), `"9007199254740993"`)
		loaded, err := ReadPluginManifest(&out)
		require.NoError(t, err)
		found := false
		resolved, err := loaded.APIs[0].Versions[0].ResolvedPaths(loaded.APIs[0].Kinds)
		require.NoError(t, err)
		for _, path := range resolved {
			if path.Get != nil && path.Get.Extensions["x-number"] != nil {
				require.Equal(t, number, path.Get.Extensions["x-number"])
				found = true
			}
		}
		require.True(t, found)
	}
}
