package cuekind

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/grafana/codejen"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/jennies"
	"github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/v1alpha1"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func roundTripGroup(input *codegen.GroupDefinition, includeSchemas bool) (sdkmanifest.GroupDefinition, error) {
	group, err := jennies.BuildGroupDefinition(input, includeSchemas)
	if err != nil {
		return sdkmanifest.GroupDefinition{}, err
	}
	wire, err := v1alpha1.GroupDefinitionFromManifest(*group)
	if err != nil {
		return sdkmanifest.GroupDefinition{}, err
	}
	raw, err := jsonEncoder(wire)
	if err != nil {
		return sdkmanifest.GroupDefinition{}, err
	}
	var decoded v1alpha1.PluginManifestGroupDefinition
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return sdkmanifest.GroupDefinition{}, err
	}
	return decoded.ToGroupDefinition()
}

func TestConflictingKindAndVersionRoutes(t *testing.T) {
	source := `plugin: {
		id: "example-datasource"
		server: true
		apis: "example.ext.grafana.app": {
			kinds: Widget: versions: v1: {
				schema: spec: title: string
				routes: "/describe": GET: operationId: "describeWidget"
			}
			versions: v1: routes: namespaced: "/widgets/{name}/describe": POST: operationId: "otherDescription"
		}
	}`
	_, err := pluginParser(t, source).PluginManifestJSON("plugin", true)
	require.ErrorContains(t, err, "conflicting route declarations")
	require.ErrorContains(t, err, "/namespaces/{namespace}/widgets/{name}/describe")
}

