package kinds

config: {
	definitions: {
		manifestVersion: "v1alpha2"
		path:            "src"
		genCRDs:         false
	}
	codegen: {
		goEnabled: true
		tsGenPath: "src/generated/"
	}
}
