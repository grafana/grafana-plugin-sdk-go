package appmanifest

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// settingsAPI returns the group named by the plugin ID, with the minimal Settings kind an app
// plugin declares. It survives an export and import unchanged.
func settingsAPI(id string) manifest.GroupDefinition {
	schema, err := manifest.RawSchemaFromMap(map[string]any{"Settings": map[string]any{"type": "object"}}, "Settings")
	if err != nil {
		panic(err)
	}
	return manifest.GroupDefinition{Group: id, Kinds: map[string]manifest.KindDefinition{manifest.SettingsKind: {Versions: map[string]manifest.VersionedKindDefinition{"v0alpha1": {Schema: schema, Health: &manifest.ManifestVersionKindHealth{Endpoint: new(true)}}}, Plural: "Settings", Resource: "app"}}, PreferredVersion: "v0alpha1", Versions: []manifest.VersionDefinition{{
		Name: "v0alpha1", Served: true,
	}}}
}

// legacySettingsKind is the kind of settingsAPI in a legacy AppManifest document.
const legacySettingsKind = `{"kind":"Settings","plural":"Settings","resource":"app","scope":"Namespaced","schemas":{"Settings":{"type":"object"}},"health":{"endpoint":true}}`

// SettingsAPI and LegacySettingsKind give the external test package settingsAPI and
// legacySettingsKind.
var (
	SettingsAPI        = settingsAPI
	LegacySettingsKind = legacySettingsKind
)
