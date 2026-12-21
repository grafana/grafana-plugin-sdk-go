package cuekind

import (
	"bytes"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/stretchr/testify/require"
)

func TestClusterScopeGeneration(t *testing.T) {
	for _, tc := range []struct {
		name, field       string
		cluster, readable bool
	}{
		{"namespaced", "", false, false},
		{"cluster", "clusterScoped: {},", true, false},
		{"readable", "clusterScoped: {userReadable:true},", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := pluginParser(t, `plugin: {id:"sample-app", server:false, apis: "sample-app": {
				versions: v1: {}
				kinds: Widget: {`+tc.field+` versions: v1: schema: spec: title:string}
				kinds: Settings: versions: v1: `+settingsKindCue+`
			}}`)
			raw, err := p.PluginManifestJSON("plugin", true)
			require.NoError(t, err)
			require.NotContains(t, string(raw), `"namespaced"`)
			require.Equal(t, tc.cluster, bytes.Contains(raw, []byte(`"clusterScoped"`)))
			m, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
			require.NoError(t, err)
			scope := m.APIs[0].Kinds["Widget"].ClusterScoped
			require.Equal(t, tc.cluster, scope != nil)
			if scope != nil {
				require.Equal(t, tc.readable, scope.UserReadable)
			}
		})
	}
}
