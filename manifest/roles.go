package manifest

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// PluginRoles declares roles and binds them to user groups, across all API versions.
type PluginRoles struct {
	Declare  map[string]Role
	Bindings *ManifestRoleBindings
}

// Role grants kind permissions across the plugin's API groups.
type Role struct {
	Title       string
	Description string
	Kinds       []RoleKind
}

// RoleKind grants a permission set or explicit verbs on a kind in one group.
// Kind may include a custom subresource, such as Widget/approve.
type RoleKind struct {
	Group         string
	Kind          string
	Verbs         []string
	PermissionSet *string
}

// DeepCopy returns independent role declarations and bindings.
func (r PluginRoles) DeepCopy() PluginRoles {
	return copyManifestValue(reflect.ValueOf(r)).Interface().(PluginRoles)
}

// MergeRoles combines grants and bindings without changing either input.
// Matching role names must have compatible titles and descriptions.
func MergeRoles(a, b PluginRoles) (PluginRoles, error) {
	out := a.DeepCopy()
	b = b.DeepCopy()
	if out.Declare == nil && b.Declare != nil {
		out.Declare = make(map[string]Role)
	}
	for _, name := range slices.Sorted(maps.Keys(b.Declare)) {
		role := b.Declare[name]
		old, found := out.Declare[name]
		if !found {
			out.Declare[name] = role
			continue
		}
		if (old.Title != "" && role.Title != "" && old.Title != role.Title) || (old.Description != "" && role.Description != "" && old.Description != role.Description) {
			return PluginRoles{}, fmt.Errorf("conflicting metadata for role %q", name)
		}
		if old.Title == "" {
			old.Title = role.Title
		}
		if old.Description == "" {
			old.Description = role.Description
		}
		old.Kinds = appendDistinct(old.Kinds, role.Kinds...)
		out.Declare[name] = old
	}
	if b.Bindings != nil {
		if out.Bindings == nil {
			out.Bindings = &ManifestRoleBindings{}
		}
		out.Bindings.Viewer = appendDistinct(out.Bindings.Viewer, b.Bindings.Viewer...)
		out.Bindings.Editor = appendDistinct(out.Bindings.Editor, b.Bindings.Editor...)
		out.Bindings.Admin = appendDistinct(out.Bindings.Admin, b.Bindings.Admin...)
	}
	return out, nil
}

// Validate checks role declarations against the plugin's owned API groups.
func (a PluginRoles) Validate(groups []GroupDefinition) error {
	byGroup := make(map[string]*GroupDefinition, len(groups))
	for i := range groups {
		byGroup[groups[i].Group] = &groups[i]
	}
	var errs error
	for _, name := range slices.Sorted(maps.Keys(a.Declare)) {
		role := a.Declare[name]
		if strings.TrimSpace(name) == "" {
			errs = errors.Join(errs, errors.New("role name must not be empty"))
		}
		for _, grant := range role.Kinds {
			group, ok := byGroup[grant.Group]
			if grant.Group == "" || !ok {
				errs = errors.Join(errs, fmt.Errorf("role %q: unknown or missing group %q", name, grant.Group))
				continue
			}
			if (grant.PermissionSet == nil) == (len(grant.Verbs) == 0) {
				errs = errors.Join(errs, fmt.Errorf("role %q kind %q: specify either permissionSet or verbs", name, grant.Kind))
			}
			for _, verb := range grant.Verbs {
				if strings.TrimSpace(verb) == "" {
					errs = errors.Join(errs, fmt.Errorf("role %q kind %q: verb must not be empty", name, grant.Kind))
				}
			}
			if grant.PermissionSet != nil && !slices.Contains([]string{ManifestRolePermissionSetViewer, ManifestRolePermissionSetEditor, ManifestRolePermissionSetAdmin}, *grant.PermissionSet) {
				errs = errors.Join(errs, fmt.Errorf("role %q: invalid permissionSet %q", name, *grant.PermissionSet))
			}
			errs = errors.Join(errs, group.validateRoleKinds(name, []RoleKind{grant}))
		}
	}
	if a.Bindings != nil {
		check := func(binding string, roles []string) {
			for _, role := range roles {
				if _, ok := a.Declare[role]; !ok {
					errs = errors.Join(errs, fmt.Errorf("%s: cannot bind role %q as it is not present in plugin role declarations", binding, role))
				}
			}
		}
		check("viewer", a.Bindings.Viewer)
		check("editor", a.Bindings.Editor)
		check("admin", a.Bindings.Admin)
	}
	return errs
}

const (
	ManifestRolePermissionSetViewer = "viewer"
	ManifestRolePermissionSetEditor = "editor"
	ManifestRolePermissionSetAdmin  = "admin"
)

// ManifestRoleBindings assigns declared roles to Grafana's viewer, editor and admin groups.
// TODO: Consider additional binding groups when host support is defined.
type ManifestRoleBindings struct {
	// Viewer sets the role(s) granted to users in the "viewer" group
	Viewer []string
	// Editor sets the role(s) granted to users in the "editor" group
	Editor []string
	// Admin sets the role(s) granted to users in the "admin" group
	Admin []string
}
