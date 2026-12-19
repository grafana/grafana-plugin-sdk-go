package api

const grafanaAudience = "grafana"

// TokenExchangeAudiences returns the manifest's API-group audiences followed by
// additional audiences, with duplicates removed. Empty additions are ignored;
// manifest groups retain their existing behavior, including empty values.
// The returned slice is independent of the inputs. Custom transports can use this
// helper when constructing a Grafana API client.
func TokenExchangeAudiences(manifestData GroupDefinition, additionalAudiences ...string) []string {
	seen := map[string]bool{manifestData.Group: true}
	audiences := []string{manifestData.Group}

	// Always include grafana as an audience.
	seen[grafanaAudience] = true
	audiences = append(audiences, grafanaAudience)

	if manifestData.ExtraPermissions != nil {
		// Delegated access kinds need their groups as audiences too, for tokens on behalf of a caller.
		for _, kinds := range [][]KindPermission{manifestData.ExtraPermissions.AccessKinds, manifestData.ExtraPermissions.DelegatedAccessKinds} {
			for _, accessKind := range kinds {
				if !seen[accessKind.Group] {
					seen[accessKind.Group] = true
					audiences = append(audiences, accessKind.Group)
				}
			}
		}
	}
	for _, audience := range additionalAudiences {
		if audience == "" || seen[audience] {
			continue
		}
		seen[audience] = true
		audiences = append(audiences, audience)
	}
	return audiences
}
