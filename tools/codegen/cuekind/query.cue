package cuekind

// Grafana time expression such as now-1h, an RFC 3339 timestamp, or epoch milliseconds.
#QueryTime: string | int

// A single query. Plugin fields appear alongside these common fields.
#DataQuery: {
	// Identifier unique within the request. It is the key in results.
	refId?: string
	// Selects a query model supported by the plugin.
	queryType?: string
	// Maximum number of points requested per series.
	maxDataPoints?: int64
	// Suggested interval between points in milliseconds.
	intervalMs?: number
	// When true, Grafana hides this query's results from the panel.
	// The query may still run as input to an expression.
	hide?: bool
	// If supplied, the UID must match the data source in the path.
	datasource?: {
		uid?:        string
		type?:       string
		apiVersion?: string
		...
	}
	// Overrides the request time range for this query.
	timeRange?: {
		from: #QueryTime
		to:   #QueryTime
	}
	...
}
