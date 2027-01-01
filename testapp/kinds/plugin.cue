package kinds

import "time"

// The plugin's properties, APIs and background tasks.
// Generation adds the versioned PluginManifest envelope to plugin.api.json.
plugin: {
	// This must match the id in plugin.json
	id: "testapp-app"

	title:       "Plugin SDK test app"
	description: "Demonstrates the plugin SDK APIs and background tasks."

	// declare each API group+version
	apis: {
		// app/instance
		"testapp-app": {
			preferredVersion: "v1"
			versions: {
				v1: {}
				v1alpha1: {
					goTypes: true
					// Its parameters, body and response are Go types too, named for the operation.
					routes: namespaced: "/summarizenotes": POST: {
						operationId: "summarizeNotes"
						summary:     "Counts the notes it is sent, and lists those of one severity."
					}
				}
			}
			kinds: {
				Settings: {
					resource:   "app"
					versions: v1: settingsv1
				}
				Widget: {
					operatorState: true
					capabilities: {
						ui: {icon: "apps", label: "widget", labelPlural: "widgets"}
						embed: reembedVersion: 1
					}
					versions: {
						v1:       widgetv1
						v1alpha1: widgetv1alpha1
					}
				}

				// Presets are shared across namespaces. Users can get and list them.
				WidgetPreset: {
					clusterScoped: userReadable: true
					versions: v1: widgetPresetv1
				}

				// A layout is JSON that the frontend owns. With no schema, its spec holds any JSON object.
				WidgetLayout: versions: v1: {}

				// A note's spec and status are Go types, in pkg/apis/testappapp/v1alpha1/widgetnote.go.
				WidgetNote: versions: v1alpha1: selectableFields: ["spec.widget"]
			}
		}

		// arbitrary group
		"testapp.ext.grafana.app": versions: {
			v1alpha1: testappRoutes & {goRestful: "./testapp/pkg/greeting"}
			v0alpha1: {rewrite: v1alpha1}
		}

		// Datasource (without routes or proxy)
		"testapp-app.datasource.grafana.app": {
			versions: v0alpha1: {}
			kinds: DataSource: {
				resource:   "datasources"
				versions: v0alpha1: datasourcev1
			}
		}
	}

	// The plugin requires backend callbacks
	server: true

	// Process settings. Each ticker needs a positive interval.
	config: {
		propertyX: int & >=0 & <=100 | *50
		watcher: interval:    time.Duration | *"5m"
		reconciler: interval: time.Duration | *"10m"
	}

	// Background processes
	runnable: [{
		target:      "watcher"
		description: "watch system events and do stuff (dummy for now)"
	}, {
		target:      "reconciler"
		description: "periodically check all items (dummy for now)"
	}]

	// Roles apply across versions. Generation infers a unique kind's group.
	roles: {
		// Short role names and binding references render as "<plugin ID>:<name>".
		declare: {
			reader: {
				title:       "Test app reader"
				description: "Read widgets and datasource settings, and describe widgets."
				kinds: [
					// Infer the group; Widget exists in two versions of the same group.
					{kind: "Widget", permissionSet: "viewer"},
					// Explicit groups also work, including the datasource group.
					{group: "testapp-app.datasource.grafana.app", kind: "DataSource", permissionSet: "viewer"},
				]
			}
			editor: {
				title:       "Test app editor"
				description: "Edit widgets and read app settings."
				kinds: [
					{kind: "Widget", permissionSet: "editor"},
					{group: "testapp-app", kind: "Settings", verbs: ["get", "list"]},
				]
			}
			admin: {
				title:       "Test app administrator"
				description: "Administer widgets and app and datasource settings."
				kinds: [
					{kind: "Widget", permissionSet: "admin"},
					{kind: "Settings", permissionSet: "admin"},
					{kind: "DataSource", permissionSet: "admin"},
				]
			}
		}
		// Omitted bindings use the cumulative reader/editor/admin defaults.
	}

	// Access defines what permissions the plugin itself has, and what permissions it delegates to callers.
	access: {
		// Define the resources the plugin process needs to access as itself
		kinds: [{
			group:    "folder.grafana.app"
			resource: "folders"
			actions: ["get", "list"]
		}]

		// When delegating, the process can access these kinds on behalf of the caller
		delegated: [{
			group:    "dashboard.grafana.app"
			resource: "dashboards"
			actions: ["get", "list"]
		}]

		// Temporary legacy IAM action/scope grants; this representation may be replaced.
		permissions: [{
			action: "dashboards:read"
			scope:  "dashboards:uid:*"
		}]
	}
}
