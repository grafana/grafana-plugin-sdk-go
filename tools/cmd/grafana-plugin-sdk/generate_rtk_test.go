package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/config"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
)

func rtkTestApp(t *testing.T) (*cuekind.Parser, *config.Config) {
	t.Helper()
	dir, err := filepath.Abs("../../../testapp/kinds")
	require.NoError(t, err)
	source, err := cuekind.LoadCue(os.DirFS(dir))
	require.NoError(t, err)
	cfg, err := config.Load(source, "")
	require.NoError(t, err)
	parser := testAppParser(t, source)
	cfg.Codegen.GoEnabled = false
	cfg.Definitions.GenManifest = false
	return parser, cfg
}

func TestGenerateRTKOptIn(t *testing.T) {
	parser, cfg := rtkTestApp(t)
	t.Setenv("PATH", t.TempDir())

	// Resource type generation alone needs no Node.js.
	cfg.Codegen.TsEnabled = true
	cfg.Codegen.RTKGenPath = ""
	_, err := generateKindsCue(parser, cfg)
	require.NoError(t, err)
	cfg.Codegen.RTKGenPath = "clients"
	cfg.Codegen.TsEnabled = false
	files, err := generateKindsCue(parser, cfg)
	require.ErrorContains(t, err, "generate RTK client for testapp-app/v1")
	require.ErrorContains(t, err, "Node.js")
	require.Empty(t, files)
}

func installRTKGenerator(t *testing.T, source string) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("requires Node.js")
	}
	// Inspect the contract with the plugin-local generator without installing npm packages.
	t.Chdir(t.TempDir())
	module := "node_modules/@rtk-query/codegen-openapi"
	require.NoError(t, os.MkdirAll(module, 0750))
	require.NoError(t, os.WriteFile(filepath.Join(module, "index.js"), []byte(source), 0600))
}

func TestGenerateRTKClient(t *testing.T) {
	parser, cfg := rtkTestApp(t)
	installRTKGenerator(t, `
const assert = require('node:assert/strict');
exports.generateEndpoints = async (options) => {
  const { paths, components: { schemas } } = require(options.schemaFile);
  if (!schemas?.WidgetPreset) {
    return 'export const generatedAPI = api;';
  }
  assert(schemas.Widget);
  assert(schemas.ObjectMeta);
  assert.equal(schemas.Widget.properties.spec.$ref, '#/components/schemas/WidgetSpec');
  assert.equal(schemas.Widget.properties.metadata.$ref, '#/components/schemas/ObjectMeta');
  assert.equal(paths['/namespaces/-/widgets/{name}'].get.responses[200].content['application/json'].schema.$ref,
    '#/components/schemas/Widget');
  assert.equal(options.apiFile, './baseAPI.gen.ts');
  assert.equal(options.exportName, 'generatedAPI');
  assert.equal(options.tag, true);
  assert.deepEqual(options.hooks, { queries: true, lazyQueries: true, mutations: true });
  assert.equal(paths['/widgetpresets'].get.operationId, 'listWidgetPreset');
  assert.equal(paths['/namespaces/-/widgets/{name}/describe'].get.operationId, 'describeWidget');
  const item = paths['/namespaces/-/widgets/{name}'];
  const params = [...(item.parameters || []), ...(item.get.parameters || [])];
  assert(params.some(p => p.name === 'name'));
  assert(!params.some(p => p.name === 'namespace'));
  assert(!options.filterEndpoints('', { path: '/namespaces/-/widgets/search' }));
  return 'export const generatedAPI = api;';
};
`)

	files, err := generateKindsCue(parser, cfg)
	require.NoError(t, err)
	clients := make(map[string][]string)
	for _, f := range files {
		dir, err := filepath.Rel(cfg.Codegen.RTKGenPath, filepath.Dir(f.RelativePath))
		require.NoError(t, err)
		key := filepath.ToSlash(dir)
		clients[key] = append(clients[key], filepath.Base(f.RelativePath))
		if key == "testapp.ext.grafana.app/v1alpha1" && filepath.Base(f.RelativePath) == "openapi.json" {
			require.Contains(t, string(f.Data), "greetPerson")
		}
		if key != "testapp-app/v1" {
			continue
		}
		if filepath.Base(f.RelativePath) == "openapi.json" {
			require.Contains(t, string(f.Data), "/apis/testapp-app/v1/namespaces/{namespace}/widgets")
			require.Contains(t, string(f.Data), `"id": "testapp-app"`)
			continue
		}
		require.True(t, hasGeneratedHeader(f.Data))
		if filepath.Base(f.RelativePath) == "baseAPI.gen.ts" {
			require.Contains(t, string(f.Data), `API_GROUP = "testapp-app"`)
			require.Contains(t, string(f.Data), `API_VERSION = "v1"`)
			require.Contains(t, string(f.Data), "getAPINamespace()")
		} else {
			require.Contains(t, string(f.Data), "export const generatedAPI")
		}
	}
	require.Len(t, clients, 4)
	for _, key := range []string{"testapp-app/v1", "testapp-app/v1alpha1", "testapp.ext.grafana.app/v1alpha1", "testapp-app.datasource.grafana.app/v0alpha1"} {
		require.ElementsMatch(t, []string{"openapi.json", "baseAPI.gen.ts", "endpoints.gen.ts"}, clients[key])
	}
}

