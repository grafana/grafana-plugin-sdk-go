package cuekind

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

var conversionPlugin = `plugin: {
 id: "sample-app"
 server: false
 apis: {
  "one.ext.grafana.app": kinds: Widget: versions: {
   v1: {kind: "Widget", schema: spec: title: string}
   v2: {kind: "Widget", schema: spec: displayName: string}
  }
  "one.ext.grafana.app": versions: {
   v1: {}
   v2: {}
   v3: rewrite: v2
  }
  ` + settingsAPICue("sample-app") + `
 }
 apis: "one.ext.grafana.app": kinds: Widget: hooks: conversions: source: v1: target: v2: {
  description: "Rename title"
  engine: "risor"
  script: """
   const {title, ...rest} = object.spec;
   {...object, spec: {...rest, displayName: title}}
   """
 }
 apis: "one.ext.grafana.app": kinds: Widget: hooks: conversions: source: v2: target: v1: {
  engine: "risor"
  script: """
   const {displayName, ...rest} = object.spec;
   {...object, spec: {...rest, title: displayName}}
   """
 }
}`

func TestPluginConversions(t *testing.T) {
	p := pluginParser(t, conversionPlugin)
	raw, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	require.Equal(t, 1, bytes.Count(raw, []byte(`"conversions"`)))
	require.Equal(t, 1, bytes.Count(raw, []byte(`"widgets"`)))
	require.Less(t, bytes.Index(raw, []byte(`"versions":`)), bytes.Index(raw, []byte(`"conversions":`)))
	manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
	require.NoError(t, err)
	widget := manifest.APIs[0].Kinds["Widget"]
	require.Len(t, widget.Versions, 2)
	require.NotNil(t, widget.Versions["v1"].Schema)
	require.NotNil(t, widget.Versions["v2"].Schema)
	require.NotContains(t, widget.Versions, "v3")
	require.Len(t, widget.Hooks.Conversions, 2)
	rule := manifest.APIs[0].Kinds["Widget"].Hooks.Conversions[0]
	require.Contains(t, manifest.APIs[0].Kinds, "Widget")
	require.Equal(t, "v1", rule.Source)
	require.Equal(t, "v2", rule.Target)
	require.Equal(t, "risor", rule.Engine)
	require.Equal(t, "Rename title", rule.Description)
	require.Equal(t, "const {title, ...rest} = object.spec;\n{...object, spec: {...rest, displayName: title}}", rule.Script)
	require.Empty(t, manifest.APIs[1].Kinds["Settings"].Hooks.Conversions)
	_, err = p.PluginManifestJSON("plugin", false)
	require.NoError(t, err)
}

func TestGenerationRequiresConversionPaths(t *testing.T) {
	withoutRules, _, _ := strings.Cut(conversionPlugin, ` apis: "one.ext.grafana.app": kinds:`)
	forwardOnly, _, _ := strings.Cut(conversionPlugin, ` apis: "one.ext.grafana.app": kinds: Widget: hooks: conversions: source: v2:`)
	for _, tc := range []struct{ name, source, missing string }{
		{"no rules", withoutRules + "}", "Widget v1 to v2, Widget v2 to v1"},
		{"missing reverse", forwardOnly + "}", "Widget v2 to v1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := pluginParser(t, tc.source)
			want := "group one.ext.grafana.app: missing conversion paths: " + tc.missing
			_, err := p.PluginManifestParser().Parse()
			require.ErrorContains(t, err, want)
			// The rewrite alias v3 has no independent stored objects.
			require.NotContains(t, err.Error(), "Widget v3")
			raw, err := p.PluginManifestJSON("plugin", false)
			require.ErrorContains(t, err, want)
			require.Empty(t, raw)
		})
	}
}

