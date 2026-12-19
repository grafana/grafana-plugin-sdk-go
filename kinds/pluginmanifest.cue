package kinds

pluginManifestDefinitionAPI: {
	appName:       "plugin-manifest"
	groupOverride: "plugins.grafana.app"
	versions: v1alpha1: {
		codegen: ts: enabled: false
		kinds: [pluginManifest, apiDefinition]
	}
}

pluginManifest: {
	kind:  "PluginManifest"
	scope: "Cluster"
	codegen: ts: enabled: false
	schema: {
		spec: {
			// ID identifies the plugin and its settings API group.
			id:       string
			name?:    string
			version?: string

			// APIs declares the plugin ID group, its .datasource.grafana.app group, and groups ending in .ext.grafana.app.
			apis: [...#API]

			// Server declares that this plugin serves handlers over gRPC.
			server: bool

			// Named background tasks available for target selection.
			runnable?: [...#Runnable]

			// Temporary legacy IAM grants; this representation may be replaced.
			permissions?: [...{
				action: string
				scope:  string
			}]
		}

		// Each group is an independently versioned APIDefinition document.
		#API: {
			apiVersion: string
			kind:       "APIDefinition"
			metadata?: {[string]: _}
			spec: {[string]: _}
			status?: {[string]: _}
		}

		#Runnable: {
			// The runnables target identifier
			target: string & =~"^[a-z0-9]([-a-z0-9]{0,13}[a-z0-9])?$" & !="all" & !="none"

			// Explain what the target does (if non obvious from the target name)
			description?: string

			// TODO, this could have permissions declared that are different than the server required permissions
		}
	}
}

pluginManifestDefinition: {
	id:     "plugins.grafana.app"
	server: false
	apis: {"plugins.grafana.app": pluginManifestDefinitionAPI}
}