func TestRTKVersionOverrides(t *testing.T) {
	source, err := cuekind.LoadCue(os.DirFS("../../../testapp/kinds"))
	require.NoError(t, err)
	source.Root = source.Root.Context().CompileString(`plugin: {
		id: "sample-app"
		server: true
		title: "Sample"
		description: "Sample plugin"
		apis: "sample.ext.grafana.app": versions: {
			v1: codegen: rtk: true
			v2: codegen: rtk: false
			v3: served: false
		}
	}`)
	parser, err := cuekind.NewParser(source)
	require.NoError(t, err)
	apis, err := parser.ParseTypes()
	require.NoError(t, err)
	installRTKGenerator(t, `exports.generateEndpoints = async () => 'export const generatedAPI = api;';`)
	for _, root := range []string{"", "clients"} {
		cfg := &config.CodegenConfig{TsGenPath: "types", RTKGenPath: root}
		files, err := generateRTKClients(apis[0], cfg)
		require.NoError(t, err)
		require.Len(t, files, 3)
		if root == "" {
			root = filepath.Join("types", "rtk")
		}
		for _, file := range files {
			require.Equal(t, filepath.Join(root, "sample.ext.grafana.app", "v1"), filepath.Dir(file.RelativePath))
		}
	}
}

func TestRTKSchemaNames(t *testing.T) {
	installRTKGenerator(t, `
exports.generateEndpoints = async ({ schemaFile }) => JSON.stringify(require(schemaFile).components.schemas);
`)
	raw := []byte(`{
	  "paths": {},
	  "components": {"schemas": {
	    "com.github.grafana.dashboard.v1.SearchResults": {
	      "items": {"$ref": "#/components/schemas/com.github.grafana.search.v1.SearchResults"}
	    },
	    "com.github.grafana.search.v1.SearchResults": {"type": "string"},
	    "com.github.grafana.dashboard.v2.SearchResults": {"type": "boolean"},
	    "pkg~1types.Raw": {"$ref": "#/components/schemas/pkg~1types.Raw"}
	  }}
	}`)
	out, err := generateRTKEndpoints(raw, "dashboard.grafana.app", "v1", ".")
	require.NoError(t, err)
	_, schemas, ok := strings.Cut(string(out), "\n")
	require.True(t, ok)
	require.JSONEq(t, `{
	  "DashboardSearchResults": {"items":{"$ref":"#/components/schemas/SearchResults"}},
	  "SearchResults": {"type":"string"},
	  "DashboardSearchResults2": {"type":"boolean"},
	  "pkg/types.Raw": {"$ref":"#/components/schemas/pkg~1types.Raw"}
	}`, schemas)
}
