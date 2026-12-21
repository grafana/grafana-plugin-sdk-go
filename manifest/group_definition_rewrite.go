package manifest

import "fmt"

//nolint:staticcheck // Rewrite declarations cannot carry deprecated route fields either.
func (m *GroupDefinition) validateVersionRewrites() error {
	versions := make(map[string]VersionDefinition, len(m.Versions))
	for _, v := range m.Versions {
		if _, exists := versions[v.Name]; exists {
			return fmt.Errorf("duplicate version %q", v.Name)
		}
		versions[v.Name] = v
	}
	for _, v := range m.Versions {
		if v.Rewrite == "" {
			continue
		}
		target, exists := versions[v.Rewrite]
		if !exists || v.Rewrite == v.Name || target.Rewrite != "" {
			return fmt.Errorf("rewrite version %q must target an existing concrete version, got %q", v.Name, v.Rewrite)
		}
		if v.Served || !v.OpenAPI.IsZero() {
			return fmt.Errorf("rewrite version %q must only declare name and rewrite", v.Name)
		}
		if m.PreferredVersion == v.Name {
			return fmt.Errorf("rewrite version %q cannot be preferred while runtime rewriting is unsupported", v.Name)
		}
	}
	return nil
}
