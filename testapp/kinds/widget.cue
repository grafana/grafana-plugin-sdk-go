package kinds

widgetKind: {
	kind:       "Widget"
	namespaced: true
	pluralName: "Widgets"
	validation: {
		operations: ["CREATE", "UPDATE"]
	}
	mutation: {
		operations: ["CREATE", "UPDATE"]
	}
}

widgetv1alpha1: widgetKind & {
	schema: {
		spec: {
			title: string
			// size is in centimeters.
			size: int
		}
	}
}

widgetv1: widgetKind & {
	schema: {
		spec: {
			title: string
			size:  "small" | "medium" | "large"
			tags?: [...string]
		}
		status: {
			// observedGeneration is the generation the app last saw.
			observedGeneration?: int
		}
	}
	routes: {
		"/describe": {
			"GET": {
				operationId: "describeWidget"
				// The route declares the permission; reader grants Widget/describe.
				authz: {resource: "widgets", subresource: "describe", verb: "get"}
				summary: "Describes a widget in one sentence."
				request: {}
				response: {
					description: string
				}
			}
		}
	}
}
