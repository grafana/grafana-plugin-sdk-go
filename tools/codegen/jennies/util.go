package jennies

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

// ToPackageName sanitizes an input into a deterministic allowed go package name.
// It is used to turn kind names or versions into package names when performing go code generation.
func ToPackageName(input string) string {
	return regexp.MustCompile(`([^A-Za-z0-9_])`).ReplaceAllString(input, "_")
}

func getGeneratedPathForKind(groupByKind bool, group string, kind codegen.VersionedKind, version string) string {
	return GetGeneratedGoTypePath(groupByKind, group, version, kind.MachineName)
}

// GetGeneratedGoTypePath returns the correct codegen path based on the kind, version, and whether the
// generated code should be grouped by kind or by GroupVersion.
// When groupByKind is true, the path will be <kind>/<version>.
// When groupByKind is false, the path will be <shortGroup>/<version>.
//
//nolint:revive
func GetGeneratedGoTypePath(groupByKind bool, shortGroup string, version string, kindMachineName string) string {
	if groupByKind {
		return filepath.Join(ToPackageName(kindMachineName), ToPackageName(version))
	}
	return filepath.Join(ToPackageName(shortGroup), ToPackageName(version))
}

// kindResource returns the API resource name for the kind, which comes from the kind's definition.
// It falls back to the lowercased PluralName for a VersionedKind which was not built from a definition.
func kindResource(kind codegen.VersionedKind) string {
	if kind.Resource != "" {
		return kind.Resource
	}
	return strings.ToLower(kind.PluralName)
}
