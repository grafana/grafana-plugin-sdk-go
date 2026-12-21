package cuekind

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/emicklei/go-restful/v3"
	"github.com/grafana/codejen"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
	"sigs.k8s.io/yaml"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/jennies"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/restfulgen"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

const externalManifestCUE = `package test
manifest: {
    group: "external"
    versions: {
        v1: {
            kinds: [{kind: "Widget", schema: spec: title: string}]
            routes: cluster: "/query": {
                POST: {operationId: "createCuePost", response: {retained: string}}
            }
        }
        v2: {kinds: []}
    }
}`

const externalOpenAPI = `openapi: 3.0.3
info: {title: External API, version: v1}
paths:
  /apis/external.ext.grafana.app/v1/query:
    get:
      operationId: externalQuery
      x-grafana-declared-authz-resource: query
      x-grafana-declared-authz-verb: get
      parameters:
        - $ref: '#/components/parameters/Query'
      responses:
        '200':
          $ref: '#/components/responses/Result'
  /namespaces/{namespace}/query:
    post:
      operationId: externalNamespacedQuery
      requestBody:
        $ref: '#/components/requestBodies/Query'
      responses:
        '200':
          $ref: '#/components/responses/Result'
components:
  schemas:
    Result:
      type: object
      required: [message]
      properties:
        message: {type: string, description: A message}
        next: {$ref: '#/components/schemas/Result'}
      x-kubernetes-preserve-unknown-fields: true
  parameters:
    Query: {name: q, in: query, schema: {type: string}}
  requestBodies:
    Query:
      content:
        application/json:
          schema: {$ref: '#/components/schemas/Result'}
  responses:
    Result:
      description: A result
      content:
        application/json:
          schema: {$ref: '#/components/schemas/Result'}
`

func externalTestFiles(cueSource string) fstest.MapFS {
	return fstest.MapFS{
		"cue.mod/module.cue": &fstest.MapFile{Data: []byte("module: \"example.com/test\"\nlanguage: version: \"v0.8.2\"")},
		"manifest.cue":       &fstest.MapFile{Data: []byte(cueSource)},
	}
}

func TestManifestExternalOpenAPI(t *testing.T) {
	for _, encoding := range []string{"json", "yaml"} {
		t.Run(encoding, func(t *testing.T) {
			files := externalTestFiles(externalManifestCUE)
			doc := []byte(externalOpenAPI)
			if encoding == "json" {
				var err error
				doc, err = yaml.YAMLToJSON(doc)
				require.NoError(t, err)
			}
			files["openapi.v1."+encoding] = &fstest.MapFile{Data: doc}
			c, err := LoadCue(files)
			require.NoError(t, err)
			parser, err := NewParser(c)
			require.NoError(t, err)
			manifest, err := parser.ParseManifest("manifest")
			require.NoError(t, err)
			// External operations never become inputs to the type generators.
			assert.Equal(t, "createCuePost", manifest.Versions["v1"].Routes.Cluster["/query"]["POST"].OperationID)
			assert.Empty(t, manifest.Versions["v1"].Routes.Namespaced)
			delete(files, "openapi.v1."+encoding)
			baseCue, err := LoadCue(files)
			require.NoError(t, err)
			baseParser, err := NewParser(baseCue)
			require.NoError(t, err)
			baseManifest, err := baseParser.ParseManifest("manifest")
			require.NoError(t, err)
			// Compare actual generated files, not just the parser's CUE view.
			for _, generator := range []*codejen.JennyList[*codegen.GroupDefinition]{
				ResourceGenerator("example.com/test", "generated"),
				TypeScriptResourceGenerator(),
			} {
				baseline, err := generator.Generate(baseManifest)
				require.NoError(t, err)
				withOpenAPI, err := generator.Generate(manifest)
				require.NoError(t, err)
				assert.ElementsMatch(t, baseline, withOpenAPI)
			}
			routeTypes := &jennies.CustomRouteGoTypesJenny{
				SkipImportsProcess: true,
				OpenAPINamer:       func(info jennies.OpenAPINamerInfo) string { return info.TypeName },
			}
			baselineTypes, err := routeTypes.Generate(baseManifest)
			require.NoError(t, err)
			require.NotEmpty(t, baselineTypes)
			importedTypes, err := routeTypes.Generate(manifest)
			require.NoError(t, err)
			assert.ElementsMatch(t, baselineTypes, importedTypes)
			for _, includeSchemas := range []bool{true, false} {
				data, err := roundTripGroup(manifest, includeSchemas)
				require.NoError(t, err)
				assertExternalRoutes(t, data.Versions[0].OpenAPI)
				assert.Empty(t, data.Versions[1].OpenAPI)
			}
			goGenerator := &jennies.ManifestGoGenerator{Package: "manifestdata", IncludeSchemas: true, SkipImportsProcess: true}
			generated, err := goGenerator.Generate(manifest)
			require.NoError(t, err)
			goSource := string(generated[0].Data)
			assert.Contains(t, goSource, "externalNamespacedQuery")
			assert.Contains(t, goSource, "createCuePost")
			assert.NotContains(t, goSource, "GoTypeAssociator")
			assert.NotContains(t, goSource, "example.com/test/generated")
			assert.NotContains(t, goSource, "ExternalQueryResponse{}")
			assert.NotContains(t, goSource, "ExternalNamespacedQueryResponse{}")
			assert.NotContains(t, goSource, "GetCueQueryResponse{}")
			// Repeated generation must not mutate the imported document or CUE routes.
			again, err := goGenerator.Generate(manifest)
			require.NoError(t, err)
			assert.Equal(t, generated, again)
		})
	}
}

