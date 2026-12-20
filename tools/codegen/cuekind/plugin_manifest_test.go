package cuekind

import (
	"bytes"
	"strings"
	"testing"

	"cuelang.org/go/cue/cuecontext"
	"github.com/stretchr/testify/require"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/openapi"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

// sampleAPIs declares an external API group and the Settings kind in the plugin-ID group.
var sampleAPIs = `apis: {"sample.ext.grafana.app": {v1: kinds: []}, ` + settingsAPICue("sample-app") + `}`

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
	p, err := NewParser(c, true)
	require.NoError(t, err)
	return p
}

func TestPluginManifestGeneration(t *testing.T) {
	p := pluginParser(t, samplePlugin)
	apis, err := p.PluginManifestParser().Parse()
	require.NoError(t, err)
	require.Len(t, apis, 2)
	raw, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, "sample-app", manifest.ID)
	require.Equal(t, "Sample", manifest.Title)
	require.Equal(t, "Sample plugin description.", manifest.Description)
	require.True(t, manifest.Server)
	require.Equal(t, []sdkapp.Runnable{{Target: "watcher", Description: "Observe upstream changes."}}, manifest.Runnables)
	require.Len(t, manifest.APIs, 2)
	require.Equal(t, "sample-app", manifest.APIs[0].Group)
	require.Equal(t, "sample.ext.grafana.app", manifest.APIs[1].Group)
	require.Contains(t, string(raw), `"kind": "PluginManifest"`)
	require.Contains(t, string(raw), `"apiVersion": "app.grafana.app/v1alpha1"`)
	require.Contains(t, string(raw), `"kind": "GroupDefinition"`)
	require.Contains(t, string(raw), `"apiVersion": "app.grafana.app/v1alpha1"`)
}

func TestPluginManifestRejectsInvalidRoots(t *testing.T) {
	tests := map[string]string{
		"array":              strings.Replace(samplePlugin, sampleAPIs, `apis: [{appName: "sample-app", versions: v1: kinds: []}]`, 1),
		"group conflict":     strings.Replace(samplePlugin, `{v1: kinds: []}`, `{appName: "sample-app", groupOverride: "other.ext.grafana.app", versions: v1: kinds: []}`, 1),
		"old root":           `plugin: {appName: "sample-app", versions: v1: kinds: []}`,
		"wire envelope":      `plugin: {apiVersion: "app.grafana.app/v1alpha1", kind: "PluginManifest", spec: {id: "sample-app", server: true, apis: []}}`,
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
			_, err := p.PluginManifestParser().Parse()
			require.Error(t, err)
			_, err = p.PluginManifestJSON("plugin", true)
			require.Error(t, err)
		})
	}
}

func TestPluginAPIMapOrdering(t *testing.T) {
	first := `plugin: {id: "sample-app", server: true, apis: {
		"zulu.ext.grafana.app": {v1: kinds: []}
		"alpha.ext.grafana.app": {v1: kinds: []}
		` + settingsAPICue("sample-app") + `
	}}`
	second := `plugin: {id: "sample-app", server: true, apis: {
		` + settingsAPICue("sample-app") + `
		"alpha.ext.grafana.app": {v1: kinds: []}
		"zulu.ext.grafana.app": {v1: kinds: []}
	}}`
	raw, err := pluginParser(t, first).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	reordered, err := pluginParser(t, second).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	require.Equal(t, string(raw), string(reordered))
	manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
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
	manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, "sample-app", manifest.APIs[0].Group)
}

