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

func TestHealthCheckDetailsGeneration(t *testing.T) {
	c := testingCue(t)
	c.Root = c.Root.Context().CompileString(`manifest: {appName:"health",versions:v1:kinds:[{
  kind:"DataSource",resource:"datasources",query:{},schema:spec:{},
  health:details:{application:string, features:{rulerApiEnabled:bool}}
 }]}`)
	parser, err := NewParser(c, false)
	require.NoError(t, err)
	manifest, err := parser.ParseManifest("manifest")
	require.NoError(t, err)
	require.True(t, manifest.Versions()[0].Kinds()[0].Health.Details.Exists())
	files, err := ManifestGenerator(ManifestGeneratorConfig{Extension: "json", IncludeSchemas: true}).Generate(manifest)
	require.NoError(t, err)
	var output v1alpha1.GroupDefinition
	require.NoError(t, json.Unmarshal(files[0].Data, &output))
	data, err := output.Spec.ToGroupDefinition()
	require.NoError(t, err)
	kind := data.Kinds["DataSource"].Versions[data.Versions[0].Name]
	require.NotNil(t, kind.Health.Details)
	require.Contains(t, kind.Health.Details.AsOpenAPI3SchemasMap(), "HealthCheckDetails")
	require.NotContains(t, kind.Schema.AsOpenAPI3SchemasMap(), "HealthCheckDetails")
	doc, err := openapi.Build(&data, "v1", openapi.BuildOptions{})
	require.NoError(t, err)
	require.Contains(t, doc.Paths.Paths, "/apis/"+data.Group+"/v1/namespaces/{namespace}/datasources/{name}/health")
	details := doc.Components.Schemas[data.Group+".v1.DataSourceHealthCheckDetails"]
	require.NotNil(t, details)
	require.Contains(t, details.Properties, "features")
	generated, err := ManifestGoGenerator(ManifestGoGeneratorConfig{Package: "manifestdata", IncludeSchemas: true, SkipImportsProcess: true}).Generate(manifest)
	require.NoError(t, err)
	found := false
	for _, f := range generated {
		if strings.HasSuffix(f.RelativePath, "_manifest_gen.go") {
			require.Contains(t, string(f.Data), "Details:")
			require.Contains(t, string(f.Data), "healthDetailsDataSource")
		}
		if strings.HasSuffix(f.RelativePath, "datasource_healthcheck_details_gen.go") {
			found = true
			require.Contains(t, string(f.Data), "type DataSourceHealthCheckDetails struct")
			require.Contains(t, string(f.Data), "RulerApiEnabled bool")
		}
	}
	require.True(t, found, "generate the named health details type")
}

func TestHealthConfigurationRoundTrip(t *testing.T) {
	for _, endpoint := range []bool{true, false} {
		t.Run(fmt.Sprint(endpoint), func(t *testing.T) {
			c := testingCue(t)
			config := "{}" // Checks the default endpoint=true with no details schema.
			if !endpoint {
				config = "{endpoint:false}"
			}
			c.Root = c.Root.Context().CompileString(`manifest:{appName:"health",versions:v1:kinds:[{kind:"Widget",resource:"widgets",schema:spec:{title:string},health:` + config + `}]}`)
			parser, err := NewParser(c, false)
			require.NoError(t, err)
			manifest, err := parser.ParseManifest("manifest")
			require.NoError(t, err)
			require.Equal(t, endpoint, manifest.Versions()[0].Kinds()[0].Health.Endpoint)
			files, err := ManifestGenerator(ManifestGeneratorConfig{Extension: "json", IncludeSchemas: true}).Generate(manifest)
			require.NoError(t, err)
			var output v1alpha1.GroupDefinition
			require.NoError(t, json.Unmarshal(files[0].Data, &output))
			data, err := output.Spec.ToGroupDefinition()
			require.NoError(t, err)
			require.NotNil(t, data.Kinds["Widget"].Versions[data.Versions[0].Name].Health)
			require.Equal(t, endpoint, *data.Kinds["Widget"].Versions[data.Versions[0].Name].Health.Endpoint)
			doc, err := openapi.Build(&data, "v1", openapi.BuildOptions{})
			require.NoError(t, err)
			_, exists := doc.Paths.Paths["/apis/"+data.Group+"/v1/namespaces/{namespace}/widgets/{name}/health"]
			require.Equal(t, endpoint, exists)
			goFiles, err := ManifestGoGenerator(ManifestGoGeneratorConfig{Package: "manifestdata", IncludeSchemas: true, SkipImportsProcess: true}).Generate(manifest)
			require.NoError(t, err)
			found := false
			for _, file := range goFiles {
				if strings.Contains(string(file.Data), "sdkmanifest.ManifestVersionKindHealth") {
					found = true
					require.Contains(t, string(file.Data), "Endpoint: new("+fmt.Sprint(endpoint)+")")
				}
			}
			require.True(t, found, "embedded manifest carries the flag")
		})
	}
}

func TestPluginSettingsRequireHealthEndpoint(t *testing.T) {
	for _, kind := range []struct{ name, resource string }{{"Settings", "app"}, {"DataSource", "datasources"}} {
		for _, config := range []string{"", ",health:{endpoint:false}", ",health:{}", ",health:{endpoint:true}", ",health:{details:{message:string}}"} {
			t.Run(kind.name+config, func(t *testing.T) {
				c := testingCue(t)
				query := ""
				if kind.name == "DataSource" {
					query = ",query:{}"
				}
				c.Root = c.Root.Context().CompileString(fmt.Sprintf(`manifest:{appName:"health",versions:v1:kinds:[{kind:%q,resource:%q,schema:spec:{}%s}]}`, kind.name, kind.resource, config+query))
				parser, err := NewParser(c, false)
				require.NoError(t, err)
				manifest, err := parser.ParseManifest("manifest")
				if config == "" || config == ",health:{endpoint:false}" {
					require.ErrorContains(t, err, "health")
					return
				}
				require.NoError(t, err)
				health := manifest.Versions()[0].Kinds()[0].Health
				require.NotNil(t, health)
				require.True(t, health.Endpoint)
			})
		}
	}
}

func TestOrdinaryKindMayOmitHealth(t *testing.T) {
	c := testingCue(t)
	c.Root = c.Root.Context().CompileString(`manifest:{appName:"health",versions:v1:kinds:[{kind:"Widget",resource:"widgets",schema:spec:{title:string}}]}`)
	parser, err := NewParser(c, false)
	require.NoError(t, err)
	manifest, err := parser.ParseManifest("manifest")
	require.NoError(t, err)
	require.Nil(t, manifest.Versions()[0].Kinds()[0].Health)
}
