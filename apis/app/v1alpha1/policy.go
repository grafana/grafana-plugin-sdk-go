package v1alpha1

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// MarshalJSONTo preserves explicit empty bindings, which suppress default role grants.
func (r PluginManifestRoles) MarshalJSONTo(enc *jsontext.Encoder) error {
	type bindings struct {
		Viewer []string `json:"viewer,omitzero"`
		Editor []string `json:"editor,omitzero"`
		Admin  []string `json:"admin,omitzero"`
	}
	return json.MarshalEncode(enc, struct {
		Declare  map[string]PluginManifestRole `json:"declare,omitempty"`
		Bindings *bindings                     `json:"bindings,omitzero"`
	}{r.Declare, (*bindings)(r.Bindings)})
}

// ToPluginAccess converts the optional access declaration to the runtime model.
func (a *PluginManifestAccess) ToPluginAccess() sdkmanifest.PluginAccess {
	if a == nil {
		return sdkmanifest.PluginAccess{}
	}
	grant := func(k PluginManifestKindPermission) sdkmanifest.KindPermission {
		return sdkmanifest.KindPermission{
			Group: k.Group, Resource: k.Resource,
			Actions: convertSlice(k.Actions, func(action string) sdkmanifest.KindPermissionAction { return sdkmanifest.KindPermissionAction(action) }),
		}
	}
	return sdkmanifest.PluginAccess{
		Kinds:       convertSlice(a.Kinds, grant),
		Delegated:   convertSlice(a.Delegated, grant),
		Permissions: convertSlice(a.Permissions, func(p PluginManifestPermission) sdkmanifest.Permission { return sdkmanifest.Permission(p) }),
	}
}

// AccessFromPluginAccess converts requested permissions to the v1alpha1 format.
func AccessFromPluginAccess(a sdkmanifest.PluginAccess) PluginManifestAccess {
	grant := func(k sdkmanifest.KindPermission) PluginManifestKindPermission {
		return PluginManifestKindPermission{
			Group: k.Group, Resource: k.Resource,
			Actions: convertSlice(k.Actions, func(action sdkmanifest.KindPermissionAction) string { return string(action) }),
		}
	}
	return PluginManifestAccess{
		Kinds:       convertSlice(a.Kinds, grant),
		Delegated:   convertSlice(a.Delegated, grant),
		Permissions: convertSlice(a.Permissions, func(p sdkmanifest.Permission) PluginManifestPermission { return PluginManifestPermission(p) }),
	}
}

// ToPluginRoles converts role declarations and bindings to the runtime model.
func (r *PluginManifestRoles) ToPluginRoles() sdkmanifest.PluginRoles {
	if r == nil {
		return sdkmanifest.PluginRoles{}
	}
	out := sdkmanifest.PluginRoles{Bindings: (*sdkmanifest.RoleBindings)(r.Bindings)}
	if r.Declare != nil {
		out.Declare = make(map[string]sdkmanifest.Role, len(r.Declare))
		for name, role := range r.Declare {
			out.Declare[name] = sdkmanifest.Role{
				Title: role.Title, Description: role.Description,
				Kinds: convertSlice(role.Kinds, func(k PluginManifestRoleKind) sdkmanifest.RoleKind { return sdkmanifest.RoleKind(k) }),
			}
		}
	}
	return out
}

// RolesFromPluginRoles converts roles and bindings to the v1alpha1 format.
func RolesFromPluginRoles(r sdkmanifest.PluginRoles) PluginManifestRoles {
	out := PluginManifestRoles{Bindings: (*PluginManifestRoleBindings)(r.Bindings)}
	if r.Declare != nil {
		out.Declare = make(map[string]PluginManifestRole, len(r.Declare))
		for name, role := range r.Declare {
			out.Declare[name] = PluginManifestRole{
				Title: role.Title, Description: role.Description,
				Kinds: convertSlice(role.Kinds, func(k sdkmanifest.RoleKind) PluginManifestRoleKind { return PluginManifestRoleKind(k) }),
			}
		}
	}
	return out
}

func convertSlice[A, B any](src []A, convert func(A) B) []B {
	if src == nil {
		return nil
	}
	out := make([]B, len(src))
	for i, v := range src {
		out[i] = convert(v)
	}
	return out
}
