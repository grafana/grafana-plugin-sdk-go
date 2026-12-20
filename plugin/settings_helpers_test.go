package plugin

import (
	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// settingsKind is the minimal Settings kind an app plugin declares in its own group.
func settingsKind() sdkapp.ManifestVersionKind {
	return sdkapp.ManifestVersionKind{
		Health: &sdkapp.ManifestVersionKindHealth{Endpoint: new(true)},
	}
}

// settingsAPI returns the group named by the plugin ID, with the Settings kind.
func settingsAPI(id string) sdkapp.GroupDefinition {
	return sdkapp.GroupDefinition{Kinds: map[string]sdkapp.KindDefinition{"Settings": {Plural: "Settings", Resource: "app", Namespaced: true}}, Group: id, Versions: []sdkapp.ManifestVersion{{
		Name: "v0alpha1", Served: true, Kinds: map[string]sdkapp.ManifestVersionKind{"Settings": settingsKind()},
	}}}
}

// appManifest returns a manifest for the app plugin id that declares only its Settings kind.
func appManifest(id string) sdkapp.PluginManifest {
	return sdkapp.PluginManifest{ID: id, APIs: []sdkapp.GroupDefinition{settingsAPI(id)}}
}

// settingsKindJSON is settingsKind in a plugin.api.json document.
const settingsKindJSON = `{"kind":"Settings","plural":"Settings","resource":"app","namespaced":true,"health":{"endpoint":true}}`

// settingsAPIJSON returns settingsAPI as a GroupDefinition in a plugin.api.json document.
func settingsAPIJSON(id string) string {
	return `{"apiVersion":"app.grafana.app/v1alpha1","kind":"GroupDefinition","spec":{"group":"` + id + `","versions":[{"name":"v0alpha1","served":true,"kinds":[` + settingsKindJSON + `]}]}}`
}
