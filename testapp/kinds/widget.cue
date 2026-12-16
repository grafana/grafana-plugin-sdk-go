package kinds

widgetKind: {
	kind:       "Widget"
	scope:      "Namespaced"
	pluralName: "Widgets"
	
	// Widgets are stored as v1 and converted to and from v1alpha1.
	conversion: true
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
	validation: {
		operations: ["CREATE", "UPDATE"]
	}
	mutation: {
		operations: ["CREATE", "UPDATE"]
	}
	routes: {
		"/describe": {
			"GET": {
				operationId: "describeWidget"
				summary:     "Describes a widget in one sentence."
				request: {}
				response: {
					description: string
				}
			}
		}
	}
}
