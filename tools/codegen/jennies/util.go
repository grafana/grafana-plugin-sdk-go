package jennies

import (
	"path/filepath"
	"regexp"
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
