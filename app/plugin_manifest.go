package app

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

const groupSuffix = ".ext.grafana.app"

// PluginManifest declares a plugin's properties and the API groups it owns.
// Load this declaration with plugin.LoadPluginManifest or plugin.ReadPluginManifest.
type PluginManifest struct {
	ID          string
	Title       string
	Description string
	Version     string
	APIs        []GroupDefinition
	// Roles declares user roles and their bindings.
	Roles PluginRoles
	// Access declares requested permissions.
	Access PluginAccess
	// Server declares that the plugin provides a gRPC server. It must be true
	// when RunOpts configures handlers or additional gRPC services.
	Server bool
	// Runnables declares the targets implemented by RunOpts.Runnables.
	Runnables []Runnable
}

// Runnable describes a background task available as a named run target.
// Target must match the implementation's Runnable.Target().
// TODO: Support required permissions per runnable; when unspecified, inherit
// the global CAP token.
type Runnable struct {
	Target      string
	Description string
}

// Permission is a legacy IAM action/scope grant. This temporary representation
// may be replaced as plugin permissions evolve.
type Permission struct {
	Action string `json:"action"`
	Scope  string `json:"scope"`
}

// Validate checks the plugin identity, group ownership and manifest declarations.
func (d PluginManifest) Validate() error {
	if problems := validation.IsDNS1123Subdomain(d.ID); len(problems) > 0 {
		return fmt.Errorf("invalid plugin ID %q: %s", d.ID, strings.Join(problems, "; "))
	}
	if !strings.HasSuffix(d.ID, "-app") && !strings.HasSuffix(d.ID, "-datasource") {
		return fmt.Errorf("plugin ID %q must end in -app or -datasource", d.ID)
	}
	tasks := make(map[string]struct{}, len(d.Runnables))
	for _, task := range d.Runnables {
		if !validRunnerName(task.Target) {
			return fmt.Errorf("invalid runnable target %q: use 1-15 lowercase letters, digits or hyphens, starting and ending with a letter or digit; all and none are reserved", task.Target)
		}
		if _, exists := tasks[task.Target]; exists {
			return fmt.Errorf("duplicate runnable target %q", task.Target)
		}
		tasks[task.Target] = struct{}{}
	}
	seen := make(map[string]struct{}, len(d.APIs))
	for i := range d.APIs {
		manifest := &d.APIs[i]
		group := manifest.Group
		if problems := validation.IsDNS1123Subdomain(group); len(problems) > 0 {
			return fmt.Errorf("invalid group %q: %s", group, strings.Join(problems, "; "))
		}
		prefix, external := strings.CutSuffix(group, groupSuffix)
		if group != d.ID && group != d.ID+".datasource.grafana.app" && (!external || prefix == "") {
			return fmt.Errorf("group %q must match plugin ID %q, its .datasource.grafana.app group, or end in %s", group, d.ID, groupSuffix)
		}
		if _, exists := seen[group]; exists {
			return fmt.Errorf("duplicate group %q", group)
		}
		seen[group] = struct{}{}
		if err := manifest.Validate(); err != nil {
			return fmt.Errorf("group %q: %w", group, err)
		}
	}
	if err := d.Roles.Validate(d.APIs); err != nil {
		return err
	}
	return d.Access.Validate()
}

func validRunnerName(name string) bool {
	return len(name) < 16 && len(validation.IsDNS1123Label(name)) == 0 && name != "all" && name != "none"
}
