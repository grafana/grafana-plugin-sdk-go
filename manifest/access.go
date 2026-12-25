package manifest

import (
	"errors"
	"reflect"
	"slices"
	"strings"
)

// PluginAccess declares permissions required by the plugin.
// Access applies across all API versions. Group names in grants are explicit.
// A grant with an empty Resource covers every resource of its group.
type PluginAccess struct {
	// Kinds are granted to the plugin's own identity and delegated on caller tokens.
	Kinds []KindPermission
	// Delegated grants narrow caller tokens only; they never grant the plugin's own identity access.
	Delegated []KindPermission
	// Permissions preserves legacy IAM action/scope grants until they can be replaced.
	Permissions []Permission
}

// DeepCopy returns independent access declarations.
func (a PluginAccess) DeepCopy() PluginAccess {
	return copyManifestValue(reflect.ValueOf(a)).Interface().(PluginAccess)
}

// MergeAccess combines requested permissions without changing either input.
func MergeAccess(a, b PluginAccess) PluginAccess {
	out := a.DeepCopy()
	b = b.DeepCopy()
	out.Kinds = appendDistinct(out.Kinds, b.Kinds...)
	out.Delegated = appendDistinct(out.Delegated, b.Delegated...)
	out.Permissions = appendDistinct(out.Permissions, b.Permissions...)
	return out
}
func appendDistinct[T any](dst []T, values ...T) []T {
	for _, v := range values {
		if !slices.ContainsFunc(dst, func(other T) bool { return reflect.DeepEqual(v, other) }) {
			dst = append(dst, v)
		}
	}
	return dst
}

// Validate checks requested permissions.
func (a PluginAccess) Validate() error {
	var errs error
	for _, list := range [][]KindPermission{a.Kinds, a.Delegated} {
		for _, grant := range list {
			if strings.TrimSpace(grant.Group) == "" {
				errs = errors.Join(errs, errors.New("access kind requires group"))
			}
			if grant.Resource != "" && strings.TrimSpace(grant.Resource) == "" {
				errs = errors.Join(errs, errors.New("access kind resource must be empty or a resource name"))
			}
			for _, action := range grant.Actions {
				if strings.TrimSpace(string(action)) == "" {
					errs = errors.Join(errs, errors.New("access kind action must not be empty"))
				}
			}
		}
	}
	for _, grant := range a.Permissions {
		if strings.TrimSpace(grant.Action) == "" {
			errs = errors.Join(errs, errors.New("IAM action must not be empty"))
		}
	}
	return errs
}

type KindPermissionAction string

// KindPermission requests actions on a resource of an API group.
type KindPermission struct {
	Group string
	// Resource is the plural resource name, or resource/subresource. Empty covers
	// every resource of Group.
	Resource string
	Actions  []KindPermissionAction
}

// TokenPermission returns the grant of action as an access token carries it:
// group/resource:action, or group:action for every resource of the group.
func (p KindPermission) TokenPermission(action KindPermissionAction) string {
	if p.Resource == "" {
		return p.Group + ":" + string(action)
	}
	return p.Group + "/" + p.Resource + ":" + string(action)
}

// Permission is a legacy IAM action/scope grant. This temporary representation
// may be replaced as plugin permissions evolve.
type Permission struct {
	Action string
	Scope  string
}