func TestInvalidPluginConversions(t *testing.T) {
	for _, tc := range []struct{ name, old, newValue, want string }{
		{"old path", `apis: "one.ext.grafana.app": kinds: Widget: hooks: conversions:`, `conversions: "one.ext.grafana.app": Widget:`, "move plugin.conversions"},
		{"kind", "Widget: hooks: conversions: source: v1: target", "Missing: hooks: conversions: source: v1: target", "unknown hook kind"},
		{"alias source", "source: v1: target", "source: v3: target", "unknown source"},
		{"alias target", "target: v2:", "target: v3:", "concrete target"},
		{"unknown target", "target: v2:", "target: v9:", "concrete target"},
		{"self", "target: v2:", "target: v1:", "invalid conversion"},
		{"old flag", `kind: "Widget"`, `kind: "Widget", conversion: true`, "hooks.conversions"},
		{"noop with script", `"risor"`, `"noop"`, "forbids script"},
		{"plugin with script", `"risor"`, `"plugin"`, "script"},
		{"engine", `"risor"`, `"other"`, "unsupported engine"},
		{"missing engine", `engine: "risor"`, "", "engine"},
		{"syntax", "const {title", "const {{{title", "Widget v1 to v2"},
		{"non-object", "{...object, spec: {...rest, displayName: title}}", "42", "Widget v1 to v2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := pluginParser(t, strings.Replace(conversionPlugin, tc.old, tc.newValue, 1))
			_, err := p.PluginManifestParser().Parse()
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestPluginConversionDefault(t *testing.T) {
	source := strings.Split(conversionPlugin, ` apis: "one.ext.grafana.app": kinds:`)[0] + `
 apis: "one.ext.grafana.app": kinds: Widget: hooks: conversions: {
  default: {engine: "plugin", description: "Other versions"}
  source: v1: target: v2: engine: "plugin"
 }
}`
	source = strings.Replace(source, "server: false", "server: true", 1)
	raw, err := pluginParser(t, source).PluginManifestJSON("plugin", false)
	require.NoError(t, err)
	require.NotContains(t, string(raw), `"conversion":`)
	require.NotContains(t, string(raw), `"script":`)
	m, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
	require.NoError(t, err)
	rules := m.APIs[0].Kinds["Widget"].Hooks.Conversions
	require.Len(t, rules, 2)
	require.Equal(t, "plugin", rules[0].Engine)
	require.Empty(t, rules[0].Source)
	require.Empty(t, rules[0].Target)
	require.Equal(t, "v1", rules[1].Source)
	require.Equal(t, "v2", rules[1].Target)

	legacy := strings.NewReplacer(`"source":`, `"from":`, `"target":`, `"to":`).Replace(string(raw))
	_, err = plugin.ReadPluginManifest(strings.NewReader(legacy))
	require.ErrorContains(t, err, "unknown object member")
}

func TestSharedKindProperties(t *testing.T) {
	for _, field := range []string{`pluralName: "Things"`, `resource: "things"`, `clusterScoped: {}`, `folderScoped: false`, `fixedNames: ["current"]`, `validation: operations: ["CREATE"]`} {
		t.Run(field, func(t *testing.T) {
			source := strings.Replace(conversionPlugin, `kind: "Widget",`, `kind: "Widget", `+field+",", 1)
			_, err := pluginParser(t, source).PluginManifestJSON("plugin", true)
			require.ErrorContains(t, err, "kind Widget shared properties differ")
		})
	}
}

func TestEmptyConversionVersionsAreNotADefault(t *testing.T) {
	source := strings.Replace(strings.Split(conversionPlugin, ` apis: "one.ext.grafana.app": kinds:`)[0], "server: false", "server: true", 1) + `
 apis: "one.ext.grafana.app": kinds: Widget: hooks: conversions: source: "": target: "": engine: "plugin"
}`
	_, err := pluginParser(t, source).PluginManifestParser().Parse()
	require.ErrorContains(t, err, "empty version")
}

func TestGroupKindProperties(t *testing.T) {
	const shared = `
plugin: apis: "one.ext.grafana.app": kinds: Widget: {
	pluralName: "Gadgets"
	clusterScoped: userReadable: true
	fixedNames: ["example"]
}`
	source := conversionPlugin + shared
	apis, err := pluginParser(t, source).PluginManifestParser().Parse()
	require.NoError(t, err)
	for _, version := range apis[0].Versions() {
		widget := version.Kinds()[0]
		require.Equal(t, "Gadgets", widget.PluralName)
		require.Equal(t, "gadgets", widget.Resource)
		require.NotNil(t, widget.ClusterScoped)
		require.True(t, widget.ClusterScoped.UserReadable)
		require.Equal(t, []string{"example"}, widget.FixedNames)
	}
	conflict := strings.Replace(source, `kind: "Widget"`, `kind: "Widget", clusterScoped: userReadable: false`, 1)
	_, err = pluginParser(t, conflict).PluginManifestParser().Parse()
	require.ErrorContains(t, err, "userReadable")
}
