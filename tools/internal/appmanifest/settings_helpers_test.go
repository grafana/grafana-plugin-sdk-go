package appmanifest

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// settingsAPI returns the group named by the plugin ID, with the minimal Settings kind an app
// plugin declares. It survives an export and import unchanged.
func settingsAPI(id string) app.GroupDefinition {
	schema, err := app.VersionSchemaFromMap(map[string]any{"Settings": map[string]any{"type": "object"}}, "Settings")
	if err != nil {
		panic(err)
	}
	return app.GroupDefinition{Group: id, Kinds: map[string]app.KindDefinition{app.SettingsKind: {Plural: "Settings", Resource: "app", Namespaced: true}}, PreferredVersion: "v0alpha1", Versions: []app.ManifestVersion{{
		Name: "v0alpha1", Served: true, Kinds: map[string]app.ManifestVersionKind{app.SettingsKind: {Schema: schema, Health: &app.ManifestVersionKindHealth{Endpoint: new(true)}}},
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
