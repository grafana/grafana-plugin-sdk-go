package routes

import (
	"net/url"
	"strings"
)

// MatchProxyPath checks a selected proxy route against an escaped, version-relative
// request path and returns the decoded suffix to append to the upstream URL.
// Proxy hosts must call it after routing, and return not found when matched is
// false: ServeMux catch-alls can select a route with an empty tail that the legacy
// proxy does not match. One trailing slash is ignored, as by the legacy proxy.
// Literal and parameter routes return an empty suffix.
func MatchProxyPath(route Route, escapedPath string) (suffix string, matched bool) {
	pattern := strings.Split(strings.TrimSuffix(strings.TrimPrefix(route.Declared, "/"), "/"), "/")
	path := strings.Split(strings.TrimSuffix(strings.TrimPrefix(escapedPath, "/"), "/"), "/")
	for i, segment := range pattern {
		if i >= len(path) {
			return "", false
		}
		name, param := parameterName(segment)
		if param && i == len(pattern)-1 && (name == "path" || strings.HasSuffix(name, ":*") || strings.HasSuffix(name, "...")) {
			rest, err := url.PathUnescape(strings.Join(path[i:], "/"))
			return rest, err == nil
		}
		value, err := url.PathUnescape(path[i])
		if err != nil {
			return "", false
		}
		if !param {
			literal, err := url.PathUnescape(segment)
			if err != nil || literal != value {
				return "", false
			}
		}
	}
	return "", len(pattern) == len(path)
}
