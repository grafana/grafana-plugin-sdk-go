package manifest

import (
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/stretchr/testify/require"
)

func TestReplaceGroupRoles(t *testing.T) {
	old := app.PluginRoles{Declare: map[string]app.Role{
		"reader":  {Title: "Reader", Kinds: []app.RoleKind{{Group: "updated", Kind: "Widget", Verbs: []string{"get"}}, {Group: "other", Kind: "Widget", Verbs: []string{"get"}}}},
		"removed": {Title: "Removed", Kinds: []app.RoleKind{{Group: "updated", Kind: "OldKind", Verbs: []string{"get"}}}},
	}, Bindings: &app.ManifestRoleBindings{Viewer: []string{"reader", "removed"}}}
	before := old.DeepCopy()
	replacement := app.PluginRoles{Declare: map[string]app.Role{"reader": {Title: "Reader", Kinds: []app.RoleKind{{Group: "updated", Kind: "Widget", Verbs: []string{"list"}}}}}}
	result, err := replaceGroupRoles(old, replacement, "updated")
	require.NoError(t, err)
	require.Equal(t, before, old)
	require.NotContains(t, result.Declare, "removed")
	require.Equal(t, []string{"reader"}, result.Bindings.Viewer)
	require.Equal(t, []app.RoleKind{{Group: "other", Kind: "Widget", Verbs: []string{"get"}}, {Group: "updated", Kind: "Widget", Verbs: []string{"list"}}}, result.Declare["reader"].Kinds)
	again, err := replaceGroupRoles(result, replacement, "updated")
	require.NoError(t, err)
	require.Equal(t, result, again)
}