func TestPreferredVersionMarker(t *testing.T) {
	for _, tc := range []struct {
		name, versions, want, errorText string
	}{
		{name: "marked", versions: "v1: {kinds: []} & preferredVersion, v2: {kinds: []}", want: "v1"},
		{name: "fallback", versions: "v1: {kinds: []}, v2: {kinds: []}", want: "v2"},
		{name: "false", versions: "v1: {kinds: [], preferred: false}, v2: {kinds: []}", want: "v2"},
		{name: "multiple", versions: "v2: {kinds: []} & preferredVersion, v1: {kinds: []} & preferredVersion", errorText: "multiple versions marked preferred: v1, v2"},
		{name: "invalid", versions: `v1: {kinds: [], preferred: "yes"}`, errorText: "preferred marker must be a concrete boolean"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := `preferredVersion: {preferred: true}
			plugin: {id: "sample-app", server: true, apis: {
				"sample.ext.grafana.app": {` + tc.versions + `}
				` + settingsAPICue("sample-app") + `
			}}`
			p := pluginParser(t, source)
			parsed, err := p.PluginManifestParser().Parse()
			if tc.errorText != "" {
				require.ErrorContains(t, err, tc.errorText)
				_, err = p.PluginManifestJSON("plugin", true)
				require.ErrorContains(t, err, tc.errorText)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, parsed[1].Properties().PreferredVersion)
			raw, err := p.PluginManifestJSON("plugin", true)
			require.NoError(t, err)
			manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
			require.NoError(t, err)
			require.Equal(t, tc.want, manifest.APIs[1].PreferredVersion)
			require.NotContains(t, string(raw), `"preferred":`)
		})
	}
}

func TestPreferredVersionMarkerScope(t *testing.T) {
	p := pluginParser(t, `preferredVersion: {preferred: true}
	plugin: {id: "sample-app", server: true, apis: {
		"first.ext.grafana.app": {v1: {kinds: []} & preferredVersion}
		"second.ext.grafana.app": {v2: {kinds: []} & preferredVersion}
		`+settingsAPICue("sample-app")+`
	}}`)
	apis, err := p.PluginManifestParser().Parse()
	require.NoError(t, err)
	require.Equal(t, "v1", apis[0].Properties().PreferredVersion)
	require.Equal(t, "v2", apis[2].Properties().PreferredVersion)
}

func TestPreferredVersionMarkerConflict(t *testing.T) {
	for _, explicit := range []string{"v1", "v2"} {
		p := pluginParser(t, `plugin: {id: "sample-app", server: true, apis: {
			"sample.ext.grafana.app": {
				preferredVersion: "`+explicit+`"
				versions: {
					v1: {kinds: [], preferred: true}
					v2: {kinds: []}
				}
			}
			`+settingsAPICue("sample-app")+`
		}}`)
		_, err := p.PluginManifestParser().Parse()
		if explicit == "v1" {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, "preferred version marker conflicts with preferredVersion")
		}
	}
}

func TestVersionRewrite(t *testing.T) {
	for _, target := range []string{"v1alpha1", `"v1alpha1"`} {
		p := pluginParser(t, `plugin: {id: "sample-app", server: true, apis: {
			"sample.ext.grafana.app": {
				v1alpha1: {kinds: []}
				v0alpha1: {rewrite: `+target+`}
			}
			`+settingsAPICue("sample-app")+`
		}}`)
		parsed, err := p.PluginManifestParser().Parse()
		require.NoError(t, err)
		require.Len(t, parsed[1].Versions(), 1, "aliases must not reach type generators")
		raw, err := p.PluginManifestJSON("plugin", true)
		require.NoError(t, err)
		manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
		require.NoError(t, err)
		require.Len(t, manifest.APIs[1].Versions, 2)
		require.Equal(t, "v1alpha1", manifest.APIs[1].Versions[0].Rewrite)
		require.False(t, manifest.APIs[1].Versions[0].Served)
	}
}

func TestInvalidVersionRewrite(t *testing.T) {
	for _, versions := range []string{
		`v1: {kinds: []}, v0: {rewrite: "missing"}`,
		`v1: {kinds: []}, v0: {rewrite: "v0"}`,
		`v1: {kinds: []}, v0: {rewrite: "v1"}, v2: {rewrite: "v0"}`,
		`v0: {rewrite: "v1"}, v1: {rewrite: "v0"}`,
		`v1: {kinds: []}, v0: {rewrite: v1, preferred: true}`,
		`v1: {kinds: []}, v0: {rewrite: v1, kinds: []}`,
		`v1: {kinds: []}, v0: {rewrite: 123}`,
	} {
		t.Run(versions, func(t *testing.T) {
			p := pluginParser(t, `plugin: {id: "sample-app", server: true, apis: {
				"sample.ext.grafana.app": {`+versions+`}
			}}`)
			_, err := p.PluginManifestParser().Parse()
			require.Error(t, err)
		})
	}
}

