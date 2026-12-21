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
	require.ErrorContains(t, err, "hooks.mutation.default.script")
	_, err = pluginParser(t, conversionPlugin+"\n"+prefix+`validation:[{operations:["UPDATE"],default:{engine:"plugin",script:"bad("}}]`).PluginTypesParser().Parse()
	require.ErrorContains(t, err, "forbids script")
	_, err = pluginParser(t, strings.Replace(conversionPlugin, "const {title", "const {{{title", 1)).PluginTypesParser().Parse()
	require.ErrorContains(t, err, "hooks.conversions[0].script")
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
	short := conversionPlugin + admission
	expanded := strings.Replace(short, group+": {", group+": versions: {", 1)
	want, err := pluginParser(t, short).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	got, err := pluginParser(t, expanded).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(got))

	_, err = pluginParser(t, strings.Replace(expanded, "hooks: validation:", "hooks: validaton:", 1)).PluginManifestJSON("plugin", true)
	require.ErrorContains(t, err, "validaton")
}
