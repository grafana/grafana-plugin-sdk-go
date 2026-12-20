package kinds

import "time"

// The plugin's properties, APIs and background tasks.
// Generation adds the versioned PluginManifest envelope to plugin.api.json.
plugin: {
	// This must match the id in plugin.json
	id: "testapp-app"

	// Description
	title:       "Plugin SDK test app"
	description: "Demonstrates the plugin SDK APIs and background tasks."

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

	conversions: "testapp-app": Widget: {
		default: {
			engine:      "plugin"
			description: "Call the plugin for other version pairs"
		}
		source: v1alpha1: target: v1: {
			description: "Classify the size in centimeters"
			engine:      "risor"
			script: """
				{
				    ...object,
				    spec: {
				        title: object.spec.title,
				        size: if (object.spec.size <= 10) {"small"}
				              else if (object.spec.size <= 100) {"medium"}
				              else {"large"}
				    }
				}
				"""
		}
		source: v1: target: v1alpha1: {
			description: "Choose a representative size in centimeters and drop v1 status"
			engine:      "risor"
			script: """
				const {status = {}, ...resource} = object;
				{
				    ...resource,
				    spec: {
				        title: object.spec.title,
				        size: if (object.spec.size == "small") {5}
				              else if (object.spec.size == "medium") {50}
				              else {500}
				    }
				}
				"""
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
					// Grant a custom subresource with explicit verbs instead of a permission set.
					{kind: "Widget/describe", verbs: ["get"]},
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
