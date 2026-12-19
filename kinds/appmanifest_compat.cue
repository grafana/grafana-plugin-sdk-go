package kinds

manifestAPI: {
	appName:       "app-manifest"
	groupOverride: "apps.grafana.app"
	versions: {
		"v1alpha2": {
			codegen: ts: enabled: false
			kinds: [appManifestv1alpha2]
		}
	}
	roles: {
		"appmanifest:viewer": {
			title:       "AppManifest Viewer"
			description: "Get, List, and Watch AppManifests"
			kinds: [{
				kind:          "AppManifest"
				permissionSet: "viewer"
			}]
		}
	}
	roleBindings: {
		viewer: ["appmanifest:viewer"]
		editor: ["appmanifest:viewer"]
		admin: ["appmanifest:viewer"]
	}
}

// Legacy AppManifest schema for temporary app-sdk import and export. Native APIs use APIDefinition.
appManifestKind: {
	kind:  "AppManifest"
	scope: "Cluster"
	codegen: {
		ts: enabled: false
	}
}

plugin: {
	id:     "apps.grafana.app"
	server: false
	apis: {"apps.grafana.app": manifestAPI}
}
