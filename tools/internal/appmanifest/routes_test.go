package appmanifest

import (
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadManifestNormalizesRoutes(t *testing.T) {
	for _, modern := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "modern paths win"}[modern], func(t *testing.T) {
			paths := "{}"
			if modern {
				paths = `{"/current":{"get":{"operationId":"current"}}}`
			}
			input := `{
    "apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest",
     "spec":{"appName":"example-app","group":"example-app","versions":[{
      "name":"v1","served":true,
      "routes":{
       "cluster":{"cluster":{"get":{"operationId":"cluster"}}},
       "namespaced":{"/namespace":{"get":{"operationId":"namespace","x-example":{"value":9007199254740993}}}},
       "schemas":{"Legacy":{"type":"string"},"Shared":{"type":"string"}}
      },
      "openapi":{"paths":` + paths + `,"components":{"schemas":{"Shared":{"type":"integer"},"Modern":{"type":"boolean"}}}},
      "kinds":[
       ` + legacySettingsKind + `,
       {"kind":"Widget","plural":"widgets","resource":"widgets","scope":"Namespaced","routes":{"inspect":{"get":{"operationId":"widget"}}}},
       {"kind":"Global","plural":"globals","resource":"globals","scope":"Cluster","routes":{"/inspect":{"get":{"operationId":"global"}}}}
      ]
     }]}}
   `
			manifest, err := ImportAppManifests(sdkmanifest.PluginManifest{ID: "example-app"}, strings.NewReader(input))
			require.NoError(t, err)
			version := manifest.APIs[0].Versions[0]
			for _, name := range manifest.APIs[0].KindNamesForVersion(version.Name) {
				kind := manifest.APIs[0].Kinds[name]
				require.Nil(t, kind.Versions[version.Name].Routes)
			}
			schemas := version.OpenAPI.Components.Schemas
			require.Equal(t, "integer", schemas["Shared"].Type[0])
			require.Contains(t, schemas, "Modern")
			if modern {
				require.Len(t, version.OpenAPI.Paths, 1)
				require.Contains(t, version.OpenAPI.Paths, "/current")
				require.NotContains(t, schemas, "Legacy")
			} else {
				require.Len(t, version.OpenAPI.Paths, 4)
				for path, id := range map[string]string{
					"/cluster":                          "cluster",
					"/namespaces/{namespace}/namespace": "namespace",
					"/namespaces/{namespace}/widgets/{name}/inspect": "widget",
					"/globals/{name}/inspect":                        "global",
				} {
					require.Equal(t, id, version.OpenAPI.Paths[path].Get.OperationId)
				}
				require.Contains(t, schemas, "Legacy")
				extension := version.OpenAPI.Paths["/namespaces/{namespace}/namespace"].Get.Extensions["x-example"].(map[string]any)
				require.Equal(t, "9007199254740993", extension["value"].(interface{ String() string }).String())
			}
		})
	}
}

func TestLegacyKindRouteStillRejectsBuiltinSubresources(t *testing.T) {
	raw := `{"apiVersion":"apps.grafana.app/v1alpha2","kind":"AppManifest","spec":{"appName":"example-app","group":"example-app","versions":[{"name":"v1","kinds":[{"kind":"Widget","resource":"widgets","scope":"Namespaced","routes":{"/status":{"get":{}}}}]}]}}`
	manifest, err := ImportAppManifests(sdkmanifest.PluginManifest{ID: "example-app"}, strings.NewReader(raw))
	require.ErrorContains(t, err, `built-in "status" subresource`)
	require.Empty(t, manifest.APIs)
}
