package appmanifest

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	legacy "github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/appmanifest/v1alpha2"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func legacyAccess(data legacy.ManifestData) sdkmanifest.PluginAccess {
	if data.ExtraPermissions == nil {
		return sdkmanifest.PluginAccess{}
	}
	return sdkmanifest.PluginAccess{Kinds: data.ExtraPermissions.AccessKinds, Delegated: data.ExtraPermissions.DelegatedAccessKinds}
}

func legacyRoles(data legacy.ManifestData) (sdkmanifest.PluginRoles, error) {
	access := sdkmanifest.PluginRoles{}
	if b := data.RoleBindings; b != nil {
		if len(b.Additional) > 0 {
			return sdkmanifest.PluginRoles{}, errors.New("legacy roleBindings.additional is not supported by PluginManifest")
		}
		access.Bindings = &sdkmanifest.ManifestRoleBindings{Viewer: b.Viewer, Editor: b.Editor, Admin: b.Admin}
	}
	if data.Roles != nil {
		access.Declare = map[string]sdkmanifest.Role{}
	}
	for _, name := range slices.Sorted(maps.Keys(data.Roles)) {
		old := data.Roles[name]
		if len(old.Routes) > 0 {
			return sdkmanifest.PluginRoles{}, fmt.Errorf("legacy role %q uses routes; declare route authz requirements and matching role kind permissions instead", name)
		}
		role := sdkmanifest.Role{Title: old.Title, Description: old.Description}
		for _, kind := range old.Kinds {
			role.Kinds = append(role.Kinds, sdkmanifest.RoleKind{Group: data.Group, Kind: kind.Kind, Verbs: kind.Verbs, PermissionSet: kind.PermissionSet})
		}

		access.Declare[name] = role
	}
	return access, nil
}

func legacyForGroup(manifest sdkmanifest.PluginManifest, group sdkmanifest.GroupDefinition) legacy.ManifestData {
	group = group.DeepCopy()
	data := legacy.ManifestData{AppName: manifest.ID, AppDisplayName: manifest.Title, Group: group.Group, Versions: group.Versions, Kinds: group.Kinds, PreferredVersion: group.PreferredVersion}
	if data.AppDisplayName == "" {
		data.AppDisplayName = manifest.ID
	}
	access := manifest.Access.DeepCopy()
	roles := manifest.Roles.DeepCopy()
	if len(access.Kinds) > 0 || len(access.Delegated) > 0 {
		data.ExtraPermissions = &legacy.Permissions{AccessKinds: access.Kinds, DelegatedAccessKinds: access.Delegated}
	}
	for name, role := range roles.Declare {
		old := legacy.ManifestRole{Title: role.Title, Description: role.Description}
		for _, kind := range role.Kinds {
			if kind.Group == group.Group {
				old.Kinds = append(old.Kinds, legacy.ManifestRoleKind{Kind: kind.Kind, Verbs: kind.Verbs, PermissionSet: kind.PermissionSet})
			}
		}

		if len(old.Kinds) > 0 || len(role.Kinds) == 0 {
			if data.Roles == nil {
				data.Roles = map[string]legacy.ManifestRole{}
			}
			data.Roles[name] = old
		}
	}
	if roles.Bindings != nil {
		filter := func(roles []string) []string {
			return slices.DeleteFunc(roles, func(name string) bool { _, ok := data.Roles[name]; return !ok })
		}
		b := roles.Bindings
		b.Viewer = filter(b.Viewer)
		b.Editor = filter(b.Editor)
		b.Admin = filter(b.Admin)
		data.RoleBindings = &legacy.RoleBindings{Viewer: b.Viewer, Editor: b.Editor, Admin: b.Admin}
	}
	return data
}
