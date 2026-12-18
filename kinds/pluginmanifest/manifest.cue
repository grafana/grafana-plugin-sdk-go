package pluginmanifest

manifest: {
	appName: "plugin-manifest"
	groupOverride: "plugins.grafana.app"
	versions: v1alpha1: {
		codegen: ts: enabled: false
		kinds: [pluginManifest]
	}
}

config: {
	codegen: goGenPath: "apis/plugins"
	definitions: genManifest: false
	kinds: grouping: "group"
}

pluginManifest: {
	kind: "PluginManifest"
	scope: "Cluster"
	codegen: ts: enabled: false
	schema: {
		#API: {
			// Each group is an independently versioned AppManifest document.
			apiVersion: string
			kind: "AppManifest"
			metadata?: {[string]: _}
			spec: {[string]: _}
			status?: {[string]: _}
		}
		spec: {
			// ID identifies the plugin and its settings API group.
			id: string
			name?: string
			version?: string
			// APIs declares the plugin ID group and groups ending in .ext.grafana.app.
			apis: [...#API]
			// Temporary legacy IAM grants; this representation may be replaced.
			permissions?: [...{
				action: string
				scope: string
			}]
		}
	}
}
