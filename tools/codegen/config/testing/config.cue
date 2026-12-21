package testing

configA: {
	definitions: {
		manifestSchemas:    false
		path:               "custom/defs"
		pluginManifestPath: "src/plugin.api.json"
	}
	codegen: {
		goEnabled:    false
		goModule:     "github.com/example/module"
		goModGenPath: "internal/mod"
		goGenPath:    "alt/pkg/"
		tsGenPath:    "alt/ts/"
	}
}

configB: {
	codegen: {
		goModule: "github.com/example/module"
	}
}
