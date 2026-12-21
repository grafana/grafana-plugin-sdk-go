package manifest

import (
	"fmt"
	"strings"
)

// ObjectConversion selects an engine for two versions of the enclosing kind. Omit Source and Target
// together for the plugin default. An exact pair takes precedence over a chain, then the default.
type ObjectConversion struct {
	Source      string
	Target      string
	Description string
	Engine      string
	Script      string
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