func TestPluginManifest_IntegrationOpenAPI(t *testing.T) {
	parser, err := NewParser(testingCue(t))
	require.NoError(t, err)
	manifest, err := parser.ParseManifest("integrationManifest")
	require.NoError(t, err)
	assert.Equal(t, "integration.openapi.json", manifest.Versions["v1"].ImportOpenAPIFile)

	data, err := roundTripGroup(manifest, true)
	require.NoError(t, err)
	require.Len(t, data.Versions, 1)
	version := data.Versions[0]
	// A new response type, not a new resource kind.
	require.Len(t, data.Kinds, 2)
	require.Contains(t, version.OpenAPI.Components.Schemas, "Report")
	report := version.OpenAPI.Components.Schemas["Report"]
	assert.Equal(t, []string{"message", "count"}, report.Required)
	assert.Contains(t, report.Properties["message"].Type, "string")
	assert.Equal(t, "int64", report.Properties["count"].Format)

	cluster := version.OpenAPI.Paths["/foo-from-openapi-file"]
	require.NotNil(t, cluster.Get)
	assert.Equal(t, "getFooFromOpenAPI", cluster.Get.OperationId)
	namespaced := version.OpenAPI.Paths["/namespaces/{namespace}/bar-from-openapi-file"]
	require.NotNil(t, namespaced.Get)
	assert.Equal(t, "getNamespacedReport", namespaced.Get.OperationId)
	assert.Contains(t, version.OpenAPI.Paths, "/bar-from-routes-cluster-cue")
	assert.Contains(t, version.OpenAPI.Paths, "/namespaces/{namespace}/foo-from-routes-namespaced-cue")

	foo := data.Kinds["Foo"].Versions[version.Name]
	require.Contains(t, data.Kinds, "Foo")
	assert.Contains(t, foo.Routes, "/sub-kind-from-cue")
	require.NotNil(t, version.OpenAPI.Paths)
	require.Len(t, version.OpenAPI.Paths, 5)
	require.NotContains(t, version.OpenAPI.Paths, "/namespaces/{namespace}/foos/{name}/sub-kind-from-cue")
	resolved, err := version.ResolvedPaths(data.Kinds)
	require.NoError(t, err)
	require.Len(t, resolved, 6)
	for _, path := range []string{
		// Version-level CUE routes.
		"/bar-from-routes-cluster-cue",
		"/namespaces/{namespace}/foo-from-routes-namespaced-cue",
		// Kind-level CUE subresource route.
		"/namespaces/{namespace}/foos/{name}/sub-kind-from-cue",
		// Paths imported from integration.openapi.json.
		"/foo-from-openapi-file",
		"/namespaces/{namespace}/bar-from-openapi-file",
		// Inline OpenAPI in integration.cue.
		"/foo-from-inline-openapi-cue",
	} {
		assert.Contains(t, resolved, path)
	}
	assert.Equal(t, "getFooFromCue", version.OpenAPI.Paths["/foo-from-inline-openapi-cue"].Get.OperationId)
	require.False(t, version.OpenAPI.Components.IsZero())
	assert.Contains(t, version.OpenAPI.Components.Schemas, "Report")
	raw, err := json.Marshal(version.OpenAPI, jsonv1.DefaultOptionsV1())
	require.NoError(t, err)
	var document any
	require.NoError(t, json.Unmarshal(raw, &document))
	var checkRefs func(any)
	checkRefs = func(value any) {
		switch value := value.(type) {
		case map[string]any:
			if ref, ok := value["$ref"].(string); ok {
				require.True(t, strings.HasPrefix(ref, "#/components/schemas/"), ref)
				assert.Contains(t, version.OpenAPI.Components.Schemas, strings.TrimPrefix(ref, "#/components/schemas/"))
			}
			for _, child := range value {
				checkRefs(child)
			}
		case []any:
			for _, child := range value {
				checkRefs(child)
			}
		}
	}
	checkRefs(document)
	assert.Empty(t, cluster.Get.Parameters)
	for _, check := range []struct {
		parameters []*spec3.Parameter
		names      []string
	}{
		{namespaced.Get.Parameters, []string{"namespace"}},
	} {
		require.Len(t, check.parameters, len(check.names))
		for idx, parameter := range check.parameters {
			assert.Equal(t, check.names[idx], parameter.Name)
			assert.Equal(t, "path", parameter.In)
			assert.True(t, parameter.Required)
			require.NotNil(t, parameter.Schema)
			assert.Contains(t, parameter.Schema.Type, "string")
		}
	}
	for _, route := range []spec3.PathProps{cluster, namespaced} {
		response := route.Get.Responses.StatusCodeResponses[200]
		assert.Equal(t, "#/components/schemas/Report", response.Content["application/json"].Schema.Ref.String())
	}

	files, err := ManifestGoGenerator(ManifestGoGeneratorConfig{
		Package: "manifestdata", IncludeSchemas: true, ProjectRepo: "codegen-tests",
		GoGenPath: "pkg/generated", ManifestGoFilePath: "manifestdata",
		SkipImportsProcess: true,
	}).Generate(manifest)
	require.NoError(t, err)
	for _, file := range files {
		if strings.HasSuffix(file.RelativePath, "_manifest_gen.go") {
			source := string(file.Data)
			assert.Contains(t, source, "getFooFromCue")
			assert.Contains(t, source, "getFooFromOpenAPI")
			assert.NotContains(t, source, "GetDetailsResponse{}")
			assert.NotContains(t, source, "GoTypeAssociator")
			assert.NotContains(t, source, "GetFooReportResponse{}")
			assert.NotContains(t, source, "GetClusterReportResponse{}")
			assert.NotContains(t, source, "GetNamespacedReportResponse{}")
			continue
		}
		assert.NotContains(t, strings.ToLower(file.RelativePath), "report")
		assert.NotContains(t, string(file.Data), "getFooReport")
	}
}

const (
	ReferenceOutputDirectory = "../testing/golden_generated"
)

func TestResourceGenerator(t *testing.T) {
	parser, err := NewParser(testingCue(t))
	require.NoError(t, err)
	kinds, err := parser.ParseManifest("customManifest")
	require.NoError(t, err)
	sameGroupKinds, err := parser.ParseManifest("testManifest")
	require.NoError(t, err)

	t.Run("group version", func(t *testing.T) {
		files, err := ResourceGenerator("codegen-tests", "pkg/generated").Generate(kinds)
		require.NoError(t, err)
		// Check number of files generated
		// 10 (5 -> object, spec, status, schema, constants) * 2 versions
		assert.Len(t, files, 10, "should be 10 files generated, got %d", len(files))
		// Check content against the golden files
		compareToGolden(t, files, "go/groupbygroup")
	})

	t.Run("multiple kinds", func(t *testing.T) {
		files, err := ResourceGenerator("codegen-tests", "pkg/generated").Generate(sameGroupKinds)
		require.NoError(t, err)
		// Check number of files generated
		// 19 for v1–v3; +5 for v4 TestKind (object, spec, status, schema, constants)
		assert.Len(t, files, 24, "should be 24 files generated, got %d", len(files))
		// Check content against the golden files
		compareToGolden(t, files, "go/groupbygroup")
	})
}

