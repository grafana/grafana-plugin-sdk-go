package testing

configJson: {
	definitions: {
		manifestSchemas: true
		path:            "codegen/testing/golden_generated/manifest"
		encoding:        "json"
	}
	codegen: {
		goGenPath:    "codegen/testing/golden_generated/go/groupbygroup"
		goModule:     "codegen-tests"
		goModGenPath: "pkg/generated"
		tsGenPath:    "codegen/testing/golden_generated/typescript/versioned"
	}
	kinds: {
		grouping: "group"
	}
	manifestSelectors: ["customManifest", "testManifest"]
}

configYaml: {
	definitions: {
		manifestSchemas: true
		path:            "codegen/testing/golden_generated/manifest"
		encoding:        "yaml"
	}
	codegen: {
		goGenPath:    "codegen/testing/golden_generated/go/groupbygroup"
		goModule:     "codegen-tests"
		goModGenPath: "pkg/generated"
		tsGenPath:    "codegen/testing/golden_generated/typescript/versioned"
	}
	kinds: {
		grouping: "group"
	}
	manifestSelectors: ["customManifest", "testManifest"]
}

configKind: {
	definitions: {
		manifestSchemas: true
		path:            "codegen/testing/golden_generated/manifest"
		genManifest:     false
	}
	codegen: {
		goGenPath:    "codegen/testing/golden_generated/go/groupbykind"
		goModule:     "codegen-tests"
		goModGenPath: "pkg/generated"
		tsGenPath:    "codegen/testing/golden_generated/typescript/versioned"
	}
	kinds: {
		grouping: "kind"
	}
	manifestSelectors: ["customManifest"]
}

configIntegrationGen1: {
	definitions: {
		manifestSchemas: true
		encoding:        "json"
	}
	codegen: {
		goGenPath: "pkg/gen1"
		tsGenPath: "ts/gen1"
		goModGenPath: "pkg/generated"
	}
	kinds: {
		grouping: "kind"
	}
	manifestSelectors: ["testManifest", "customManifest"]
}

configIntegrationGen2: {
	definitions: {
		manifestSchemas: true
		encoding:        "yaml"
	}
	codegen: {
		goGenPath: "pkg/gen2"
		tsGenPath: "ts/gen2"
		goModGenPath: "pkg/generated"
	}
	kinds: {
		grouping: "group"
	}
	manifestSelectors: ["testManifest", "customManifest"]
}

configIntegrationGen3: {
	manifestSelectors: ["integrationManifest"]
	kinds: grouping: "group"
}
