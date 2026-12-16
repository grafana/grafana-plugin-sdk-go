package kinds

// DataSource uses named instances and Grafana's datasource endpoints.
datasourcev1: {
	kind:       "DataSource"
	pluralName: "DataSources"
	resource:   "datasources"
	scope:      "Namespaced"
	schema: spec: {
		title: string
		url:   string
		jsonData: {region?: string}
	}
	query: {}
	health: details: {
		application: string
		features: {rulerApiEnabled: bool}
	}
}
