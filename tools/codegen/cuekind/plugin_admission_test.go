package cuekind

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

func TestPluginAdmission(t *testing.T) {
	const prefix = `plugin: apis: "one.ext.grafana.app": kinds: Widget: hooks: `
	generate := func(hooks string) ([]byte, error) {
		return pluginParser(t, conversionPlugin+"\n"+prefix+hooks).PluginManifestJSON("plugin", true)
	}
	raw, err := generate(`validation: [{
 operations:["CREATE","UPDATE"]
 default:{engine:"risor",script:"object.spec.title == object.metadata.name && len(base64.encode(object.spec.title)) > 0",field:"spec.title",message:"Name mismatch"}
 versions: v2: {engine:"risor",script:"object.spec.displayName == object.metadata.name",field:"spec.displayName"}
 }]`)
	require.NoError(t, err)
	m, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
	require.NoError(t, err)
	h := m.APIs[0].Kinds["Widget"].Hooks
	require.Len(t, h.Conversions, 2)
	require.Len(t, h.Validation, 1)
	require.Equal(t, "Name mismatch", h.Validation[0].Default.Message)
	require.Equal(t, "spec.displayName", h.Validation[0].Versions["v2"].Field)
	require.Equal(t, "risor", h.Validation[0].Versions["v2"].Engine)
	for _, tc := range []struct{ hook, want string }{
		{`mutation:{operations:["CREATE"],default:{engine:"risor",script:"bad("}}`, "mutation: default"},
		{`mutation:{operations:["CREATE"],versions:v2:{engine:"risor",script:"42"}}`, "mutation: v2"},
		{`validation:[{operations:["UPDATE"],default:{engine:"risor",script:"true"},versions:v1:{engine:"risor",script:"object"}}]`, "validation[0]: v1"},
		{`mutation:{operations:["CREATE"],default:{engine:"unknown",script:"true"}}`, "unsupported engine"},
		{`validation:[{operations:["CREATE"],default:{engine:"unknown",script:"object"}}]`, "unsupported engine"},
		{`validation:[{operations:["CREATE"],default:{engine:"risor",script:"object"}}]`, "validation[0]"},
		{`validation:[{operations:["CREATE"],default:{engine:"risor",script:"bad("}}]`, "validation[0]"},
		{`validation:[{operations:["CREATE"],versions:v3:engine:"plugin"}]`, "unknown version"},
		{`validation:[{operations:["*"],default:engine:"plugin"}]`, "requires server: true"},
		{`validation:[{operations:["CREATE"],default:{engine:"plugin",script:"true"}}]`, "forbids script"},
		{`validation:[{operations:["*"],default:engine:"plugin"},{operations:["UPDATE"],versions:v1:engine:"plugin"}]`, "overlapping plugin"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			_, err := generate(tc.hook)
			require.ErrorContains(t, err, tc.want)
		})
	}
	_, err = pluginParser(t, conversionPlugin+"\n"+prefix+`mutation:{operations:["CREATE"],default:{engine:"risor",script:"bad("}}`).PluginTypesParser().Parse()
	require.ErrorContains(t, err, "mutation: default")
	_, err = pluginParser(t, conversionPlugin+"\n"+prefix+`validation:[{operations:["UPDATE"],default:{engine:"plugin",script:"bad("}}]`).PluginTypesParser().Parse()
	require.ErrorContains(t, err, "forbids script")
	_, err = pluginParser(t, strings.Replace(conversionPlugin, "const {title", "const {{{title", 1)).PluginTypesParser().Parse()
	require.ErrorContains(t, err, "conversion Widget v1 to v2")
	_, err = pluginParser(t, conversionPlugin+"\n"+strings.Replace(prefix, "Widget", "Missing", 1)+`validation: []`).PluginManifestJSON("plugin", false)
	require.ErrorContains(t, err, "unknown hook kind")
}

func TestKindHooksWithExplicitVersions(t *testing.T) {
	const group = `"one.ext.grafana.app"`
	const admission = `
plugin: apis: "one.ext.grafana.app": kinds: Widget: hooks: validation: [{
    operations: ["CREATE"]
    default: {engine: "risor", script: "true"}
}]`
	expanded := conversionPlugin + admission
	short := strings.Replace(expanded, group+": versions: {", group+": {", 1)
	_, err := pluginParser(t, short).PluginManifestJSON("plugin", true)
	require.ErrorContains(t, err, "versions")
	_, err = pluginParser(t, strings.Replace(expanded, "hooks: validation:", "hooks: validaton:", 1)).PluginManifestJSON("plugin", true)
	require.ErrorContains(t, err, "validaton")
}

func TestTypesOnlyValidatesHooks(t *testing.T) {
	const source = `plugin: apis: "app.grafana.app": {
 versions:{v1:{},v2:{}}
 kinds: Widget: versions: {v1:schema:spec:{},v2:schema:spec:{}}
 }`
	_, err := pluginParser(t, source).PluginTypesParser().Parse()
	require.ErrorContains(t, err, "missing conversion paths")
	const valid = source + `
 plugin: apis: "app.grafana.app": kinds: Widget: hooks: conversions: default: engine:"plugin"`
	_, err = pluginParser(t, valid).PluginTypesParser().Parse()
	require.NoError(t, err)
	_, err = pluginParser(t, valid+`
 plugin: apis: "app.grafana.app": kinds: Widget: hooks: validation:[{operations:["CREATE"],versions:v3:engine:"plugin"}]`).PluginTypesParser().Parse()
	require.ErrorContains(t, err, `unknown version "v3"`)
}
