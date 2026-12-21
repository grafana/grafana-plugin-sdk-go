package testing

// settingsAPI is the group named by an app plugin's ID, with the Settings kind every app
// plugin declares. Its appName keeps its generated files apart from the plugin's other API.
settingsAPI: versions: v0alpha1: {}
settingsAPI: kinds: Settings: versions: v0alpha1: {
	kind:     "Settings"
	resource: "app"
	schema: spec: {}
	health: endpoint: true
}

testPlugin: {
	id: "test-app"
	apis: "testapp.ext.grafana.app": kinds: TestKind: hooks: conversions: default: engine: "plugin"
	server: true
	apis: {
		"test-app": settingsAPI & {appName: "test-settings"}
		"testapp.ext.grafana.app": (_pluginAPI & {input: testManifest}).output
	}
}

customPlugin: {
	id: "custom-app"
	apis: "customapp.ext.grafana.app": kinds: CustomKind: hooks: conversions: default: engine: "plugin"
	server: true
	apis: {
		"custom-app": settingsAPI & {appName: "custom-settings"}
		"customapp.ext.grafana.app": (_pluginAPI & {input: customManifest}).output
	}
}

integrationPlugin: {
	id: "integration"
	server: true
	apis: {"integration.ext.grafana.app": (_pluginAPI & {input: integrationManifest}).output}
}

// The standalone parser fixtures expose a list of kinds per version.
_pluginAPI: {
	input: _
	output: {
		for key, value in input if key != "versions" {(key): value}
		for v, version in input.versions {
			versions: (v): {for key, value in version if key != "kinds" {(key): value}}
			for k in version.kinds {kinds: (k.kind): versions: (v): k}
		}
	}
}
