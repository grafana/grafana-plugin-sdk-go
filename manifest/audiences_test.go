package manifest

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTokenExchangeAudiences(t *testing.T) {
	manifest := PluginManifest{
		APIs: []GroupDefinition{{Group: "example.test"}},
		Access: PluginAccess{
			Kinds: []KindPermission{
				{Group: "other.test"},
				{Group: "example.test"},
			},
			Delegated: []KindPermission{
				{Group: "delegated.test"},
				{Group: "other.test"},
			},
		},
	}
	tests := []struct {
		name     string
		manifest PluginManifest
		want     []string
	}{
		{
			name:     "manifest audiences are preserved",
			manifest: manifest,
			want:     []string{"example.test", "grafana", "other.test", "delegated.test"},
		},
		{
			name: "no groups still includes Grafana",
			want: []string{"grafana"},
		},
		{
			name: "empty groups are ignored",
			manifest: PluginManifest{
				APIs:   []GroupDefinition{{Group: ""}},
				Access: PluginAccess{Kinds: []KindPermission{{Group: ""}, {Group: "router.test"}}, Delegated: []KindPermission{{Group: ""}}},
			},
			want: []string{"grafana", "router.test"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TokenExchangeAudiences(tt.manifest)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestTokenExchangeAudiencesAllOwnedGroups(t *testing.T) {
	m := PluginManifest{APIs: []GroupDefinition{{Group: "one.ext.grafana.app"}, {Group: "two.ext.grafana.app"}, {Group: "one.ext.grafana.app"}}}
	assert.Equal(t, []string{"one.ext.grafana.app", "two.ext.grafana.app", "grafana"}, TokenExchangeAudiences(m))
}
