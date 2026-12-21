// Package manifestutil assembles SDK kind definitions during generation and import.
package manifestutil

import (
	"fmt"
	"reflect"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// AddVersion records a kind's schema and checks that its shared properties agree.
func AddVersion(kinds map[string]manifest.KindDefinition, name, version string, kind manifest.KindDefinition, entry manifest.VersionedKindDefinition) error {
	def, exists := kinds[name]
	if !exists {
		def = kind
		def.Versions = make(map[string]manifest.VersionedKindDefinition)
		kinds[name] = def
	} else {
		if _, duplicate := def.Versions[version]; duplicate {
			return fmt.Errorf("duplicate kind %q in version %q", name, version)
		}
		shared := def
		shared.Versions = nil
		if !reflect.DeepEqual(shared, kind) {
			return fmt.Errorf("kind %s shared properties differ across versions", name)
		}
	}
	def.Versions[version] = entry
	return nil
}
