package cuekind

import (
	"bytes"
	"encoding/json/v2"
	"strings"
	"testing"

	"cuelang.org/go/cue/cuecontext"
	"github.com/stretchr/testify/require"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/grafana/grafana-plugin-sdk-go/v3/openapi"
)

// sampleAPIs declares an external API group and the Settings kind in the plugin-ID group.
var sampleAPIs = `apis: {"sample.ext.grafana.app": {versions: v1: {}}, ` + settingsAPICue("sample-app") + `}`

var samplePlugin = `plugin: {
	id: "sample-app"
 title: "Sample"
 description: "Sample plugin description."
	server: true
	` + sampleAPIs + `
	runnable: [{target: "watcher", description: "Observe upstream changes."}]
}`

func pluginParser(t *testing.T, source string) *Parser {
	t.Helper()
	c, err := FromCueValue(cuecontext.New().CompileString(source))
	require.NoError(t, err)
	p, err := NewParser(c)
	require.NoError(t, err)
	return p
}

func TestPluginManifestGeneration(t *testing.T) {
	p := pluginParser(t, samplePlugin)
	apis, _, err := p.ParsePlugin(true)
	require.NoError(t, err)
	require.Len(t, apis, 2)
	require.Equal(t, "sampleapp", apis[0].Group)
	require.Equal(t, "sample-app", apis[0].FullGroup)
	require.Equal(t, "sample", apis[1].Group)
	require.Equal(t, "sample.ext.grafana.app", apis[1].FullGroup)
	raw, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	manifest, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, "sample-app", manifest.ID)
	require.Equal(t, "Sample", manifest.Title)
	require.Equal(t, "Sample plugin description.", manifest.Description)
	require.True(t, manifest.Server)
	require.Equal(t, []sdkmanifest.Runnable{{Target: "watcher", Description: "Observe upstream changes."}}, manifest.Runnables)
	require.Len(t, manifest.APIs, 2)
	require.Equal(t, "sample-app", manifest.APIs[0].Group)
	require.Equal(t, "sample.ext.grafana.app", manifest.APIs[1].Group)
	require.True(t, bytes.HasPrefix(raw, []byte(`{
  "apiVersion": "apps.grafana.app/v1alpha1",
  "kind": "PluginManifest",`)), string(raw))
	require.NotContains(t, string(raw), `"kind": "GroupDefinition"`)
	require.Equal(t, 1, bytes.Count(raw, []byte(`"apiVersion": "apps.grafana.app/v1alpha1"`)))
}

func TestPluginManifestRejectsInvalidRoots(t *testing.T) {
	tests := map[string]string{
		"array":              strings.Replace(samplePlugin, sampleAPIs, `apis: [{appName: "sample-app", versions: v1: {}}]`, 1),
		"group conflict":     strings.Replace(samplePlugin, `{versions: v1: {}}`, `{appName: "sample-app", groupOverride: "other.ext.grafana.app", versions: v1: {}}`, 1),
		"old root":           `plugin: {appName: "sample-app", versions: v1: {}}`,
		"wire envelope":      `plugin: {apiVersion: "apps.grafana.app/v1alpha1", kind: "PluginManifest", spec: {id: "sample-app", server: true, apis: []}}`,
		"missing server":     strings.Replace(samplePlugin, "server: true", "", 1),
		"missing APIs":       strings.Replace(samplePlugin, sampleAPIs, "", 1),
		"unknown property":   strings.Replace(samplePlugin, "server: true", "server: true, typo: true", 1),
		"invalid runnable":   strings.Replace(samplePlugin, "watcher", "../watcher", 1),
		"duplicate runnable": strings.Replace(samplePlugin, `target: "watcher", description: "Observe upstream changes."`, `target: "watcher"}, {target: "watcher"`, 1),
		"unsafe API":         strings.Replace(samplePlugin, "sample.ext.grafana.app", "../sample.ext.grafana.app", 1),
		"unowned API":        strings.Replace(samplePlugin, "sample.ext.grafana.app", "foreign.example.com", 1),
	}
	for name, source := range tests {
		t.Run(name, func(t *testing.T) {
			p := pluginParser(t, source)
			_, _, err := p.ParsePlugin(true)
			require.Error(t, err)
			_, err = p.PluginManifestJSON("plugin", true)
			require.Error(t, err)
		})
	}
}

