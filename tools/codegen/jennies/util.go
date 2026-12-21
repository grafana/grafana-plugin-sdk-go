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

// GetGeneratedGoTypePath returns the package directory shared by a group version.
func GetGeneratedGoTypePath(shortGroup, version string) string {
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
