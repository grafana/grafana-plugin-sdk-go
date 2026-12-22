package manifest

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"
)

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

// labelValueMaxLength is the length limit of a Kubernetes label value.
const labelValueMaxLength = 63

// storedGroupMaxLength is the length limit of a group that Grafana stores objects under.
const storedGroupMaxLength = 128

// ValidatePluginID checks that id is a DNS subdomain that ends in -app or -datasource. An app's ID
// names its settings group, so it is a DNS label: at most 63 characters, with no dots. A data
// source's ID is at most 63 characters too: Grafana stores every data source in one collection and
// tells them apart by a label whose value is the ID.
func ValidatePluginID(id string) error {
	if problems := validation.IsDNS1123Subdomain(id); len(problems) > 0 {
		return fmt.Errorf("invalid plugin ID %q: %s", id, strings.Join(problems, "; "))
	}
	if !strings.HasSuffix(id, "-app") && !strings.HasSuffix(id, "-datasource") {
		return fmt.Errorf("plugin ID %q must end in -app or -datasource", id)
	}
	if strings.HasSuffix(id, "-app") {
		if problems := validation.IsDNS1123Label(id); len(problems) > 0 {
			return fmt.Errorf("app plugin ID %q must be a DNS label, as it names the settings group: %s", id, strings.Join(problems, "; "))
		}
	}
	if strings.HasSuffix(id, "-datasource") && len(id) > labelValueMaxLength {
		return fmt.Errorf("data source plugin ID %q is longer than %d characters", id, labelValueMaxLength)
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
		if len(manifest.Kinds) > 0 && len(group) > storedGroupMaxLength {
			return fmt.Errorf("group %q has kinds and is longer than %d characters, the longest group Grafana stores objects under", group, storedGroupMaxLength)
		}
		if group != d.ID && group != d.ID+".datasource.grafana.app" && !manifestutil.ExternalGroup(group) {
			return fmt.Errorf("group %q must match plugin ID %q, its .datasource.grafana.app group, or end in %s", group, d.ID, strings.Join(manifestutil.ExternalGroupSuffixes, " or "))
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
