package manifest

import (
	"errors"
	"reflect"
	"slices"
	"strings"
)

// PluginAccess declares permissions required by the plugin.
// Access applies across all API versions. Group names in grants are explicit.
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
			if strings.TrimSpace(grant.Group) == "" || strings.TrimSpace(grant.Resource) == "" {
				errs = errors.Join(errs, errors.New("access kind requires group and resource"))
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

type KindPermission struct {
	Group    string
	Resource string
	Actions  []KindPermissionAction
}

// Permission is a legacy IAM action/scope grant. This temporary representation
// may be replaced as plugin permissions evolve.
type Permission struct {
	Action string
	Scope  string
}