func TestPluginAPIMapOrdering(t *testing.T) {
	first := `plugin: {id: "sample-app", server: true, apis: {
		"zulu.ext.grafana.app": {versions: v1: {}}
		"alpha.ext.grafana.app": {versions: v1: {}}
		` + settingsAPICue("sample-app") + `
	}}`
	second := `plugin: {id: "sample-app", server: true, apis: {
		` + settingsAPICue("sample-app") + `
		"alpha.ext.grafana.app": {versions: v1: {}}
		"zulu.ext.grafana.app": {versions: v1: {}}
	}}`
	raw, err := pluginParser(t, first).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	reordered, err := pluginParser(t, second).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	require.Equal(t, string(raw), string(reordered))
	manifest, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Len(t, manifest.APIs, 3)
	require.Equal(t, "alpha.ext.grafana.app", manifest.APIs[0].Group)
	require.Equal(t, "sample-app", manifest.APIs[1].Group)
	require.Equal(t, "zulu.ext.grafana.app", manifest.APIs[2].Group)
}

func TestPluginIDAPIMapKey(t *testing.T) {
	p := pluginParser(t, strings.Replace(samplePlugin, "sample.ext.grafana.app", "sample-app", 1))
	raw, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	manifest, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, "sample-app", manifest.APIs[0].Group)
}

func TestGroupPreferredVersion(t *testing.T) {
	const versions = `versions: {v1: {}, v2: {}}`
	for _, tc := range []struct {
		name, group, want, errorText string
	}{
		{name: "explicit", group: `preferredVersion: "v1", ` + versions, want: "v1"},
		{name: "fallback", group: versions, want: "v2"},
		{name: "unknown", group: `preferredVersion: "v3", ` + versions, errorText: "unknown preferred version"},
		{name: "boolean", group: `preferredVersion: true, ` + versions, errorText: "preferredVersion"},
		{name: "old marker", group: `versions: v1: {preferred: true}`, errorText: "set preferredVersion on the API group"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := strings.Replace(samplePlugin, "versions: v1: {}", tc.group, 1)
			p := pluginParser(t, source)
			parsed, _, err := p.ParsePlugin(true)
			if tc.errorText != "" {
				require.ErrorContains(t, err, tc.errorText)
				_, err = p.PluginManifestJSON("plugin", true)
				require.ErrorContains(t, err, tc.errorText)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, parsed[1].PreferredVersion)
			raw, err := p.PluginManifestJSON("plugin", true)
			require.NoError(t, err)
			manifest, err := manifestio.Read(bytes.NewReader(raw))
			require.NoError(t, err)
			require.Equal(t, tc.want, manifest.APIs[1].PreferredVersion)
			require.Equal(t, "v0alpha1", manifest.APIs[0].PreferredVersion)
		})
	}
}

func TestVersionRewrite(t *testing.T) {
	for _, target := range []string{"v1alpha1", `"v1alpha1"`} {
		p := pluginParser(t, `plugin: {id: "sample-app", server: true, apis: {
			"sample.ext.grafana.app": versions: {
				v1alpha1: {}
				v0alpha1: {rewrite: `+target+`}
			}
			`+settingsAPICue("sample-app")+`
		}}`)
		parsed, _, err := p.ParsePlugin(true)
		require.NoError(t, err)
		require.Len(t, parsed[1].Versions, 1, "aliases must not reach type generators")
		raw, err := p.PluginManifestJSON("plugin", true)
		require.NoError(t, err)
		manifest, err := manifestio.Read(bytes.NewReader(raw))
		require.NoError(t, err)
		require.Len(t, manifest.APIs[1].Versions, 2)
		require.Equal(t, "v1alpha1", manifest.APIs[1].Versions[0].Rewrite)
		require.False(t, manifest.APIs[1].Versions[0].Served)
	}
}