func TestTypeScriptResourceGenerator(t *testing.T) {
	// Ideally, we test only that this outputs the right jennies,
	// but right now we just test the whole pipeline from thema -> written files

	parser, err := NewParser(testingCue(t))
	require.NoError(t, err)

	t.Run("versioned", func(t *testing.T) {
		kinds, err := parser.ParseManifest("customManifest")
		require.NoError(t, err)
		files, err := TypeScriptResourceGenerator().Generate(kinds)
		require.NoError(t, err)
		// Check number of files generated
		assert.Len(t, files, 6)
		for _, f := range files {
			assert.NotContains(t, f.RelativePath, "types.metadata.gen.ts")
		}
		// Check content against the golden files
		compareToGolden(t, files, "typescript/versioned")
	})
}

// Use the plugin fixture so the group includes the conversion rules declared
// at the plugin root. The generator under test only needs the extension API.
func extensionFixture(t *testing.T, p *Parser, selector string) []*codegen.GroupDefinition {
	t.Helper()
	_, groups, err := p.parsePluginManifest(selector)
	require.NoError(t, err)
	for _, group := range groups {
		if strings.HasSuffix(group.FullGroup, ".ext.grafana.app") {
			return []*codegen.GroupDefinition{group}
		}
	}
	t.Fatalf("no extension API in %s", selector)
	return nil
}

func TestPluginManifest_EmbeddingSettings(t *testing.T) {
	parser, err := NewParser(testingCue(t))
	require.NoError(t, err)
	manifests := extensionFixture(t, parser, "testPlugin")

	data, err := roundTripGroup(manifests[0], true)
	require.NoError(t, err)
	raw, err := parser.PluginManifestJSON("testPlugin", true)
	require.NoError(t, err)
	assert.Equal(t, &sdkmanifest.ResourceEmbed{ReembedVersion: 1}, data.Kinds["TestKind"].Capabilities.Embed)
	assert.Equal(t, 1, strings.Count(string(raw), "reembedVersion"))

	foundEmbeddedKind := false
	for _, version := range data.Versions {
		for name, def := range data.Kinds {
			kind, ok := def.Versions[version.Name]
			if !ok {
				continue
			}
			if name != "TestKind" {
				continue
			}
			if version.Name != "v2" {
				if version.Name == "v1" {
					assert.Equal(t, &sdkmanifest.Embed{
						Fields: []sdkmanifest.EmbedField{{Name: "details", Path: "spec.stringField"}},
					}, kind.Embed)
				} else {
					assert.Nil(t, kind.Embed)
				}
				assert.True(t, def.Capabilities.HasHybridEndpoint())
				assert.True(t, def.Capabilities.InGlobalSearchIndex())
				continue
			}

			foundEmbeddedKind = true
			require.NotNil(t, kind.Embed)
			assert.Equal(t, &sdkmanifest.Embed{
				Fields: []sdkmanifest.EmbedField{
					{Name: "details", Path: "spec.unionNull.str"},
				},
			}, kind.Embed)
			assert.True(t, def.Capabilities.HasHybridEndpoint())
			assert.True(t, def.Capabilities.InGlobalSearchIndex())
			require.Len(t, kind.SearchFields, 2)
			assert.Equal(t, "stringField", kind.SearchFields[0].Name)
			assert.Equal(t, "intField", kind.SearchFields[1].Name)
		}
	}
	require.True(t, foundEmbeddedKind)
}

