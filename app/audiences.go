package app

const grafanaAudience = "grafana"

// TokenExchangeAudiences returns owned and requested API groups, Grafana, and
// additional audiences, without duplicates or empty values. The result is independent.
func TokenExchangeAudiences(manifest PluginManifest) []string {
	seen := map[string]bool{}
	var audiences []string
	add := func(group string) {
		if group != "" && !seen[group] {
			seen[group] = true
			audiences = append(audiences, group)
		}
	}
	for _, group := range manifest.APIs {
		add(group.Group)
	}
	add(grafanaAudience)
	for _, kinds := range [][]KindPermission{manifest.Access.Kinds, manifest.Access.Delegated} {
		for _, kind := range kinds {
			add(kind.Group)
		}
	}
	return audiences
}
