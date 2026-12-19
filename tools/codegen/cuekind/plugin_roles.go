package cuekind

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"

	"cuelang.org/go/cue"
	groupv1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/groupdefinition/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

func resolvePluginRoles(document cue.Value, documents []jsontext.Value) (jsontext.Value, error) {
	groups := make([]app.GroupDefinition, 0, len(documents))
	for _, raw := range documents {
		var envelope struct {
			Spec groupv1.Spec `json:"spec"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return nil, err
		}
		group, err := envelope.Spec.ToGroupDefinition()
		if err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}
	var roles app.PluginRoles
	source := document.LookupPath(cue.MakePath(cue.Str("roles")))
	if source.Exists() {
		raw, err := source.MarshalJSON()
		if err != nil {
			return nil, fmt.Errorf("roles: %w", err)
		}
		if err := json.Unmarshal(raw, &roles, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("roles: %w", err)
		}
	}
	id, _ := document.LookupPath(cue.MakePath(cue.Str("id"))).String()
	if roles.Declare == nil {
		name, _ := document.LookupPath(cue.MakePath(cue.Str("title"))).String()
		if name == "" {
			name = id
		}
		defaults := defaultPluginRoles(id, name, groups)
		roles.Declare = defaults.Declare
	}
	if err := qualifyPluginRoles(&roles, id); err != nil {
		return nil, err
	}
	if roles.Bindings == nil {
		roles.Bindings = defaultPluginBindings(id, roles.Declare)
	}
	for _, name := range slices.Sorted(maps.Keys(roles.Declare)) {
		role := roles.Declare[name]
		if strings.TrimSpace(role.Title) == "" {
			return nil, fmt.Errorf("role %q: title must not be empty", name)
		}
		for i, grant := range role.Kinds {
			group, err := roleKindGroup(grant, groups)
			if err != nil {
				return nil, fmt.Errorf("role %q: %w", name, err)
			}
			role.Kinds[i].Group = group
		}

		roles.Declare[name] = role
	}
	if err := roles.Validate(groups); err != nil {
		return nil, fmt.Errorf("roles: %w", err)
	}
	return json.Marshal(roles, json.Deterministic(true))
}

// roleKindGroup checks explicit groups too: a known kind in another group is not a match.
func roleKindGroup(grant app.RoleKind, groups []app.GroupDefinition) (string, error) {
	base, _, _ := strings.Cut(grant.Kind, "/")
	candidates := make(map[string]bool)
	groupDeclared := grant.Group == ""
	for _, group := range groups {
		if grant.Group != "" && group.Group != grant.Group {
			continue
		}
		groupDeclared = true
		for _, version := range group.Versions {
			for _, kind := range version.Kinds {
				if strings.EqualFold(kind.Kind, base) {
					candidates[group.Group] = true
				}
			}
		}
	}
	if !groupDeclared {
		return "", fmt.Errorf("kind %q: group %q is not declared in plugin.apis", grant.Kind, grant.Group)
	}
	if len(candidates) == 0 {
		if grant.Group != "" {
			return "", fmt.Errorf("kind %q is not declared in group %q in plugin.apis", grant.Kind, grant.Group)
		}
		return "", fmt.Errorf("kind %q is not declared in plugin.apis", grant.Kind)
	}
	if len(candidates) > 1 {
		return "", fmt.Errorf("kind %q: specify group; found %d matching groups: %s", grant.Kind, len(candidates), strings.Join(slices.Sorted(maps.Keys(candidates)), ", "))
	}
	return slices.Sorted(maps.Keys(candidates))[0], nil
}

// qualifyPluginRoles expands CUE shorthand in declarations and binding references.
// Keep empty names for validation rather than turning them into a plugin prefix.
func qualifyPluginRoles(roles *app.PluginRoles, pluginID string) error {
	qualify := func(name string) string {
		if strings.TrimSpace(name) == "" || strings.Contains(name, ":") {
			return name
		}
		return pluginID + ":" + name
	}
	if roles.Declare != nil {
		declare := make(map[string]app.Role, len(roles.Declare))
		originals := make(map[string]string, len(roles.Declare))
		for _, name := range slices.Sorted(maps.Keys(roles.Declare)) {
			qualified := qualify(name)
			if previous, exists := originals[qualified]; exists {
				return fmt.Errorf("roles %q and %q both resolve to %q", previous, name, qualified)
			}
			originals[qualified] = name
			declare[qualified] = roles.Declare[name]
		}
		roles.Declare = declare
	}
	if bindings := roles.Bindings; bindings != nil {
		expand := func(names []string) {
			for i, name := range names {
				names[i] = qualify(name)
			}
		}
		expand(bindings.Viewer)
		expand(bindings.Editor)
		expand(bindings.Admin)
	}
	return nil
}

func defaultPluginRoles(id, name string, groups []app.GroupDefinition) app.PluginRoles {
	var kinds []app.RoleKind
	seen := map[string]bool{}
	for _, group := range groups {
		for _, v := range group.Versions {
			for _, kind := range v.Kinds {
				key := group.Group + "/" + kind.Kind
				if !seen[key] {
					seen[key] = true
					kinds = append(kinds, app.RoleKind{Group: group.Group, Kind: kind.Kind})
				}
			}
		}
	}
	if len(kinds) == 0 {
		return app.PluginRoles{}
	}
	roles := app.PluginRoles{Declare: map[string]app.Role{}}
	for _, role := range []struct{ suffix, title, set string }{{"reader", "Reader", "viewer"}, {"editor", "Editor", "editor"}, {"admin", "Admin", "admin"}} {
		grants := slices.Clone(kinds)
		for i := range grants {
			grants[i].PermissionSet = new(role.set)
		}
		roles.Declare[id+":"+role.suffix] = app.Role{Title: name + " " + role.title, Description: role.title + " roles to " + name + " resources", Kinds: grants}
	}
	return roles
}

// defaultPluginBindings binds conventional roles cumulatively, if declared.
// Custom role names require explicit bindings.
func defaultPluginBindings(id string, roles map[string]app.Role) *app.ManifestRoleBindings {
	declared := func(names ...string) []string {
		var result []string
		for _, name := range names {
			qualified := id + ":" + name
			if _, ok := roles[qualified]; ok {
				result = append(result, qualified)
			}
		}
		return result
	}
	bindings := &app.ManifestRoleBindings{
		Viewer: declared("reader"),
		Editor: declared("reader", "editor"),
		Admin:  declared("reader", "editor", "admin"),
	}
	if len(bindings.Admin) == 0 {
		return nil
	}
	return bindings
}
