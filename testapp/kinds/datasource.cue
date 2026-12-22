package kinds

// DataSource uses named instances and Grafana's datasource endpoints.
datasourcev1: {
	schema: spec: jsonData: {
		region?: string
		[string]: _
	}
	query: {
		queryTypes: [{
			name: "wave"
			schema: close({
				chunks?:   int
				rows?:     int
				delayMs?:  int
				error?:    string
				spectrum?: int
			})
		}]
		examples: [{name: "Wave", queryType: "wave", saveModel: {rows: 10}}]
	}
	health: details: {
		application: string
		features: {rulerApiEnabled: bool}
	}
}
