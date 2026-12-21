// Package manifestutil assembles SDK kind definitions during generation and import.
package manifestutil

import (
	"fmt"
	"reflect"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// AddVersion records a kind's schema and checks that its shared properties agree.
func AddVersion(kinds map[string]app.KindDefinition, version string, kind app.ResolvedKind) error {
	def, exists := kinds[kind.Kind]
	if !exists {
		def = kind.KindDefinition
		def.Versions = make(map[string]app.VersionedKindDefinition)
		kinds[kind.Kind] = def
	} else {
		if _, duplicate := def.Versions[version]; duplicate {
			return fmt.Errorf("duplicate kind %q in version %q", kind.Kind, version)
		}
		shared := def
		shared.Versions = nil
		if !reflect.DeepEqual(shared, kind.KindDefinition) {
			return fmt.Errorf("kind %s shared properties differ across versions", kind.Kind)
		}
	}
	def.Versions[version] = kind.VersionedKindDefinition
	return nil
}
