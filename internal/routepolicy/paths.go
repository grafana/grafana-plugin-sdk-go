package routepolicy

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// KindRoutePrefix returns the version-relative prefix for a kind's object routes.
func KindRoutePrefix(resource string, clusterScoped bool) string {
	prefix := "/" + resource + "/{name}/"
	if clusterScoped {
		return prefix
	}
	return "/namespaces/{namespace}" + prefix
}

// RoutePath expands an object-relative path and leaves version paths unchanged.
func RoutePath(prefix, path string) string {
	if prefix == "" {
		return path
	}
	return prefix + strings.TrimPrefix(path, "/")
}

// AddKindPaths expands relative paths into the version namespace. Run this before
// filtering malformed operations so a missing operation cannot hide a conflict.
func AddKindPaths[T any](paths map[string]T, prefix string, relative map[string]T) error {
	for _, path := range slices.Sorted(maps.Keys(relative)) {
		full := RoutePath(prefix, path)
		_, absolute := paths[full]
		_, implicit := paths[strings.TrimPrefix(full, "/")]
		if absolute || implicit {
			return fmt.Errorf("conflicting route declarations for %q", full)
		}
		paths[full] = relative[path]
	}
	return nil
}
