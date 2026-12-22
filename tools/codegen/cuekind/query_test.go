package cuekind

import (
	"encoding/json/v2"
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

func TestQueryModelConstraints(t *testing.T) {
	for _, tc := range []struct {
		name, schema, example, wantError string
	}{
		{"nested definition", `{filter:#Filter}`, `{filter:{key:"app"}}`, ""},
		{"invalid nested field", `{filter:#Filter}`, `{filter:{key:3}}`, "key"},
		{"literal", `{mode:"range"}`, `{mode:"instant"}`, "mode"},
		{"union", `{mode:"range"|"instant"}`, `{mode:"invalid"}`, "mode"},
		{"open object", `{expr:string,[string]:_}`, `{expr:"up",extra:1}`, ""},
		{"closed object", `close({})`, `{extra:1}`, "extra"},
		{"closed nested object", `{filter:#Filter}`, `{filter:{key:"app",extra:1}}`, "extra"},
		{"large integer", `{id:int}`, `{id:9007199254740993}`, ""},
		{"closed array item", `{filters:[...#Filter]}`, `{filters:[{key:"app",extra:1}]}`, "extra"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testingCue(t)
			c.Root = c.Root.Context().CompileString(fmt.Sprintf(`
#Filter: {key:string}
manifest: {group:"query",versions:v1:kinds:[{
	kind:"DataSource",resource:"datasources",health:{},schema:spec:{}
	query: {
		queryTypes:[{name:"metrics",schema:%s}]
		examples:[{name:"Sample",saveModel:%s}]
	}
}]}`, tc.schema, tc.example))
			parser, err := NewParser(c)
			require.NoError(t, err)
			m, err := parser.ParseManifest("manifest")
			require.NoError(t, err)
			group, err := roundTripGroup(m, true)
			require.NoError(t, err)
			doc, err := openapi.Build(&group, "v1", openapi.BuildOptions{})
			if tc.wantError != "" {
				require.ErrorContains(t, err, `query example "Sample"`)
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			if tc.name == "large integer" {
				raw, err := json.Marshal(doc)
				require.NoError(t, err)
				require.Contains(t, string(raw), `"id":9007199254740993`)
			}
		})
	}
}
