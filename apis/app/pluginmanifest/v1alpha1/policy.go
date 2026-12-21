package v1alpha1

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// MarshalJSONTo preserves explicit empty bindings, which suppress default role grants.
func (r Roles) MarshalJSONTo(enc *jsontext.Encoder) error {
	type bindings struct {
		Viewer []string `json:"viewer,omitzero"`
		Editor []string `json:"editor,omitzero"`
		Admin  []string `json:"admin,omitzero"`
	}
	return json.MarshalEncode(enc, struct {
		Declare  map[string]Role `json:"declare,omitempty"`
		Bindings *bindings       `json:"bindings,omitzero"`
	}{r.Declare, (*bindings)(r.Bindings)})
}

// ToPluginAccess converts the optional access declaration to the runtime model.
func (a *Access) ToPluginAccess() manifest.PluginAccess {
	if a == nil {
		return manifest.PluginAccess{}
	}
	grant := func(k KindPermission) manifest.KindPermission {
		return manifest.KindPermission{
			Group: k.Group, Resource: k.Resource,
			Actions: convertSlice(k.Actions, func(action string) manifest.KindPermissionAction { return manifest.KindPermissionAction(action) }),
		}
	}
	return manifest.PluginAccess{
		Kinds:       convertSlice(a.Kinds, grant),
		Delegated:   convertSlice(a.Delegated, grant),
		Permissions: convertSlice(a.Permissions, func(p Permission) manifest.Permission { return manifest.Permission(p) }),
	}
}

// AccessFromPluginAccess converts requested permissions to the v1alpha1 format.
func AccessFromPluginAccess(a manifest.PluginAccess) Access {
	grant := func(k manifest.KindPermission) KindPermission {
		return KindPermission{
			Group: k.Group, Resource: k.Resource,
			Actions: convertSlice(k.Actions, func(action manifest.KindPermissionAction) string { return string(action) }),
		}
	}
	return Access{
		Kinds:       convertSlice(a.Kinds, grant),
		Delegated:   convertSlice(a.Delegated, grant),
		Permissions: convertSlice(a.Permissions, func(p manifest.Permission) Permission { return Permission(p) }),
	}
}

// ToPluginRoles converts role declarations and bindings to the runtime model.
func (r *Roles) ToPluginRoles() manifest.PluginRoles {
	if r == nil {
		return manifest.PluginRoles{}
	}
	out := manifest.PluginRoles{Bindings: (*manifest.ManifestRoleBindings)(r.Bindings)}
	if r.Declare != nil {
		out.Declare = make(map[string]manifest.Role, len(r.Declare))
		for name, role := range r.Declare {
			out.Declare[name] = manifest.Role{
				Title: role.Title, Description: role.Description,
				Kinds: convertSlice(role.Kinds, func(k RoleKind) manifest.RoleKind { return manifest.RoleKind(k) }),
			}
		}
	}
	return out
}

// RolesFromPluginRoles converts roles and bindings to the v1alpha1 format.
func RolesFromPluginRoles(r manifest.PluginRoles) Roles {
	out := Roles{Bindings: (*V1alpha1RolesBindings)(r.Bindings)}
	if r.Declare != nil {
		out.Declare = make(map[string]Role, len(r.Declare))
		for name, role := range r.Declare {
			out.Declare[name] = Role{
				Title: role.Title, Description: role.Description,
				Kinds: convertSlice(role.Kinds, func(k manifest.RoleKind) RoleKind { return RoleKind(k) }),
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
