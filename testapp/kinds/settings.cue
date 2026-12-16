package kinds

settingsv1: {
	kind:       "Settings"
	pluralName: "Settings"
	resource:   "app"
	scope:      "Namespaced"

	schema: spec: {
		// The service the plugin connects to. These fields live directly in spec.
		endpoint: string
		retries?: int & >=0
	}

	health: details: {
		application: string
		features: {rulerApiEnabled: bool}
	}

	secure: [{
		key: "apiToken", description: "API token used by Grafana Router for upstream requests."
	}]

	routes: {
		"/resources/test": {"GET": {
			operationId: "getSettingsResourceTest"
			request: {}
			response: {url: string}
		}}

		"/resources/test/{path:*}": {"GET": {
			operationId: "getSettingsResourceTestWithPath"
			responseMetadata: typeMeta: false
			request: {}
			response: {[string]: _}
		}}

		"/proxy/something": {"GET": {
			operationId: "proxySettingsGetSomething"

			// x-grafana-proxy requests are handled the grafana host.  they are not passed to the backend
			extensions: "x-grafana-proxy": {
				url: "{{.JsonData.endpoint}}/status"
				reqRole: "Viewer"
				headers: [
					{name: "Accept", content: "application/json"},
					{name: "Authorization", content: "Bearer {{.SecureJsonData.apiToken}}"},
				]
				urlParams: [{name: "source", content: "testapp"}]
			}
			request: {}
			response: {[string]: _}
		}}
	}
}
