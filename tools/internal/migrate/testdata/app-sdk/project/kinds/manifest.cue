package kinds

manifest: {
	appName:       "project-app"
	groupOverride: "project.ext.grafana.app"
	embed: widgets: reembedVersion: 2
	versions: {
		"v1": v1
	}
	extraPermissions: {
		accessKinds: [{group: "folder.grafana.app", resource: "folders", actions: ["get"]}]
	}
	operatorURL: "https://operator.example"
}

v1: {
	kinds: [widgetv1, gizmov1]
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
	scope: "Cluster"
	userReadable: true
	search: trash: false
	validation: operations: ["create", "update"]
	mutation: operations: ["*"]
	embed: fields: [{name: "name", path: "spec.name"}]
	schema: {
		spec: {
			// name is a field of the schema, not a route name.
			name: string
		}
	}
}

// gizmov1 declares no admission, but the Go code validates it.
gizmov1: {
	kind: "Gizmo"
	// Older app-sdk kinds name the plural plural, and mark a resource kind with apiResource.
	plural:      "Gizmoes"
	apiResource: {}
	schema: spec: size: int
}
