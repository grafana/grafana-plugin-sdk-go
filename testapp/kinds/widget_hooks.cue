package kinds

// v1 uses the existing combined callback. v1alpha1 runs entirely in the router.
plugin: apis: "testapp-app": kinds: Widget: hooks: {
	mutation: {
		operations: ["CREATE", "UPDATE"]
		versions: {
			v1: engine: "plugin"
			v1alpha1: {
				engine: "risor"
				script: """
					{...object, spec: {...object.spec, size: object.spec.size ?? 50}}
					"""
			}
		}
	}
	validation: [{
		operations: ["CREATE", "UPDATE"]
		default: {
			engine:  "risor"
			script:  "(object.spec.title ?? \"\") != \"\""
			field:   "spec.title"
			message: "Title is required"
		}
		versions: v1: engine: "plugin"
	}, {
		operations: ["CREATE", "UPDATE"]
		versions: v1alpha1: {
			engine:  "risor"
			script:  "object.spec.size > 0"
			field:   "spec.size"
			message: "Size must be positive"
		}
	}]

	// Widget uses local scripts for specific version pairs and a plugin fallback.
	conversions: {
		default: {
			engine:      "plugin"
			description: "Call the plugin for other version pairs"
		}
		source: v1alpha1: target: v1: {
			description: "Classify the size in centimeters"
			engine:      "risor"
			script: """
				{
				    ...object,
				    spec: {
				        title: object.spec.title,
				        size: if (object.spec.size <= 10) {"small"}
				              else if (object.spec.size <= 100) {"medium"}
				              else {"large"}
				    }
				}
				"""
		}
		source: v1: target: v1alpha1: {
			description: "Choose a representative size in centimeters and drop v1 status"
			engine:      "risor"
			script: """
				const {status = {}, ...resource} = object;
				{
				    ...resource,
				    spec: {
				        title: object.spec.title,
				        size: if (object.spec.size == "small") {5}
				              else if (object.spec.size == "medium") {50}
				              else {500}
				    }
				}
				"""
		}
	}
}