func TestPluginManifest_RoleKinds(t *testing.T) {
	for _, tc := range []struct {
		name, roleKind, errContains string
	}{
		{name: "kind", roleKind: "Foo"},
		{name: "kind route", roleKind: "Foo/reconcile"},
		{name: "declared authz subresource", roleKind: "Foo/render"},
		{name: "unknown route", roleKind: "Foo/missing", errContains: `kind "Foo/missing" names "missing", which is not a custom route of Foo`},
		{name: "status", roleKind: "Foo/status", errContains: `built-in "status"`},
		{name: "scale", roleKind: "Foo/Scale", errContains: `built-in "scale"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testingCue(t)
			c.Root = c.Root.Context().CompileString(fmt.Sprintf(`
				plugin: { id: "roles-app", server: false
 apis: "roles.ext.grafana.app": {versions: v1: {}, kinds: Foo: versions: v1: {
						schema: spec: title: string
						routes: {
							"/reconcile": POST: {operationId: "createReconcile", request: {}, response: {}}
							"/preview": GET: {operationId: "getPreview", request: {}, response: {}, authz: {resource: "foos", subresource: "render"}}
						}
					}
 }
 apis: `+settingsAPICue("roles-app")+`
 roles: declare: "roles-app:custom": {
						title: "Custom"
						kinds: [{kind: %q, permissionSet: "viewer"}]
					}
				}`, tc.roleKind))
			parser, err := NewParser(c)
			require.NoError(t, err)
			_, err = parser.PluginManifestJSON("plugin", false)
			if tc.errContains == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.errContains)
			}
		})
	}
}

func TestManifestGoGenerator(t *testing.T) {
	parser, err := NewParser(testingCue(t))
	require.NoError(t, err)

	t.Run("group version", func(t *testing.T) {
		kinds := extensionFixture(t, parser, "testPlugin")
		files, err := ManifestGoGenerator(ManifestGoGeneratorConfig{
			Package:            "manifestdata",
			IncludeSchemas:     true,
			ProjectRepo:        "codegen-tests",
			GoGenPath:          "pkg/generated",
			ManifestGoFilePath: "manifestdata",
		}).Generate(kinds...)
		require.NoError(t, err)
		// Check number of files generated
		require.Len(t, files, 8)
		// Check content against the golden files
		for _, file := range files {
			compareToGolden(t, codejen.Files{file}, "go/groupbygroup")
		}
	})

	t.Run("custom manifest", func(t *testing.T) {
		manifests := extensionFixture(t, parser, "customPlugin")
		files, err := ManifestGoGenerator(ManifestGoGeneratorConfig{
			Package: "manifestdata", IncludeSchemas: true,
			ProjectRepo: "codegen-tests", GoGenPath: "pkg/generated",
			ManifestGoFilePath: "manifestdata",
		}).Generate(manifests...)
		require.NoError(t, err)
		for _, file := range files {
			if strings.HasSuffix(file.RelativePath, "_manifest_gen.go") {
				compareToGolden(t, codejen.Files{file}, "go/groupbygroup")
			}
		}
	})
}

func TestCustomResourceClientsByGroup(t *testing.T) {
	parser, err := NewParser(testingCue(t))
	require.NoError(t, err)
	kinds := extensionFixture(t, parser, "customPlugin")
	files, err := ManifestGoGenerator(ManifestGoGeneratorConfig{
		Package: "manifestdata", IncludeSchemas: true, ProjectRepo: "codegen-tests",
		GoGenPath: "pkg/generated", ManifestGoFilePath: "manifestdata",
	}).Generate(kinds...)
	require.NoError(t, err)
	clients := 0
	for _, file := range files {
		if strings.HasSuffix(file.RelativePath, "_client_gen.go") {
			compareToGolden(t, codejen.Files{file}, "go/groupbygroup")
			clients++
		}
	}
	require.Equal(t, 2, clients)
}

func TestManifestGoGenerator_Deterministic(t *testing.T) {
	parser, err := NewParser(testingCue(t))
	require.NoError(t, err)

	for _, selector := range []string{"testPlugin", "customPlugin"} {
		t.Run(selector, func(t *testing.T) {
			kinds := extensionFixture(t, parser, selector)
			var reference codejen.Files
			for i := range 5 {
				files, err := ManifestGoGenerator(ManifestGoGeneratorConfig{
					Package:            "manifestdata",
					IncludeSchemas:     true,
					ProjectRepo:        "codegen-tests",
					GoGenPath:          "pkg/generated",
					ManifestGoFilePath: "manifestdata",
					SkipImportsProcess: true,
				}).Generate(kinds...)
				require.NoError(t, err)
				if i == 0 {
					reference = files
					continue
				}
				for j, f := range files {
					assert.Equal(t, string(reference[j].Data), string(f.Data),
						"non-deterministic output on iteration %d for file %s", i, f.RelativePath)
				}
			}
		})
	}
}

func compareToGolden(t *testing.T, files codejen.Files, pathPrefix string) {
	t.Helper()
	for _, f := range files {
		goldenPath := filepath.Join(ReferenceOutputDirectory, pathPrefix, f.RelativePath+".txt")
		if os.Getenv("UPDATE_INTEGRATION_GOLDEN") == "1" {
			require.NoError(t, os.MkdirAll(filepath.Dir(goldenPath), 0750))
			require.NoError(t, os.WriteFile(goldenPath, f.Data, 0600))
		}
		// Check if there's a golden generated file to compare against
		file, err := os.ReadFile(goldenPath) // #nosec G304 -- test golden file path
		require.NoError(t, err)
		// Compare the contents of the file to the generated contents
		// Use strings for easier-to-read diff in the event of a mismatch
		assert.Equal(t, string(file), string(f.Data))
	}
}

func testingCue(t *testing.T) *Cue {
	t.Helper()
	root, err := LoadCue(os.DirFS("./testing"))
	require.NoError(t, err)
	return root
}

func TestGoServerOverrides(t *testing.T) {
	p := pluginParser(t, `plugin: apis: "example.ext.grafana.app": versions: {
		v1: {
			codegen: goServer: true
			routes: namespaced: "/files/{file-id}": GET: {
				operationId: "getFile"
				request: parameters: [
					{name: "limit", in: "query", schema: int, required: true},
					{name: "tags", in: "query", schema: [...string]},
				]
				response: {title: string}
			}
			openapi: paths: "/other": get: {operationId: "getOther", responses: "200": description: "ok"}
		}
		v2: {codegen: goServer: false, routes: cluster: "/two": GET: {operationId:"getTwo", response: {}}}
		v3: routes: cluster: "/three": GET: {operationId:"getThree", response: {}}
		v4: {served: false, routes: cluster: "/four": GET: {operationId:"getFour", response: {}}}
	}`)
	apis, err := p.ParseTypes()
	require.NoError(t, err)
	gen := jennies.ServerJenny{}
	files, err := gen.Generate(apis[0])
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.Equal(t, "example/v1/server_gen.go", files[0].RelativePath)
	src := string(files[0].Data)
	require.Contains(t, src, "GetFile(context.Context, string, GetFileRequest)")
	require.Contains(t, src, `req.Path.Fileid = r.PathValue("p3")`)
	require.Contains(t, src, `routes.DecodeQuery(r.URL.RawQuery, &req.Params, "limit")`)
	require.Contains(t, src, "routes.WriteJSON(w, result, err)")
	require.NotContains(t, src, "json.Marshal")
	require.NotContains(t, src, "GetOther")
	gen.Enabled = true
	files, err = gen.Generate(apis[0])
	require.NoError(t, err)
	require.Len(t, files, 2)
	require.Equal(t, "example/v3/server_gen.go", files[1].RelativePath)
}

func TestRouteMetadataOptIn(t *testing.T) {
	p := pluginParser(t, `plugin: apis: "example.ext.grafana.app": versions: v1: routes: cluster: {
		"/plain": GET: {operationId: "plain", response: {value:string}}
		"/typed": GET: {operationId: "typed", response: {value:string}, responseMetadata: typeMeta: true}
		"/list": GET: {operationId: "listValues", response: {items:[...string]}, responseMetadata: listMeta: true}
	}`)
	apis, err := p.ParseTypes()
	require.NoError(t, err)
	version := apis[0].Versions["v1"]
	require.False(t, version.Routes.Cluster["/plain"]["GET"].ResponseMetadata.TypeMeta)
	require.True(t, version.Routes.Cluster["/typed"]["GET"].ResponseMetadata.TypeMeta)
	require.True(t, version.Routes.Cluster["/list"]["GET"].ResponseMetadata.TypeMeta)
	group, err := roundTripGroup(apis[0], true)
	require.NoError(t, err)
	paths := group.Versions[0].OpenAPI.Paths
	require.NotContains(t, paths["/plain"].Get.Responses.Default.Content["application/json"].Schema.Properties, "apiVersion")
	require.Contains(t, paths["/typed"].Get.Responses.Default.Content["application/json"].Schema.Properties, "kind")
	require.Contains(t, paths["/list"].Get.Responses.Default.Content["application/json"].Schema.Properties, "metadata")
}
