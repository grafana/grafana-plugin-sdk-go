package manifest

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

// groupSuffixes end the API groups a plugin can own besides its ID and its datasource group.
// Apps that were deployed with a .ext.grafana.com group keep it: a group cannot change once
// objects are stored in it.
var groupSuffixes = []string{".ext.grafana.app", ".ext.grafana.com"}

// externalGroup reports whether group ends in one of groupSuffixes after a non-empty name.
func externalGroup(group string) bool {
	for _, suffix := range groupSuffixes {
		if prefix, ok := strings.CutSuffix(group, suffix); ok && prefix != "" {
			return true
		}
	}
	return false
}

// PluginManifest declares a plugin's properties and the API groups it owns.
// Load this declaration with manifestio.Load or manifestio.Read.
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

// ValidatePluginID checks that id is a DNS subdomain that ends in -app or -datasource.
func ValidatePluginID(id string) error {
	if problems := validation.IsDNS1123Subdomain(id); len(problems) > 0 {
		return fmt.Errorf("invalid plugin ID %q: %s", id, strings.Join(problems, "; "))
	}
	if !strings.HasSuffix(id, "-app") && !strings.HasSuffix(id, "-datasource") {
		return fmt.Errorf("plugin ID %q must end in -app or -datasource", id)
	}
	return nil
}

// Validate checks the plugin identity, group ownership and manifest declarations. An app
// plugin, whose ID ends in -app, declares the namespaced app/Settings kind in the group named
// by its ID.
func (d PluginManifest) Validate() error {
	if err := ValidatePluginID(d.ID); err != nil {
		return err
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
		if group != d.ID && group != d.ID+".datasource.grafana.app" && !externalGroup(group) {
			return fmt.Errorf("group %q must match plugin ID %q, its .datasource.grafana.app group, or end in %s", group, d.ID, strings.Join(groupSuffixes, " or "))
		}
		if _, exists := seen[group]; exists {
			return fmt.Errorf("duplicate group %q", group)
		}
		seen[group] = struct{}{}
		for name, k := range manifest.Kinds {
			if !d.Server && !k.Hooks.Declarative() {
				return fmt.Errorf("group %q: plugin hook for %s requires server: true", group, name)
			}
		}
		if err := manifest.Validate(); err != nil {
			return fmt.Errorf("group %q: %w", group, err)
		}
	}
	if strings.HasSuffix(d.ID, "-app") && !d.hasSettings() {
		return fmt.Errorf("app plugin %q must declare the Settings kind (resource app, namespaced) in group %q", d.ID, d.ID)
	}
	if err := d.Roles.Validate(d.APIs); err != nil {
		return err
	}
	return d.Access.Validate()
}

// SettingsKind is the kind that holds an app plugin's settings, in the API group named by the
// plugin ID. Every app plugin declares it.
const SettingsKind = "Settings"

// hasSettings reports whether the plugin's own group declares the namespaced app/Settings kind.
func (d PluginManifest) hasSettings() bool {
	for _, api := range d.APIs {
		if api.Group != d.ID {
			continue
		}
		if k, ok := api.Kinds[SettingsKind]; ok && k.Resource == "app" && k.ClusterScoped == nil {
			return true
		}
	}
	return false
}

func validRunnerName(name string) bool {
	return len(name) < 16 && len(validation.IsDNS1123Label(name)) == 0 && name != "all" && name != "none"
}
