package kinds

config: {
	definitions: {
		manifestVersion:  "v1alpha2"
		path:             "src"
		genCRDs:          false
		manifestFileName: "app-sdk-manifest.json"
	}
	codegen: {
		goEnabled: false
		tsGenPath: "src/generated/"
	}
}
