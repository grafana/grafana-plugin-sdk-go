package kinds

// The plugin's properties, APIs and background tasks.
// Generation adds the versioned PluginManifest envelope to plugin.api.json.
plugin: {
	// This must match the id in plugin.json
	id: "testapp-app"

	// Description
	name: "SDK test app"

	// declare each API group+version
	apis: {
		// app/instance
		"testapp-app": {
			v1: {
				preferred: true
				kinds: [settingsv1, widgetv1]
			}
			v1alpha1: {kinds: [widgetv1alpha1]}
		}

		// arbitrary group
		"testapp.ext.grafana.app": {
			v1alpha1: testappRoutes & {importOpenAPIFile: "v1alpha1.openapi.json"}
			v0alpha1: {rewrite: v1alpha1}
		}

		// Datasource (without routes or proxy)
		"testapp-app.datasource.grafana.app": {
			v0alpha1: {
				kinds: [datasourcev1]
			}
		}
	}

	// The plugin requires backend callbacks
	server: true

	// Background processes
	runnable: [{
		target:      "watcher"
		description: "watch system events and do stuff (dummy for now)"
	}, {
		target:      "reconciler"
		description: "periodically check all items (dummy for now)"
	},
		// TODO: Declare runnable access if different from the handler.
	]

	// TODO: Declare the access permissions the token requires while running.
}
