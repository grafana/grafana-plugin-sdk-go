package kinds

manifest: {
	appName:       "project-app"
	groupOverride: "project.ext.grafana.app"
	versions: {
		"v1": v1
	}
	extraPermissions: {
		accessKinds: [{group: "folder.grafana.app", resource: "folders", actions: ["get"]}]
	}
	operatorURL: "https://operator.example"
}

v1: {
	kinds: [widgetv1]
	routes: namespaced: {
		"/reports": {
			"GET": {
				name: "getReports"
				response: {count: int}
			}
		}
	}
}

widgetv1: {
	kind:  "Widget"
	scope: "Namespaced"
	schema: {
		spec: {
			// name is a field of the schema, not a route name.
			name: string
		}
	}
}
