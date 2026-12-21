package manifest

import (
	"slices"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// replaceGroupRoles replaces grants owned by the updated API group. Declarations
// and bindings that still apply to other groups remain in the plugin policy.
func replaceGroupRoles(current, imported sdkmanifest.PluginRoles, group string) (sdkmanifest.PluginRoles, error) {
	result := current.DeepCopy()
	removed := make(map[string]bool)
	for name, role := range result.Declare {
		before := len(role.Kinds)
		role.Kinds = slices.DeleteFunc(role.Kinds, func(grant sdkmanifest.RoleKind) bool { return grant.Group == group })
		if before > 0 && len(role.Kinds) == 0 {
			delete(result.Declare, name)
			removed[name] = true
		} else {
			result.Declare[name] = role
		}
	}
	if b := result.Bindings; b != nil {
		gone := func(name string) bool { return removed[name] }
		b.Viewer = slices.DeleteFunc(b.Viewer, gone)
		b.Editor = slices.DeleteFunc(b.Editor, gone)
		b.Admin = slices.DeleteFunc(b.Admin, gone)
	}
	return sdkmanifest.MergeRoles(result, imported)
}
