package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ObjectConversion selects an engine for two versions of the enclosing kind. Omit Source and Target
// together for the plugin default. An exact pair takes precedence over a chain, then the default.
type ObjectConversion struct {
	Source      string `json:"source,omitempty" yaml:"source,omitempty"`
	Target      string `json:"target,omitempty" yaml:"target,omitempty"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	Engine      string `json:"engine" yaml:"engine"`
	Script      string `json:"script,omitempty" yaml:"script,omitempty"`
}

func (m *GroupDefinition) validateKindDefinitions() error {
	resources := make(map[string]map[string]string, len(m.Versions))
	for _, v := range m.Versions {
		if v.Rewrite == "" {
			resources[v.Name] = make(map[string]string)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(m.Kinds)) {
		if name == "" {
			return fmt.Errorf("empty kind name")
		}
		kind := m.Kinds[name]
		versions := make(map[string]bool, len(kind.Versions))
		for _, version := range slices.Sorted(maps.Keys(kind.Versions)) {
			seen, ok := resources[version]
			if !ok {
				return fmt.Errorf("kind %q references unknown or non-concrete version %q", name, version)
			}
			if resource := kind.Resource; resource != "" {
				if other, ok := seen[resource]; ok {
					return fmt.Errorf("duplicate resource %q for kinds %s and %s in %s", resource, other, name, version)
				}
				seen[resource] = name
			}
			versions[version] = true
		}
		if len(versions) == 0 {
			return fmt.Errorf("kind definition %q has no concrete version", name)
		}
		if err := kind.Hooks.validateAdmission(versions); err != nil {
			return fmt.Errorf("%s admission: %w", name, err)
		}
		if err := kind.validateConversions(m.Group, name, versions); err != nil {
			return err
		}
	}
	return nil
}

func (d KindDefinition) validateConversions(group, name string, versions map[string]bool) error {
	type pair struct{ source, target string }
	seen := make(map[pair]bool)
	for _, r := range d.Hooks.Conversions {
		key := pair{r.Source, r.Target}
		if seen[key] {
			return fmt.Errorf("duplicate conversion %s %q to %q", name, r.Source, r.Target)
		}
		seen[key] = true
		if (r.Source == "") != (r.Target == "") || r.Source != "" && r.Source == r.Target {
			return fmt.Errorf("invalid conversion %s %q to %q: specify two distinct versions or neither", name, r.Source, r.Target)
		}
		if r.Source != "" && !versions[r.Source] {
			return fmt.Errorf("unknown source %s/%s %s", group, r.Source, name)
		}
		if r.Target != "" && !versions[r.Target] {
			return fmt.Errorf("conversion %s %s to %s requires a concrete target", name, r.Source, r.Target)
		}
		switch r.Engine {
		case "plugin", "noop":
			if r.Engine == "noop" && r.Source == "" {
				return fmt.Errorf("noop conversion %s requires source and target", name)
			}
			if r.Script != "" {
				return fmt.Errorf("%s conversion %s forbids script", r.Engine, name)
			}
		case "risor":
			if r.Source == "" || strings.TrimSpace(r.Script) == "" {
				return fmt.Errorf("conversion %s %s to %s: risor requires source, target and script", name, r.Source, r.Target)
			}
		default:
			return fmt.Errorf("conversion %s: unsupported engine %q", name, r.Engine)
		}
	}
	return nil
}
