package testing

// settingsAPI is the group named by an app plugin's ID, with the Settings kind every app
// plugin declares. Its appName keeps its generated files apart from the plugin's other API.
settingsAPI: versions: v0alpha1: kinds: [{
	kind:     "Settings"
	resource: "app"
	schema: spec: {}
	health: endpoint: true
}]

testPlugin: {
	id: "test-app"
	apis: "testapp.ext.grafana.app": kinds: TestKind: hooks: conversions: default: engine: "plugin"
	server: true
	apis: {
		"test-app": settingsAPI & {appName: "test-settings"}
		"testapp.ext.grafana.app": testManifest
	}
}

customPlugin: {
	id: "custom-app"
	apis: "customapp.ext.grafana.app": kinds: CustomKind: hooks: conversions: default: engine: "plugin"
	server: true
	apis: {
		"custom-app": settingsAPI & {appName: "custom-settings"}
		"customapp.ext.grafana.app": customManifest
	}
}

integrationPlugin: {
	id: "integration"
	server: true
	apis: {"integration.ext.grafana.app": integrationManifest}
}