func TestExternalOpenAPIVersions(t *testing.T) {
	files := externalTestFiles(externalManifestCUE)
	files["openapi.v1.yaml"] = &fstest.MapFile{Data: []byte(externalOpenAPI)}
	v2 := strings.ReplaceAll(externalOpenAPI, "/v1/", "/v2/")
	v2 = strings.ReplaceAll(v2, "A message", "A v2 message")
	files["openapi.v2.yaml"] = &fstest.MapFile{Data: []byte(v2)}
	c, err := LoadCue(files)
	require.NoError(t, err)
	parser, err := NewParser(c)
	require.NoError(t, err)
	manifest, err := parser.ParseManifest("manifest")
	require.NoError(t, err)
	data, err := roundTripGroup(manifest, false)
	require.NoError(t, err)
	assert.Equal(t, "A message", data.Versions[0].OpenAPI.Components.Schemas["Result"].Properties["message"].Description)
	assert.Equal(t, "A v2 message", data.Versions[1].OpenAPI.Components.Schemas["Result"].Properties["message"].Description)
	goGenerator := &jennies.ManifestGoGenerator{Package: "manifestdata", SkipImportsProcess: true}
	goFiles, err := goGenerator.Generate(manifest)
	require.NoError(t, err)
	// v2 contains only imported routes, so it has no generated Go package.
	assert.NotContains(t, string(goFiles[0].Data), `"example.com/test/generated/external/v2"`)
}

