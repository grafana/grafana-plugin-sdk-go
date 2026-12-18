package testing

configA: {
	kinds: {
		grouping: "group"
	}
	definitions: {
		manifestSchemas:  false
		encoding:         "yaml"
		path:             "custom/defs"
		manifestFileName: "custom-manifest.yaml"
	}
	codegen: {
		goEnabled:                      false
		goModule:                       "github.com/example/module"
		goModGenPath:                   "internal/mod"
		goGenPath:                      "alt/pkg/"
		goManifest:                     false
		tsGenPath:                      "alt/ts/"
		enableK8sPostProcessing:        true
		enableOperatorStatusGeneration: false
	}
}

configB: {
	codegen: {
		goModule: "github.com/example/module"
	}
}