func TestPluginAPISharedPrefix(t *testing.T) {
	p := pluginParser(t, `plugin: {id: "sample-app", server: true, apis: {
  "sample-app": {v1: kinds: [`+settingsKindCue+`]}
  "sample.extra.ext.grafana.app": {v1: kinds: []}
  "sample.more.ext.grafana.app": {v1: kinds: []}
 }}`)
	apis, err := p.PluginManifestParser().Parse()
	require.NoError(t, err)
	require.Len(t, apis, 3)
	files, err := ManifestGenerator(ManifestGeneratorConfig{Extension: "json"}).Generate(apis...)
	require.NoError(t, err)
	require.Len(t, files, 3)
	names := make(map[string]bool)
	for _, api := range apis {
		require.False(t, names[api.Properties().Group])
		names[api.Properties().Group] = true
	}
}

func TestPluginManifestFieldOrder(t *testing.T) {
	for _, fields := range []string{
		`id: "sample-app", title: "Example", apis: {"sample-app": {v1: kinds: [` + settingsKindCue + `]}}, server: true, runnable: [{description: "Watch", target: "watcher"}]`,
		`runnable: [{description: "Watch", target: "watcher"}], server: true, apis: {"sample-app": {v1: kinds: [` + settingsKindCue + `]}}, title: "Example", id: "sample-app"`,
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
	for _, id := range []string{"example-app", "example-datasource", "org.example-app"} {
		apis := ""
		if strings.HasSuffix(id, "-app") {
			apis = settingsAPICue(id)
		}
		p := pluginParser(t, `plugin: {id:"`+id+`", server:false, apis:{`+apis+`}}`)
		_, err := p.PluginManifestJSON("plugin", true)
		require.NoError(t, err, id)
	}
	for _, id := range []string{"example", "example-panel", "app.grafana.app", "Example-app", "org..example-app"} {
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
		{name: "explicit", kind: "DataSource", fields: `pluralName: "DataSources", resource: "datasources", namespaced: true`},
		{name: "wrong plural", kind: "DataSource", fields: `pluralName: "Sources", resource: "datasources"`, wantError: `DataSource pluralName must be "DataSources"`},
		{name: "wrong resource", kind: "DataSource", fields: `resource: "sources"`, wantError: `DataSource resource must be "datasources"`},
		{name: "cluster scoped", kind: "DataSource", fields: `namespaced: false`, wantError: "DataSource namespaced must be true"},
		{name: "other kind unaffected", kind: "Widget", fields: `pluralName: "Sources", resource: "sources", namespaced: false`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.kind == "DataSource" {
				tc.fields += `, health: {}`
				if tc.name != "wrong resource" {
					tc.fields += `, query: {}`
				}
			}
			p := pluginParser(t, `plugin: {
				id: "sample-app", server: true,
				apis: {"sample-app": {v1: kinds: [{kind: "`+tc.kind+`", schema: spec: {}, `+strings.Trim(tc.fields, ", ")+`}, `+settingsKindCue+`]}}
			}`)
			raw, err := p.PluginManifestJSON("plugin", true)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				require.Empty(t, raw)
				_, err = p.PluginManifestParser().Parse()
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
			require.NoError(t, err)
			if tc.kind == "DataSource" {
				kind := manifest.APIs[0].Kinds[tc.kind]
				require.Equal(t, "DataSources", kind.Plural)
				require.Equal(t, "datasources", kind.Resource)
				require.Equal(t, true, kind.Namespaced)
			}
		})
	}
}

func TestSettingsAndDataSourceRequiredCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name, kind, resource, fields, wantError string
	}{
		{name: "settings default namespace", kind: "Settings", resource: "app", fields: `health: {}`},
		{name: "settings explicit namespace", kind: "Settings", resource: "app", fields: `namespaced: true, health: {}`},
		{name: "settings cluster scope", kind: "Settings", resource: "app", fields: `namespaced: false, health: {}`, wantError: "Settings with resource app namespaced must be true"},
		{name: "settings missing health", kind: "Settings", resource: "app", wantError: "health: field is required"},
		{name: "settings disabled health", kind: "Settings", resource: "app", fields: `health: {endpoint: false}`, wantError: "health.endpoint"},
		{name: "other settings resource", kind: "Settings", resource: "settings", fields: `namespaced: false`},
		{name: "datasource missing health", kind: "DataSource", resource: "datasources", fields: `query: {}`, wantError: "health: field is required"},
		{name: "datasource missing query", kind: "DataSource", resource: "datasources", fields: `health: {}`, wantError: "query: field is required"},
		{name: "datasource disabled health", kind: "DataSource", resource: "datasources", fields: `health: {endpoint: false}, query: {}`, wantError: "health.endpoint"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The app/Settings case is the plugin's own Settings kind. Other kinds go in an
			// external group, beside the Settings kind every app plugin declares.
			kind := `{kind: "` + tc.kind + `", resource: "` + tc.resource + `", schema: spec: {}, ` + tc.fields + `}`
			apis := `"sample-app": {v1: kinds: [` + kind + `]}`
			if tc.kind != "Settings" || tc.resource != "app" {
				apis = `"sample.ext.grafana.app": {v1: kinds: [` + kind + `]}, ` + settingsAPICue("sample-app")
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
		apis: {"sample-app": {v1: kinds: [{
			kind: "Widget", schema: spec: title: string,
			conversionWebhookProps: {url: "https://example.com/convert"}
		}]}}
	}`)
	raw, err := p.PluginManifestJSON("plugin", true)
	require.ErrorContains(t, err, "conversionWebhookProps is not supported; conversion uses the plugin gRPC handler")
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
			apis: "sample-app": v1: kinds: [{
				kind: "Widget", schema: spec: {`+field+`}
			}, `+settingsKindCue+`]
		}`)
		_, err := p.PluginManifestParser().Parse()
		require.ErrorContains(t, err, "spec.metadata is not allowed")
	}
}

func dataSourceParser(t *testing.T, declaration string) *Parser {
	t.Helper()
	return pluginParser(t, `plugin: {
		id: "sample-datasource", server: true,
		apis: "sample-datasource.datasource.grafana.app": v1: kinds: [{
			kind: "DataSource", health: {}, query: {}
			`+declaration+`
		}]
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
			_, err = p.PluginTypesParser().Parse()
			require.ErrorContains(t, err, tc.wantError)
		})
	}
}

func TestDataSourceSpec(t *testing.T) {
	for _, tc := range []struct {
		name, declaration string
		open              bool
	}{
		{"default", "", true},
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
			manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
			require.NoError(t, err)
			components, err := openapi.Components(manifest.APIs[0].Versions[0].Kinds["DataSource"].Schema)
			require.NoError(t, err)
			spec := components.Schemas["spec"].Value
			require.ElementsMatch(t, []string{"title", "jsonData"}, spec.Required)
			require.Len(t, spec.Properties, 10)
			require.Equal(t, []any{"direct", "proxy"}, spec.Properties["access"].Value.Enum)
			for _, name := range []string{"title", "url", "user", "database", "basicAuthUser"} {
				require.True(t, spec.Properties[name].Value.Type.Is("string"), name)
			}
			for _, name := range []string{"basicAuth", "readOnly", "withCredentials"} {
				require.True(t, spec.Properties[name].Value.Type.Is("boolean"), name)
			}
			data := spec.Properties["jsonData"].Value
			require.True(t, data.Type.Is("object"))
			if tc.declaration != "" {
				require.Error(t, data.VisitJSON(map[string]any{"region": true}))
			}
			err = data.VisitJSON(map[string]any{"region": "west", "other": []any{true, "x"}})
			if tc.open {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}
