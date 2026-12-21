package kinds

widgetv1alpha1: {
	embed: fields: [{name: "title", path: "spec.title"}]
	schema: {
		spec: {
			title: string
			// size is in centimeters.
			size: int
		}
	}
}

widgetPresetv1: {
	schema: spec: {
		title: string
		size:  "small" | "medium" | "large"
	}
}

widgetv1: {
	embed: fields: [{name: "title", path: "spec.title"}]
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
