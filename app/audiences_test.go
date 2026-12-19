package app

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTokenExchangeAudiences(t *testing.T) {
	manifest := GroupDefinition{
		Group: "example.test",
		ExtraPermissions: &Permissions{
			AccessKinds: []KindPermission{
				{Group: "other.test"},
				{Group: "example.test"},
			},
			DelegatedAccessKinds: []KindPermission{
				{Group: "delegated.test"},
				{Group: "other.test"},
			},
		},
	}
	tests := []struct {
		name      string
		manifest  GroupDefinition
		additions []string
		want      []string
	}{
		{
			name:     "manifest audiences are preserved",
			manifest: manifest,
			want:     []string{"example.test", "grafana", "other.test", "delegated.test"},
		},
		{
			name:      "additional audience is appended",
			manifest:  manifest,
			additions: []string{"router.test"},
			want:      []string{"example.test", "grafana", "other.test", "delegated.test", "router.test"},
		},
		{
			name:      "duplicate and empty additions are ignored",
			manifest:  manifest,
			additions: []string{"other.test", "delegated.test", "router.test", "", "router.test"},
			want:      []string{"example.test", "grafana", "other.test", "delegated.test", "router.test"},
		},
		{
			name: "empty manifest group retains existing behavior",
			want: []string{"", "grafana"},
		},
		{
			name:      "empty additions do not remove an empty manifest group",
			additions: []string{"", "router.test"},
			want:      []string{"", "grafana", "router.test"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TokenExchangeAudiences(tt.manifest, tt.additions...)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestTokenExchangeAudiences_CopiesAdditions(t *testing.T) {
	additions := []string{"router.test"}
	got := TokenExchangeAudiences(GroupDefinition{Group: "example.test"}, additions...)
	additions[0] = "changed.test"
	assert.Equal(t, []string{"example.test", "grafana", "router.test"}, got)
}
