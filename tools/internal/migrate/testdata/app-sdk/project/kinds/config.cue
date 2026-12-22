package kinds

config: {
	definitions: {
		manifestVersion:  "v1alpha2"
		path:             "src"
		genCRDs:          false
		manifestFileName: "app-sdk-manifest.json"
	}
	codegen: {
		goEnabled: true
		tsGenPath: "src/generated/"
	}
	manifestSelectors: ["manifest"]
}
