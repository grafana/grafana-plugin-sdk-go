package manifest

const grafanaAudience = "grafana"

// TokenExchangeAudiences returns owned and requested API groups and Grafana,
// without duplicates or empty values. The result is independent.
func TokenExchangeAudiences(m PluginManifest) []string {
	seen := map[string]bool{}
	var audiences []string
	add := func(group string) {
		if group != "" && !seen[group] {
			seen[group] = true
			audiences = append(audiences, group)
		}
	}
	for _, group := range m.APIs {
		add(group.Group)
	}
	add(grafanaAudience)
	for _, kinds := range [][]KindPermission{m.Access.Kinds, m.Access.Delegated} {
		for _, kind := range kinds {
			add(kind.Group)
		}
	}
	return audiences
}
