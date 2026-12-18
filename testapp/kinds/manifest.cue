package kinds

// The test app has Widget in two versions and singleton app Settings. It exercises:
// conversion between the versions, validation and mutation, a route on a Widget, and routes on
// the version, namespaced and cluster-scoped.
manifest: {
	appName:       "testapp"
	groupOverride: "testapp.ext.grafana.app"
	versions: {
		"v1alpha1": v1alpha1
		"v1":       v1
	}
}

v1alpha1: {
	codegen: ts: enabled: false
	kinds: [widgetv1alpha1]
}

v1: {
	codegen: ts: enabled: false
	kinds: [widgetv1, settingsv1, datasourcev1]
	routes: {
		namespaced: {
			"/hello": {
				"GET": {
					operationId: "getHello"
					summary:     "Greets the caller, in the request's namespace."
					request: {
						parameters: [{
							name:        "name"
							in:          "query"
							description: "Who to greet. Defaults to the caller's name."
						}]
					}
					response: {
						message:   string
						namespace: string
						// user is the caller's identity, from the access token.
						user: string
					}
				}
			}
		}
		cluster: {
			"/echo": {
				"POST": {
					operationId: "echo"
					summary:     "Returns the message it is sent."
					request: {
						body: {
							message: string
						}
					}
					response: {
						message: string
						length:  int
					}
				}
			}
		}
	}
}
