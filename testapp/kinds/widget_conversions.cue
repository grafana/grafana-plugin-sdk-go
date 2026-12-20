package kinds

widgetConversions: {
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
