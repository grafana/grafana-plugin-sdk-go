package testing

// settingsAPI is the group named by an app plugin's ID, with the Settings kind every app
// plugin declares.
settingsAPI: versions: v0alpha1: {}
settingsAPI: kinds: Settings: resource: "app"
settingsAPI: kinds: Settings: versions: v0alpha1: {
	schema: spec: {}
	health: endpoint: true
}

testPlugin: {
	id: "test-settings-app"
	apis: "testapp.ext.grafana.app": kinds: TestKind: hooks: {
		conversions: default: engine: "plugin"
		mutation: {operations: ["CREATE", "UPDATE"], default: engine: "plugin"}
		validation: [{operations: ["CREATE", "UPDATE"], default: engine: "plugin"}]
	}
	server: true
	apis: {
		"test-settings-app": settingsAPI
		"testapp.ext.grafana.app": (_pluginAPI & {input: testManifest}).output
	}
}

customPlugin: {
	id: "custom-settings-app"
	apis: "customapp.ext.grafana.app": kinds: CustomKind: hooks: conversions: default: engine: "plugin"
	server: true
	apis: {
		"custom-settings-app": settingsAPI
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
		for key, value in input if key != "versions" && key != "group" {(key): value}
		for v, version in input.versions {
			versions: (v): {for key, value in version if key != "kinds" {(key): value}}
			for k in version.kinds {
				kinds: (k.kind): {
					if k.fixedNames != _|_ {fixedNames: k.fixedNames}
					if k.namingStrategy != _|_ {namingStrategy: k.namingStrategy}
					versions: (v): {
						for key, value in k if key != "versions" && key != "kind" && key != "plural" && key != "fixedNames" && key != "namingStrategy" {(key): value}
					}
				}
			}
		}
	}
}
