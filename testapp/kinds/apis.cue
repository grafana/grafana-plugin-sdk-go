package kinds

// Custom routes served by the extension API.
testappRoutes: {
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
