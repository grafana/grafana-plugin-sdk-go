package manifest

import (
	"testing"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/stretchr/testify/require"
)

func TestReplaceGroupRoles(t *testing.T) {
	old := sdkmanifest.PluginRoles{Declare: map[string]sdkmanifest.Role{
		"reader":  {Title: "Reader", Kinds: []sdkmanifest.RoleKind{{Group: "updated", Kind: "Widget", Verbs: []string{"get"}}, {Group: "other", Kind: "Widget", Verbs: []string{"get"}}}},
		"removed": {Title: "Removed", Kinds: []sdkmanifest.RoleKind{{Group: "updated", Kind: "OldKind", Verbs: []string{"get"}}}},
	}, Bindings: &sdkmanifest.ManifestRoleBindings{Viewer: []string{"reader", "removed"}}}
	before := old.DeepCopy()
	replacement := sdkmanifest.PluginRoles{Declare: map[string]sdkmanifest.Role{"reader": {Title: "Reader", Kinds: []sdkmanifest.RoleKind{{Group: "updated", Kind: "Widget", Verbs: []string{"list"}}}}}}
	result, err := replaceGroupRoles(old, replacement, "updated")
	require.NoError(t, err)
	require.Equal(t, before, old)
	require.NotContains(t, result.Declare, "removed")
	require.Equal(t, []string{"reader"}, result.Bindings.Viewer)
	require.Equal(t, []sdkmanifest.RoleKind{{Group: "other", Kind: "Widget", Verbs: []string{"get"}}, {Group: "updated", Kind: "Widget", Verbs: []string{"list"}}}, result.Declare["reader"].Kinds)
	again, err := replaceGroupRoles(result, replacement, "updated")
	require.NoError(t, err)
	require.Equal(t, result, again)
}
