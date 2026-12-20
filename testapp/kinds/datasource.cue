package kinds

// DataSource uses named instances and Grafana's datasource endpoints.
datasourcev1: {
	kind:       "DataSource"
	pluralName: "DataSources"
	resource:   "datasources"
	namespaced: true
	schema: spec: jsonData: {
		region?: string
		[string]: _
	}
	query: {}
	health: details: {
		application: string
		features: {rulerApiEnabled: bool}
	}
}
