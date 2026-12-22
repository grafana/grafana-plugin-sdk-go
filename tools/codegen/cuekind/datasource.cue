package cuekind

// Shared by every DataSource version. Plugins describe the contents of jsonData.
_dataSourceSpec: close({
	title:            string
	access?:          "direct" | "proxy"
	readOnly?:        bool
	url?:             string
	user?:            string
	database?:        string
	basicAuth?:       bool
	basicAuthUser?:   string
	withCredentials?: bool
	jsonData:         {}
})

// An empty query declaration accepts any query model.
#QueryData: {
	queryTypes?: [...{
		name:         string
		description?: string
		discriminators?: [...{field: string, value: string}]
		schema: {...}
	}]
	examples?: [...{
		name:         string
		description?: string
		queryType?:   string
		saveModel: {...}
	}]
}
