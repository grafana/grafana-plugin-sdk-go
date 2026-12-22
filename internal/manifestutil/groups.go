package manifestutil

import "strings"

// ExternalGroupSuffixes end the API groups a plugin can own besides its ID and its datasource
// group. Apps that were deployed with a .ext.grafana.com group keep it: a group cannot change
// once objects are stored in it.
var ExternalGroupSuffixes = []string{".ext.grafana.app", ".ext.grafana.com"}

// ExternalGroup reports whether group ends in .ext.grafana.app or .ext.grafana.com after a
// non-empty name.
func ExternalGroup(group string) bool {
	for _, suffix := range ExternalGroupSuffixes {
		if prefix, ok := strings.CutSuffix(group, suffix); ok && prefix != "" {
			return true
		}
	}
	return false
}