func assertExternalRoutes(t *testing.T, versionRoutes sdkmanifest.VersionOpenAPI) {
	t.Helper()
	cluster := versionRoutes.Paths["/query"]
	require.NotNil(t, cluster.Get)
	assert.Equal(t, "externalQuery", cluster.Get.OperationId)
	require.NotNil(t, cluster.Post)
	assert.Equal(t, "createCuePost", cluster.Post.OperationId)
	assert.Equal(t, "get", cluster.Get.Extensions[routes.ExtensionAuthzVerb])
	require.Len(t, cluster.Get.Parameters, 1)
	assert.Equal(t, "q", cluster.Get.Parameters[0].Name)
	assert.Equal(t, "#/components/schemas/Result", cluster.Get.Responses.StatusCodeResponses[200].Content["application/json"].Schema.Ref.String())
	namespaced := versionRoutes.Paths["/namespaces/{namespace}/query"]
	require.NotNil(t, namespaced.Post)
	require.NotNil(t, namespaced.Post.RequestBody)
	assert.Equal(t, "#/components/schemas/Result", namespaced.Post.RequestBody.Content["application/json"].Schema.Ref.String())
	schema := versionRoutes.Components.Schemas["Result"]
	assert.Equal(t, []string{"message"}, schema.Required)
	assert.Equal(t, "A message", schema.Properties["message"].Description)
	assert.Equal(t, true, schema.Extensions["x-kubernetes-preserve-unknown-fields"])
	next := schema.Properties["next"]
	assert.Equal(t, "#/components/schemas/Result", next.Ref.String())
}

