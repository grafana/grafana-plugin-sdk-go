package plugin

import (
	"strings"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// settingsKind is the minimal Settings kind an app plugin declares in its own group.
func settingsKind() sdkmanifest.VersionedKindDefinition {
	return sdkmanifest.VersionedKindDefinition{
		Health: &sdkmanifest.ManifestVersionKindHealth{Endpoint: new(true)},
	}
}

// settingsAPI returns the group named by the plugin ID, with the Settings kind.
func settingsAPI(id string) sdkmanifest.GroupDefinition {
	return sdkmanifest.GroupDefinition{Kinds: map[string]sdkmanifest.KindDefinition{"Settings": {Versions: map[string]sdkmanifest.VersionedKindDefinition{"v0alpha1": settingsKind()}, Plural: "Settings", Resource: "app"}}, Group: id, Versions: []sdkmanifest.VersionDefinition{{
		Name: "v0alpha1", Served: true,
	}}}
}

// appManifest returns a manifest for the app plugin id that declares only its Settings kind.
func appManifest(id string) sdkmanifest.PluginManifest {
	return sdkmanifest.PluginManifest{ID: id, APIs: []sdkmanifest.GroupDefinition{settingsAPI(id)}}
}

// settingsKindJSON is settingsKind in a plugin.api.json document.
const settingsKindJSON = `"Settings":{"plural":"Settings","resource":"app","versions":{"v1":{"health":{"endpoint":true}}}}`

func settingsAPIJSON(id string) string {
	return `{"group":"` + id + `","versions":[{"name":"v0alpha1","served":true}],"kinds":{` + strings.Replace(settingsKindJSON, "v1", "v0alpha1", 1) + `}}`
}