func TestInvalidVersionRewrite(t *testing.T) {
	for _, versions := range []string{
		`v1: {}, v0: {rewrite: "missing"}`,
		`v1: {}, v0: {rewrite: "v0"}`,
		`v1: {}, v0: {rewrite: "v1"}, v2: {rewrite: "v0"}`,
		`v0: {rewrite: "v1"}, v1: {rewrite: "v0"}`,
		`v1: {}, v0: {rewrite: v1, preferred: true}`,
		`v1: {}, v0: {rewrite: v1, kinds: []}`,
		`v1: {}, v0: {rewrite: 123}`,
	} {
		t.Run(versions, func(t *testing.T) {
			p := pluginParser(t, `plugin: {id: "sample-app", server: true, apis: {
				"sample.ext.grafana.app": versions: {`+versions+`}
			}}`)
			_, _, err := p.ParsePlugin(true)
			require.Error(t, err)
		})
	}
}

func TestPluginAPISharedPrefix(t *testing.T) {
	p := pluginParser(t, `plugin: {id: "sample-app", server: true, apis: {
  "sample-app": {versions: v1: {}, kinds: Settings: `+settingsKindCue+`}
  "sample.extra.ext.grafana.app": {versions: v1: {}}
  "sample.more.ext.grafana.app": {versions: v1: {}}
 }}`)
	raw, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "GroupDefinition")
	doc, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	var names []string
	for _, api := range doc.APIs {
		names = append(names, api.Group)
	}
	require.ElementsMatch(t, []string{"sample-app", "sample.extra.ext.grafana.app", "sample.more.ext.grafana.app"}, names)
}

func TestPluginManifestFieldOrder(t *testing.T) {
	for _, fields := range []string{
		`id: "sample-app", title: "Example", apis: {"sample-app": {versions: v1: {}, kinds: Settings: ` + settingsKindCue + `}}, server: true, runnable: [{description: "Watch", target: "watcher"}]`,
		`runnable: [{description: "Watch", target: "watcher"}], server: true, apis: {"sample-app": {versions: v1: {}, kinds: Settings: ` + settingsKindCue + `}}, title: "Example", id: "sample-app"`,
	} {
		p := pluginParser(t, "plugin: {"+fields+"}")
		raw, err := p.PluginManifestJSON("plugin", true)
		require.NoError(t, err)
		again, err := p.PluginManifestJSON("plugin", true)
		require.NoError(t, err)
		require.Equal(t, raw, again)
		names := []string{"id", "title", "apis", "server", "runnable"}
		if strings.HasPrefix(fields, "runnable") {
			names = []string{"runnable", "server", "apis", "title", "id"}
		}
		previous := -1
		for _, name := range names {
			index := strings.Index(string(raw), "\n    \""+name+"\":")
			require.Greater(t, index, previous, "%s must follow the preceding CUE field", name)
			previous = index
		}
		require.Less(t, strings.Index(string(raw), `"description":`), strings.Index(string(raw), `"target":`))
	}
}

func TestPluginIDSuffix(t *testing.T) {
	// Every ID has at most 63 characters, and an app's ID, which names its settings group, has no dots.
	for _, id := range []string{"example-app", "example-datasource", "org.example-datasource",
		strings.Repeat("a", 59) + "-app", strings.Repeat("a", 52) + "-datasource"} {
		apis := ""
		if strings.HasSuffix(id, "-app") {
			apis = settingsAPICue(id)
		}
		p := pluginParser(t, `plugin: {id:"`+id+`", server:false, apis:{`+apis+`}}`)
		_, err := p.PluginManifestJSON("plugin", true)
		require.NoError(t, err, id)
	}
	for _, id := range []string{"example", "example-panel", "app.grafana.app", "Example-app", "org..example-app", "org.example-app",
		strings.Repeat("a", 60) + "-app", strings.Repeat("a", 53) + "-datasource"} {
		p := pluginParser(t, `plugin: {id:"`+id+`", server:false, apis:{}}`)
		_, err := p.PluginManifestJSON("plugin", true)
		require.Error(t, err, id)
	}
}

