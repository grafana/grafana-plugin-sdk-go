package ofrep

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/config"
)

func TestEvaluationContext(t *testing.T) {
	tests := []struct {
		name      string
		namespace string
		hostAttrs map[string]string
		wantKey   string
		wantAttrs map[string]any
	}{
		{
			name:      "plugin namespace and host attributes",
			namespace: "stacks-1",
			hostAttrs: map[string]string{"slug": "mystack"},
			wantKey:   "stacks-1",
			wantAttrs: map[string]any{"namespace": "stacks-1", "slug": "mystack"},
		},
		{
			name:      "host namespace when the plugin context has none",
			hostAttrs: map[string]string{"namespace": "stacks-2"},
			wantKey:   "stacks-2",
			wantAttrs: map[string]any{"namespace": "stacks-2"},
		},
		{
			name:      "host attributes win on a name clash",
			namespace: "stacks-1",
			hostAttrs: map[string]string{"namespace": "stacks-9"},
			wantKey:   "stacks-1",
			wantAttrs: map[string]any{"namespace": "stacks-9"},
		},
		{
			name:      "no namespace",
			wantKey:   "",
			wantAttrs: map[string]any{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key, attrs := EvaluationContext(backend.PluginContext{Namespace: tt.namespace}, config.OpenFeatureConfig{ContextAttrs: tt.hostAttrs})
			require.Equal(t, tt.wantKey, key)
			require.Equal(t, tt.wantAttrs, attrs)
		})
	}
}
