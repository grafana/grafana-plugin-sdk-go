// Package routepolicy defines route reservations shared by manifest validation and routing.
package routepolicy

import "strings"

// IsBuiltinSubresource reports whether a subresource is reserved for every kind.
func IsBuiltinSubresource(sub string) bool {
	return strings.EqualFold(sub, "status") || strings.EqualFold(sub, "scale")
}

// ReservedKindRoute identifies collection endpoints and built-in subresources.
// Disabling a built-in endpoint does not make its path available to custom routes.
func ReservedKindRoute(route string) (resource, endpoint string, ok bool) {
	for _, endpoint = range []string{"search", "trash", "search/hybrid", "status", "scale"} {
		if before, found := strings.CutSuffix(route, "/"+endpoint); found {
			return before, endpoint, before != ""
		}
	}
	return "", "", false
}
