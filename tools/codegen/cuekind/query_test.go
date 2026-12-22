package cuekind

import (
	"fmt"
	"strings"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/openapi"
	"github.com/stretchr/testify/require"
)

func TestDataSourceQueryDeclaration(t *testing.T) {
	for _, tc := range []struct {
		name, declaration string
		endpoint, invalid bool
	}{
		{name: "missing"},
		{name: "default", declaration: ",query:{}", endpoint: true},
		{name: "types", declaration: `,query:{queryTypes:[{name:"wave",schema:{rows:int}}]}`, endpoint: true},
		{name: "examples", declaration: `,query:{examples:[{name:"Wave",saveModel:{rows:5}}]}`, endpoint: true},
		{name: "disabled", declaration: ",query:{endpoint:false}", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testingCue(t)
			c.Root = c.Root.Context().CompileString(fmt.Sprintf(`manifest:{group: "query",versions:v1:kinds:[{kind:"DataSource",resource:"datasources",health:{},schema:spec:{}%s}]}`, tc.declaration))
			parser, err := NewParser(c)
			require.NoError(t, err)
			manifest, err := parser.ParseManifest("manifest")
			if tc.invalid {
				require.ErrorContains(t, err, "query")
				return
			}
			require.NoError(t, err)
			data, err := roundTripGroup(manifest, true)
			require.NoError(t, err)
			require.Equal(t, tc.endpoint, data.Kinds["DataSource"].Versions[data.Versions[0].Name].Query != nil)
			doc, err := openapi.Build(&data, "v1", openapi.BuildOptions{})
			require.NoError(t, err)
			path, exists := doc.Paths.Paths["/apis/"+data.Group+"/v1/namespaces/{namespace}/datasources/{name}/query"]
			require.Equal(t, tc.endpoint, exists)
			if exists {
				require.NotNil(t, path.Post)
				require.NotNil(t, path.Post.Responses)
				query := data.Kinds["DataSource"].Versions["v1"].Query
				require.Equal(t, tc.name == "types", len(query.QueryTypes) > 0)
				require.Equal(t, tc.name == "examples", len(query.Examples) > 0)
				require.Equal(t, tc.name == "examples", len(path.Post.RequestBody.Content["application/json"].Examples) > 0)
			}
			goFiles, err := ManifestGoGenerator(ManifestGoGeneratorConfig{Package: "manifestdata", IncludeSchemas: true, SkipImportsProcess: true}).Generate(manifest)
			require.NoError(t, err)
			found := false
			for _, file := range goFiles {
				if strings.Contains(string(file.Data), "sdkmanifest.Query") {
					found = true
					require.NotContains(t, string(file.Data), "Endpoint:")
				}
			}
			require.Equal(t, tc.endpoint, found)
		})
	}
}

func TestQueryOnlySupportedForDataSources(t *testing.T) {
	for _, kind := range []struct{ name, resource string }{{"Widget", "widgets"}, {"Settings", "app"}, {"DataSource", "sources"}, {"Widget", "datasources"}} {
		t.Run(kind.name+"/"+kind.resource, func(t *testing.T) {
			c := testingCue(t)
			c.Root = c.Root.Context().CompileString(fmt.Sprintf(`manifest:{group: "query",versions:v1:kinds:[{kind:%q,resource:%q,health:{},schema:spec:{},query:{}}]}`, kind.name, kind.resource))
			parser, err := NewParser(c)
			require.NoError(t, err)
			_, err = parser.ParseManifest("manifest")
			require.ErrorContains(t, err, "query")
		})
	}
}