func TestDataSourceKindConstraints(t *testing.T) {
	for _, tc := range []struct {
		name, kind, fields, wantError string
	}{
		{name: "defaults", kind: "DataSource"},
		{name: "explicit", kind: "DataSource", fields: `resource: "datasources"`},
		{name: "wrong resource", kind: "DataSource", fields: `resource: "sources"`, wantError: `DataSource resource must be "datasources"`},
		{name: "cluster scoped", kind: "DataSource", fields: `clusterScoped: {}`, wantError: "DataSource must be namespaced"},
		{name: "other kind unaffected", kind: "Widget", fields: `resource: "sources", clusterScoped: {}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			versionFields := ""
			if tc.kind == "DataSource" {
				versionFields = `, health: {}`
				if tc.name != "wrong resource" {
					versionFields += `, query: {}`
				}
			}
			p := pluginParser(t, `plugin: {
				id: "sample-app", server: true,
				apis: {"sample-app": {versions: v1: {}, kinds: {"`+tc.kind+`": {`+tc.fields+`
 versions: v1: {schema: spec: {}`+versionFields+`}}, Settings: `+settingsKindCue+`}}}
			}`)
			raw, err := p.PluginManifestJSON("plugin", true)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				require.Empty(t, raw)
				_, _, err = p.ParsePlugin(true)
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			manifest, err := manifestio.Read(bytes.NewReader(raw))
			require.NoError(t, err)
			if tc.kind == "DataSource" {
				kind := manifest.APIs[0].Kinds[tc.kind]
				require.Equal(t, "datasources", kind.Resource)
				require.Nil(t, kind.ClusterScoped)
			}
		})
	}
}

func TestSettingsAndDataSourceRequiredCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name, kind, resource, shared, fields, wantError string
	}{
		{name: "settings default namespace", kind: "Settings", resource: "app", fields: `health: {}`},
		{name: "settings cluster scope", kind: "Settings", resource: "app", shared: `clusterScoped: {},`, fields: `health: {}`, wantError: "Settings with resource app must be namespaced"},
		{name: "settings missing health", kind: "Settings", resource: "app", wantError: "health: field is required"},
		{name: "settings disabled health", kind: "Settings", resource: "app", fields: `health: {endpoint: false}`, wantError: "health.endpoint"},
		{name: "other settings resource", kind: "Settings", resource: "settings", shared: `clusterScoped: {},`},
		{name: "datasource missing health", kind: "DataSource", resource: "datasources", fields: `query: {}`, wantError: "health: field is required"},
		{name: "datasource missing query", kind: "DataSource", resource: "datasources", fields: `health: {}`, wantError: "query: field is required"},
		{name: "datasource disabled health", kind: "DataSource", resource: "datasources", fields: `health: {endpoint: false}, query: {}`, wantError: "health.endpoint"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The app/Settings case is the plugin's own Settings kind. Other kinds go in an
			// external group, beside the Settings kind every app plugin declares.
			kind := `{resource: "` + tc.resource + `", ` + tc.shared + `versions:v1:{schema: spec: {}, ` + tc.fields + `}}`
			apis := `"sample-app": {versions: v1: {}, kinds: "` + tc.kind + `": ` + kind + `}`
			if tc.kind != "Settings" || tc.resource != "app" {
				apis = `"sample.ext.grafana.app": {versions: v1: {}, kinds: "` + tc.kind + `": ` + kind + `}, ` + settingsAPICue("sample-app")
			}
			p := pluginParser(t, `plugin: {
				id: "sample-app", server: true,
				apis: {`+apis+`}
			}`)
			raw, err := p.PluginManifestJSON("plugin", true)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				require.Empty(t, raw)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestPluginManifestRejectsConversionWebhookProps(t *testing.T) {
	p := pluginParser(t, `plugin: {
		id: "sample-app", server: true,
		apis: {"sample-app": {versions: v1: {}, kinds: Widget: versions: v1: { schema: spec: title: string,
			conversionWebhookProps: {url: "https://example.com/convert"}
		}}}
	}`)
	raw, err := p.PluginManifestJSON("plugin", true)
	require.ErrorContains(t, err, "conversionWebhookProps")
	require.Empty(t, raw)
}

func TestPluginConfigIsBuildOnly(t *testing.T) {
	plain, err := pluginParser(t, samplePlugin).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	p := pluginParser(t, samplePlugin+"\nplugin: config: {endpoint: string, propertyX: int & >=0 & <=100 | *50}")
	configured, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	require.Equal(t, plain, configured)
	require.True(t, p.PluginConfig("plugin").Exists())
}

func TestSpecMetadataIsReserved(t *testing.T) {
	for _, field := range []string{"metadata: {name: string}", "metadata?: string"} {
		p := pluginParser(t, `plugin: {
			id: "sample-app", server: true,
			apis: "sample-app": {versions: v1: {}, kinds: {Widget: versions: v1: { schema: spec: {`+field+`}
			}, Settings: `+settingsKindCue+`}}
		}`)
		_, _, err := p.ParsePlugin(true)
		require.ErrorContains(t, err, "spec.metadata is not allowed")
	}
}

func dataSourceParser(t *testing.T, declaration string) *Parser {
	t.Helper()
	return pluginParser(t, `plugin: {
		id: "sample-datasource", server: true,
		apis: "sample-datasource.datasource.grafana.app": {versions: v1: {}, kinds: DataSource: versions: v1: { health: {}, query: {}
			`+declaration+`
		}}
	}`)
}

func TestInvalidDataSourceSpec(t *testing.T) {
	for _, tc := range []struct {
		spec, wantError string
	}{
		{"schema: spec: jsonData: string", "jsonData"},
		{"schema: spec: jsonData?: string", "jsonData"},
		{"schema: spec: [string]: string", "schema.spec.jsonData"},
		{"schema: spec: metadata: {name: string}", "spec.metadata is not allowed"},
		{"schema: spec: someproperty: string", "schema.spec.jsonData"},
		{"schema: spec: title: string", "schema.spec.jsonData"},
		{"schema: spec: {jsonData: {}, url?: string}", "schema.spec.jsonData"},
		{"schema: spec: url: string", "schema.spec.jsonData"},
		{"schema: spec?: {url: string}", "schema.spec.jsonData"},
		{`schema: spec: [=~"^url$"]: int`, "schema.spec.jsonData"},
		{"schema: spec: access?: \"proxy\"", "schema.spec.jsonData"},
		{"schema: spec: title: \"fixed\"", "schema.spec.jsonData"},
	} {
		t.Run(tc.spec, func(t *testing.T) {
			p := dataSourceParser(t, tc.spec)
			_, err := p.PluginManifestJSON("plugin", true)
			require.ErrorContains(t, err, tc.wantError)
			_, err = p.ParseTypes()
			require.ErrorContains(t, err, tc.wantError)
		})
	}
}

func TestDefaultDataSourceJSONData(t *testing.T) {
	for _, declaration := range []string{"", "schema: spec: jsonData: {}", "schema: spec: jsonData: {...}", "schema: spec: jsonData: {[string]: _}"} {
		raw, err := dataSourceParser(t, declaration).PluginManifestJSON("plugin", true)
		require.NoError(t, err)
		require.NotContains(t, string(raw), `"schemas"`)
		m, err := manifestio.Read(bytes.NewReader(raw))
		require.NoError(t, err)
		require.Nil(t, m.APIs[0].Kinds["DataSource"].Versions["v1"].Schema)
		doc, err := openapi.Build(&m.APIs[0], "v1", openapi.BuildOptions{})
		require.NoError(t, err)
		require.True(t, doc.Components.Schemas["DataSourceSpec"].Properties["jsonData"].AdditionalProperties.Allows)
	}
}

func TestConstrainedDataSourceJSONData(t *testing.T) {
	for _, declaration := range []string{"close({})", "{[string]: string}"} {
		raw, err := dataSourceParser(t, "schema: spec: jsonData: "+declaration).PluginManifestJSON("plugin", true)
		require.NoError(t, err)
		m, err := manifestio.Read(bytes.NewReader(raw))
		require.NoError(t, err)
		schema := m.APIs[0].Kinds["DataSource"].Versions["v1"].Schema
		require.NotNil(t, schema)
		components, err := openapi.Components(schema)
		require.NoError(t, err)
		data := components.Schemas["DataSourceJsonData"].Value
		require.Error(t, data.VisitJSON(map[string]any{"other": true}))
		require.Equal(t, declaration != "close({})", data.VisitJSON(map[string]any{"other": "value"}) == nil)
	}
}

func TestDataSourceSpec(t *testing.T) {
	for _, tc := range []struct {
		name, declaration string
		open              bool
	}{
		{"typed", "schema: spec: jsonData: {region?: string}", false},
		{"open", "schema: spec: jsonData: {region?: string, [string]: _}", true},
		{"optional", "schema: spec: jsonData?: {region: string}", false},
		{"reference", "#Config: {region?: string, [string]: _}, schema: spec: jsonData: #Config", true},
		{"status and nested url", "schema: {status: state: string, spec: jsonData: {region?: string, url?: string}}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := dataSourceParser(t, tc.declaration)
			raw, err := p.PluginManifestJSON("plugin", true)
			require.NoError(t, err)
			manifest, err := manifestio.Read(bytes.NewReader(raw))
			require.NoError(t, err)
			components, err := openapi.Components(manifest.APIs[0].Kinds["DataSource"].Versions["v1"].Schema)
			require.NoError(t, err)
			require.NotContains(t, components.Schemas, "DataSource")
			require.NotContains(t, components.Schemas, "spec")
			require.Contains(t, components.Schemas, "DataSourceJsonData")
			data := components.Schemas["DataSourceJsonData"].Value
			doc, err := openapi.Build(&manifest.APIs[0], "v1", openapi.BuildOptions{})
			require.NoError(t, err)
			spec := doc.Components.Schemas["DataSourceSpec"]
			require.ElementsMatch(t, []string{"title", "jsonData"}, spec.Required)
			require.Len(t, spec.Properties, 10)
			require.Equal(t, []any{"direct", "proxy"}, spec.Properties["access"].Enum)
			require.Contains(t, spec.Properties["jsonData"].Properties, "region")
			for _, name := range []string{"title", "url", "user", "database", "basicAuthUser"} {
				require.Equal(t, "string", spec.Properties[name].Type[0], name)
			}
			for _, name := range []string{"basicAuth", "readOnly", "withCredentials"} {
				require.Equal(t, "boolean", spec.Properties[name].Type[0], name)
			}
			require.True(t, data.Type.Is("object"))
			require.Error(t, data.VisitJSON(map[string]any{"region": true}))
			err = data.VisitJSON(map[string]any{"region": "west", "other": []any{true, "x"}})
			if tc.open {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestPluginRequiresVersions(t *testing.T) {
	for _, tc := range []struct{ group, want string }{
		{`v1: {}`, "requires a versions map"},
		{`versions: v1: kinds: []`, "move versions.v1.kinds"},
		{`versions: v1: {}, kinds: Widget: versions: v2: {}`, "unknown or rewrite version"},
		{`versions: {v1: {}, v0: rewrite: v1}, kinds: Widget: versions: v0: {}`, "unknown or rewrite version"},
		{`versions: v1: {}, v2: {}`, "move v2 under versions"},
	} {
		source := strings.Replace(samplePlugin, "versions: v1: {}", tc.group, 1)
		_, err := pluginParser(t, source).ParseTypes()
		require.ErrorContains(t, err, tc.want)
	}
}

func TestStrictPluginAPIFields(t *testing.T) {
	for _, field := range []string{
		`appName:"old"`,
		`appDisplayName:"old"`,
		`groupOverride:"sample.ext.grafana.app"`,
		`hooks:{}`,
		`conversions:[{engine:"plugin"}]`,
		`unknown:true`,
		`versions: v1: {typo:true}`,
		`versions: v1: codegen: ts: rtk: true`,
		`kinds: Widget: versions: v1: {schema:spec:{}, codegen:rtk:true}`,
		`kinds: Widget: versions: v1: {schema:spec:{}, operatorState:true}`,
		`kinds: Widget: {operatorState:"yes", versions: v1:schema:spec:{}}`,
		`versions: next: {}`,
		`kinds: Widget: versions:v1:{schema:spec:{},hooks:{}}`,
		`kinds: Widget: versions:v1:{schema:spec:{},mutation:{}}`,
		`kinds: Widget: versions:v1:{schema:spec:{},kind:"Widget"}`,
		`kinds: Widget:{clusterScoped:{},folderScoped:true,versions:v1:schema:spec:{}}`,
	} {
		t.Run(field, func(t *testing.T) {
			p := pluginParser(t, samplePlugin+`
plugin: apis: "sample.ext.grafana.app": {`+field+`}`)
			_, err := p.PluginManifestJSON("plugin", true)
			require.Error(t, err)
		})
	}
}

func TestRTKPerGroupVersion(t *testing.T) {
	decl := samplePlugin + `
plugin: apis: "sample.ext.grafana.app": versions: {v1: {}, v2: {}}`
	p := pluginParser(t, decl+`
plugin: apis: "sample.ext.grafana.app": versions: v1: codegen: rtk: true`)
	apis, _, err := p.ParsePlugin(true)
	require.NoError(t, err)
	require.Nil(t, apis[0].Versions["v0alpha1"].Codegen.RTK)
	require.Equal(t, new(true), apis[1].Versions["v1"].Codegen.RTK)
	require.Nil(t, apis[1].Versions["v2"].Codegen.RTK)

	plain, err := pluginParser(t, decl).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	configured, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	require.Equal(t, plain, configured)
}

func TestPreferredVersion(t *testing.T) {
	for _, tc := range []struct{ decl, want string }{
		{`versions:{v10:{},v2:{}}`, "v10"},
		{`versions:{v10:{served:false},v2:{}}`, "v2"},
		{`versions:{v0:{served:false}}`, ""},
		{`versions:{v1alpha1:{},v1:{},v2beta1:{}}`, "v1"},
		{`versions:{v1beta2:{},v1beta10:{},v2alpha1:{},v3:rewrite:v1beta2}`, "v1beta10"},
		{`versions:{v1:{},v2:{}}, preferredVersion:"v1"`, "v1"},
	} {
		p := pluginParser(t, `plugin:{id:"test-datasource",server:false,apis:"test-datasource":{`+tc.decl+`}}`)
		b, err := p.PluginManifestJSON("plugin", true)
		require.NoError(t, err)
		doc, err := manifestio.Read(bytes.NewReader(b))
		require.NoError(t, err)
		require.Equal(t, tc.want, doc.APIs[0].PreferredVersion)
	}
}

func TestTypesOnlyPluginIdentity(t *testing.T) {
	const api = `plugin: apis: "apps.grafana.app": versions: v1: {}`
	p := pluginParser(t, api+`
plugin: {id: "invalid", server:false}`)
	_, err := p.ParseTypes()
	require.Error(t, err)

	p = pluginParser(t, api+`
plugin: {id: "example-datasource", server:false}`)
	_, err = p.ParseTypes()
	require.NoError(t, err)
	_, _, err = p.ParsePlugin(true)
	require.ErrorContains(t, err, "must match plugin ID")
}

func TestInvalidGroupVersions(t *testing.T) {
	for _, tc := range []struct{ decl, want string }{
		{`versions:v01:{}`, "invalid API version"},
		{`versions:{v1:{},v00:rewrite:v1}`, "invalid API version"},
		{`versions:v1alpha01:{}`, "invalid API version"},
		{`versions:v2beta00:{}`, "invalid API version"},
		{`versions:{v1:{},v2:{served:false}},preferredVersion:"v2"`, "must be served"},
		{`versions:v1:{},kinds:Widget:versions:v1:{schema:spec:{},secure:[{key:"token",typo:true}]}`, "typo"},
	} {
		t.Run(tc.decl, func(t *testing.T) {
			p := pluginParser(t, `plugin:{id:"test-datasource",server:false,apis:"test-datasource":{`+tc.decl+`}}`)
			_, err := p.ParseTypes()
			require.ErrorContains(t, err, tc.want)
			_, err = p.PluginManifestJSON("plugin", true)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestPrinterColumns(t *testing.T) {
	p := pluginParser(t, `plugin: {id: "sample-app", server: true, apis: {
		"sample.ext.grafana.app": {
			versions: v1: {}
			kinds: Widget: versions: v1: {
				schema: spec: title: string
				additionalPrinterColumns: [
					{name: "Title", type: "string", jsonPath: ".spec.title"},
					{name: "Age", type: "date", format: "date-time", description: "Creation time", priority: 1, jsonPath: ".metadata.creationTimestamp"},
				]
			}
		}
		`+settingsAPICue("sample-app")+`
	}}`)
	raw, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	manifest, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	var group *sdkmanifest.GroupDefinition
	for i := range manifest.APIs {
		if manifest.APIs[i].Group == "sample.ext.grafana.app" {
			group = &manifest.APIs[i]
		}
	}
	require.NotNil(t, group)
	require.Equal(t, []sdkmanifest.AdditionalPrinterColumn{
		{Name: "Title", Type: "string", JSONPath: ".spec.title"},
		{Name: "Age", Type: "date", Format: "date-time", Description: "Creation time", Priority: new(int32(1)), JSONPath: ".metadata.creationTimestamp"},
	}, group.Kinds["Widget"].Versions["v1"].AdditionalPrinterColumns)

	var written bytes.Buffer
	require.NoError(t, manifestio.Write(&written, manifest))
	restored, err := manifestio.Read(&written)
	require.NoError(t, err)
	require.Equal(t, manifest, restored)
}

func TestPluginManifestOmitsDefaultSchemas(t *testing.T) {
	source := `plugin: {
		id: "example-datasource"
		server: true
		apis: "example.ext.grafana.app": {
			versions: v1: {}
			kinds: {
			Plain: versions: v1: {}
			Open: versions: v1: schema: spec: {...}
			Titled: versions: v1: schema: spec: title: string
			}
		}
	}`
	raw, err := pluginParser(t, source).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	var doc struct {
		Spec struct {
			APIs []struct {
				Kinds map[string]struct {
					Versions map[string]map[string]any `json:"versions"`
				} `json:"kinds"`
			} `json:"apis"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(raw, &doc))
	kinds := doc.Spec.APIs[0].Kinds
	require.NotContains(t, kinds["Plain"].Versions["v1"], "schemas")
	require.NotContains(t, kinds["Open"].Versions["v1"], "schemas")
	require.Contains(t, kinds["Titled"].Versions["v1"], "schemas")
}