func TestExternalOpenAPIFileSelection(t *testing.T) {
	for _, tt := range []struct {
		name    string
		setting string
		files   []string
		wantErr string
	}{
		{name: "no external file"},
		{name: "explicit file", setting: `importOpenAPIFile: "saved.yaml"`, files: []string{"saved.yaml"}},
		{name: "yml", files: []string{"openapi.v1.yml"}},
		{name: "missing explicit file", setting: `importOpenAPIFile: "missing.json"`, wantErr: "missing.json"},
		{name: "ambiguous", files: []string{"openapi.v1.json", "openapi.v1.yaml"}, wantErr: "multiple OpenAPI files"},
		{name: "explicit resolves ambiguity", setting: `importOpenAPIFile: "openapi.v1.yaml"`, files: []string{"openapi.v1.json", "openapi.v1.yaml"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			files := externalTestFiles(`package test
manifest: {group: "external", versions: v1: {kinds: [], ` + tt.setting + `}}`)
			for _, name := range tt.files {
				files[name] = &fstest.MapFile{Data: []byte(externalOpenAPI)}
			}
			c, err := LoadCue(files)
			require.NoError(t, err)
			parser, err := NewParser(c)
			require.NoError(t, err)
			_, err = parser.ParseManifest("manifest")
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestOpenAPIImplicitPathParameters(t *testing.T) {
	explicit := &spec3.Parameter{
		Name: "name", In: "path", Required: true, Description: "Explicit constraint",
		Schema: &spec.Schema{Type: []string{"string"}, Pattern: "^[a-z]+$"}}
	query := &spec3.Parameter{Name: "name", In: "query"}
	for _, tt := range []struct {
		name       string
		path       string
		shared     []*spec3.Parameter
		parameters []*spec3.Parameter
		wantGet    int
		wantPost   int
	}{
		{name: "no placeholders", path: "/reports"},
		{name: "namespace", path: "/namespaces/{namespace}/reports", wantGet: 1, wantPost: 1},
		{name: "cluster object", path: "/foos/{name}/report", wantGet: 1, wantPost: 1},
		{name: "namespaced object", path: "/namespaces/{namespace}/foos/{name}/report", wantGet: 2, wantPost: 2},
		{name: "full path", path: "/apis/example.test/v1/namespaces/{namespace}/foos/{name}/report", wantGet: 2, wantPost: 2},
		{name: "shared explicit", path: "/foos/{name}/report", shared: []*spec3.Parameter{explicit}},
		{name: "operation explicit", path: "/foos/{name}/report", parameters: []*spec3.Parameter{explicit}, wantGet: 1, wantPost: 1},
		{name: "query is not a path parameter", path: "/foos/{name}/report", parameters: []*spec3.Parameter{query}, wantGet: 2, wantPost: 1},
		{name: "other placeholder", path: "/reports/{reportID}"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := spec3.PathProps{
				Parameters: tt.shared,
				Get:        &spec3.Operation{Parameters: tt.parameters},
				Post:       &spec3.Operation{},
			}
			addImplicitPathParameters(tt.path, &path)
			// Reprocessing must not append duplicate parameters.
			addImplicitPathParameters(tt.path, &path)
			require.Len(t, path.Get.Parameters, tt.wantGet)
			require.Len(t, path.Post.Parameters, tt.wantPost)
			assert.Equal(t, tt.shared, path.Parameters)
			for _, parameter := range append(path.Get.Parameters, path.Post.Parameters...) {
				if parameter == explicit || parameter == query {
					continue
				}
				assert.Equal(t, "path", parameter.In)
				assert.True(t, parameter.Required)
				require.NotNil(t, parameter.Schema)
				assert.Equal(t, spec.StringOrArray{"string"}, parameter.Schema.Type)
			}
			if len(tt.parameters) > 0 {
				assert.Same(t, tt.parameters[0], path.Get.Parameters[0])
			}
		})
	}
	assert.Equal(t, "Explicit constraint", explicit.Description)
	assert.Equal(t, "^[a-z]+$", explicit.Schema.Pattern)
}

func TestExternalOpenAPIErrors(t *testing.T) {
	for _, tt := range []struct{ name, document, wantErr string }{
		{"invalid document", "[", "error"},
		{"unsupported version", "openapi: 3.1.0", "OpenAPI 3.0"},
		{"unresolved ref", strings.ReplaceAll(externalOpenAPI, "#/components/schemas/Result", "#/components/schemas/Missing"), "unresolved reference"},
		{"external ref", strings.ReplaceAll(externalOpenAPI, "#/components/schemas/Result", "other.json#/Result"), "must be local"},
		{"wrong version", strings.ReplaceAll(externalOpenAPI, "/v1/query", "/v2/query"), "does not belong"},
		{"null path", "openapi: 3.0.3\npaths: { /query: null }", "must be an object"},
		{"null shared parameter", `{"openapi":"3.0.3","paths":{"/query":{"parameters":[null],"get":{}}}}`, "parameter must be an object"},
		{"null operation parameter", `{"openapi":"3.0.3","paths":{"/query":{"get":{"parameters":[null]}}}}`, "parameter must be an object"},
		{"cyclic response", "openapi: 3.0.3\ncomponents: { responses: { Loop: { $ref: '#/components/responses/Loop' } } }", "cyclic non-schema reference"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseOpenAPIRoutes([]byte(tt.document), "external.ext.grafana.app", "v1")
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestOpenAPIDefaultResponseAndExamples(t *testing.T) {
	routes, err := parseOpenAPIRoutes([]byte(`{
  "openapi": "3.0.3",
  "paths": {"x-description": {"$ref": "literal extension data"}, "/reports": {"get": {"responses": {
    "default": {"$ref": "#/components/responses/Problem"}
  }}}},
  "components": {
    "responses": {"Problem": {
      "description": "A failure",
      "content": {"application/json": {
        "schema": {"type": "object"},
        "examples": {"failure": {"$ref": "#/components/examples/Failure"}}
      }}
    }},
    "examples": {"Failure": {"value": {"$ref": "literal example data"}}}
  }
}`), "example.test", "v1")
	require.NoError(t, err)
	response := routes.Cluster["/reports"].Get.Responses.Default
	require.NotNil(t, response)
	assert.Empty(t, response.Ref.String())
	assert.Equal(t, "A failure", response.Description)
	example := response.Content["application/json"].Examples["failure"]
	require.NotNil(t, example)
	assert.Empty(t, example.Ref.String())
	assert.Equal(t, map[string]any{"$ref": "literal example data"}, example.Value)
}

func TestOpenAPIPropertyNamesAreNotKeywords(t *testing.T) {
	for _, name := range []string{"default", "example", "enum", "x-field"} {
		t.Run(name, func(t *testing.T) {
			// These names are legal object properties, not literal schema values
			// or extensions. Their references must still be checked.
			doc := strings.ReplaceAll(`{
  "openapi": "3.0.3",
  "components": {"schemas": {"Result": {
    "type": "object", "properties": {"PROPERTY": {"$ref": "#/components/schemas/Missing"}}
  }}}
}`, "PROPERTY", name)
			_, err := parseOpenAPIRoutes([]byte(doc), "example.test", "v1")
			require.ErrorContains(t, err, "unresolved reference")
		})
	}
}

func TestManifestInlineOpenAPI(t *testing.T) {
	for _, external := range []bool{false, true} {
		t.Run(fmt.Sprintf("external=%t", external), func(t *testing.T) {
			source := `package test
manifest: {
 group: "external"
 versions: v1: {
  kinds: [{kind: "Widget", clusterScoped: {}, schema: spec: title: string,
   routes: "/details": GET: {operationId: "getDetails", response: {value: string}}}]
  openapi: {
   paths: "/query": {
    get: {operationId: "inlineGet", responses: "200": {$ref: "#/components/responses/Result"}}
    post: {operationId: "inlinePost", responses: "200": {description: "OK"}}
   }
   components: {
    responses: Result: {description: "Result", content: "application/json": schema: {$ref: "#/components/schemas/InlineResult"}}
    schemas: InlineResult: {type: "string"}
   }
  }
 }
}`
			files := externalTestFiles(source)
			if external {
				files["openapi.v1.yaml"] = &fstest.MapFile{Data: []byte(externalOpenAPI)}
			}
			c, err := LoadCue(files)
			require.NoError(t, err)
			parser, err := NewParser(c)
			require.NoError(t, err)
			manifest, err := parser.ParseManifest("manifest")
			if external {
				require.ErrorContains(t, err, "conflicting route declarations for GET /query")
				return
			}
			require.NoError(t, err)
			for _, includeSchemas := range []bool{false, true} {
				data, err := roundTripGroup(manifest, includeSchemas)
				require.NoError(t, err)
				doc := data.Versions[0].OpenAPI
				require.NotNil(t, doc.Paths)
				require.NotContains(t, doc.Paths, "/widgets/{name}/details")
				require.Contains(t, data.Kinds["Widget"].Versions["v1"].Routes, "/details")
				require.Contains(t, doc.Paths, "/query")
				query := doc.Paths["/query"]
				assert.Equal(t, "inlinePost", query.Post.OperationId)
				assert.Equal(t, "inlineGet", query.Get.OperationId)
				assert.Equal(t, "#/components/schemas/InlineResult", query.Get.Responses.StatusCodeResponses[200].Content["application/json"].Schema.Ref.String())
				assert.Contains(t, doc.Components.Schemas, "InlineResult")
			}
		})
	}
}

func TestOpenAPISharedParameters(t *testing.T) {
	files := externalTestFiles(`package test
manifest: {
 group: "external"
 versions: v1: {
  kinds: []
  openapi: paths: "/query": {
   parameters: [{name: "q", in: "query", schema: {type: "string"}}]
   post: {operationId: "inlinePost"}
  }
 }
}`)
	files["openapi.v1.json"] = &fstest.MapFile{Data: []byte(`{
 "openapi": "3.0.3",
 "paths": {"/query": {
  "parameters": [{"$ref": "#/components/parameters/Limit"}],
  "get": {"operationId": "externalGet"},
  "put": {"operationId": "externalPut", "parameters": [
   {"name": "limit", "in": "query", "schema": {"type": "integer", "maximum": 10}},
   {"name": "limit", "in": "header", "schema": {"type": "string"}}
  ]}
 }},
 "components": {"parameters": {"Limit": {
  "name": "limit", "in": "query", "schema": {"type": "integer", "maximum": 100}
 }}}
}`)}
	c, err := LoadCue(files)
	require.NoError(t, err)
	parser, err := NewParser(c)
	require.NoError(t, err)
	manifest, err := parser.ParseManifest("manifest")
	require.NoError(t, err)
	data, err := roundTripGroup(manifest, false)
	require.NoError(t, err)
	for _, route := range []spec3.PathProps{data.Versions[0].OpenAPI.Paths["/query"]} {
		assert.Empty(t, route.Parameters)
		require.Len(t, route.Get.Parameters, 1)
		assert.Equal(t, "limit", route.Get.Parameters[0].Name)
		assert.Equal(t, float64(100), *route.Get.Parameters[0].Schema.Maximum)
		require.Len(t, route.Post.Parameters, 1)
		assert.Equal(t, "q", route.Post.Parameters[0].Name)
		require.Len(t, route.Put.Parameters, 2)
		assert.Equal(t, float64(10), *route.Put.Parameters[0].Schema.Maximum)
		assert.Equal(t, "header", route.Put.Parameters[1].In)
	}
}

func TestGoRestfulSource(t *testing.T) {
	v := &codegen.Version{Name: "v1", GoRestful: "./pkg/routes"}
	group := &codegen.GroupDefinition{FullGroup: "external.ext.grafana.app", Versions: map[string]*codegen.Version{"v1": v}}
	p := &Parser{}
	require.ErrorContains(t, p.loadManifestOpenAPI(group), "requires a Go service loader")
	v.ImportOpenAPIFile = "old.json"
	require.ErrorContains(t, p.loadManifestOpenAPI(group), "choose goRestful or importOpenAPIFile")
	v.ImportOpenAPIFile = ""
	p.GoRestful = func(pkg, group, version string) ([]byte, error) {
		require.Equal(t, "./pkg/routes", pkg)
		require.Equal(t, "external.ext.grafana.app/v1", group+"/"+version)
		return []byte(externalOpenAPI), nil
	}
	require.NoError(t, p.loadManifestOpenAPI(group))
	require.Equal(t, "externalQuery", v.ImportedRoutes.Cluster["/query"].Get.OperationId)
	require.Contains(t, v.ImportedRoutes.Schemas, "Result")
	p.GoRestful = func(_, _, _ string) ([]byte, error) {
		return nil, fmt.Errorf("build failed")
	}
	require.ErrorContains(t, p.loadManifestOpenAPI(group), "goRestful ./pkg/routes (external.ext.grafana.app/v1): build failed")
}

func TestGoRestfulRouteMetadata(t *testing.T) {
	p := pluginParser(t, `plugin: apis: "example.ext.grafana.app": {
		versions: v1: goRestful: "./pkg/routes"
		kinds: Widget: versions: v1: schema: spec: title: string
	}`)
	p.GoRestful = func(_, group, version string) ([]byte, error) {
		ws := new(restful.WebService).Path("/apis/" + group + "/" + version)
		ws.Route(ws.POST("/namespaces/{namespace}/widgets/{name}/preview").
			Operation("previewWidget").
			Metadata(routes.ExtensionAuthzResource, "widgets").
			Metadata(routes.ExtensionAuthzSubresource, "preview").
			Metadata(routes.ExtensionAuthzVerb, "get").
			Metadata(routes.ExtensionLongRunning, true).
			Metadata(routes.ExtensionAllowMissingParent, true).
			Metadata("private", "ignored").
			Returns(200, "OK", nil).
			To(func(*restful.Request, *restful.Response) {}))
		return restfulgen.OpenAPI(group, version, ws)
	}
	apis, err := p.ParseTypes()
	require.NoError(t, err)
	group, err := roundTripGroup(apis[0], true)
	require.NoError(t, err)
	parsed, problems := routes.Parse(group, "v1", routes.Options{})
	require.Empty(t, problems)
	require.Len(t, parsed, 1)
	require.Equal(t, "Widget", parsed[0].KindName)
	check := parsed[0].Authz["POST"]
	require.Equal(t, "widgets", check.Resource)
	require.Equal(t, "preview", check.Subresource)
	require.Equal(t, "get", check.Verb)
	op := parsed[0].Operations.Post
	require.True(t, routes.IsLongRunning(op))
	require.Equal(t, true, op.Extensions[routes.ExtensionAllowMissingParent])
	require.NotContains(t, op.Extensions, "private")
}
