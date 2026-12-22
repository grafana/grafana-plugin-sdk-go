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
