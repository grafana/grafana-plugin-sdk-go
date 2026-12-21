package cuekind

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/groupdefinition/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/openapi"
	"github.com/stretchr/testify/require"
)

func TestDataSourceQueryDeclaration(t *testing.T) {
	for _, tc := range []struct {
		name, declaration string
		endpoint, missing bool
	}{
		{name: "missing", missing: true},
		{name: "default", declaration: ",query:{}", endpoint: true},
		{name: "enabled", declaration: ",query:{endpoint:true}", endpoint: true},
		{name: "disabled", declaration: ",query:{endpoint:false}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testingCue(t)
			c.Root = c.Root.Context().CompileString(fmt.Sprintf(`manifest:{appName:"query",versions:v1:kinds:[{kind:"DataSource",resource:"datasources",health:{},schema:spec:{}%s}]}`, tc.declaration))
			parser, err := NewParser(c, false)
			require.NoError(t, err)
			manifest, err := parser.ParseManifest("manifest")
			if tc.missing {
				require.ErrorContains(t, err, "query")
				return
			}
			require.NoError(t, err)
			files, err := ManifestGenerator(ManifestGeneratorConfig{Extension: "json", IncludeSchemas: true}).Generate(manifest)
			require.NoError(t, err)
			var output v1alpha1.GroupDefinition
			require.NoError(t, json.Unmarshal(files[0].Data, &output))
			data, err := output.Spec.ToGroupDefinition()
			require.NoError(t, err)
			require.Equal(t, tc.endpoint, *data.Kinds["DataSource"].Versions[data.Versions[0].Name].Query.Endpoint)
			doc, err := openapi.Build(&data, "v1", openapi.BuildOptions{})
			require.NoError(t, err)
			path, exists := doc.Paths.Paths["/apis/"+data.Group+"/v1/namespaces/{namespace}/datasources/{name}/query"]
			require.Equal(t, tc.endpoint, exists)
			if exists {
				require.NotNil(t, path.Post)
				require.NotNil(t, path.Post.Responses)
			}
			goFiles, err := ManifestGoGenerator(ManifestGoGeneratorConfig{Package: "manifestdata", IncludeSchemas: true, SkipImportsProcess: true}).Generate(manifest)
			require.NoError(t, err)
			found := false
			for _, file := range goFiles {
				if strings.Contains(string(file.Data), "sdkmanifest.ManifestVersionKindQuery") {
					found = true
					require.Contains(t, string(file.Data), "Endpoint: new("+fmt.Sprint(tc.endpoint)+")")
				}
			}
			require.True(t, found)
		})
	}
}

func TestQueryOnlySupportedForDataSources(t *testing.T) {
	for _, kind := range []struct{ name, resource string }{{"Widget", "widgets"}, {"Settings", "app"}, {"DataSource", "sources"}, {"Widget", "datasources"}} {
		t.Run(kind.name+"/"+kind.resource, func(t *testing.T) {
			c := testingCue(t)
			c.Root = c.Root.Context().CompileString(fmt.Sprintf(`manifest:{appName:"query",versions:v1:kinds:[{kind:%q,resource:%q,health:{},schema:spec:{},query:{}}]}`, kind.name, kind.resource))
			parser, err := NewParser(c, false)
			require.NoError(t, err)
			_, err = parser.ParseManifest("manifest")
			require.ErrorContains(t, err, "query")
		})
	}
}
