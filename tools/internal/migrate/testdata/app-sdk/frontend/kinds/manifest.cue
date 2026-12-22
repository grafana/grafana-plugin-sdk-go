package kinds

manifest: {
	appName:       "frontend-app"
	groupOverride: "frontend.ext.grafana.app"
	versions: {
		"v1": {kinds: [notev1]}
	}
}

notev1: {
	kind: "Note"
	schema: spec: text: string
}
