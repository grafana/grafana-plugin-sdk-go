package cuekind

import (
	"bytes"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/stretchr/testify/require"
)

func TestNamespacedGeneration(t *testing.T) {
	for _, tc := range []struct{ name, field, scope, json string }{
		{"default", "", "Namespaced", `"namespaced": true`},
		{"true", "namespaced: true,", "Namespaced", `"namespaced": true`},
		{"false", "namespaced: false,", "Cluster", `"namespaced": false`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := pluginParser(t, `plugin: {id:"sample-app", server:false, apis: "sample-app": v1: kinds: [{kind:"Widget", `+tc.field+` schema: spec: title:string}, `+settingsKindCue+`]}`)
			raw, err := p.PluginManifestJSON("plugin", true)
			require.NoError(t, err)
			require.Contains(t, string(raw), tc.json)
			require.NotContains(t, string(raw), `"scope"`)
			m, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
			require.NoError(t, err)
			require.Equal(t, tc.scope == "Namespaced", m.APIs[0].Kinds["Widget"].Namespaced)
		})
	}
}
