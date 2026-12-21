package kinds

// Paths are relative to the repository root; regenerate with mage kinds.
config: {
	codegen: {
		goServerEnabled: true
		goGenPath:       "testapp/pkg/apis"
		rtkGenPath:      "testapp/src/generated"
	}
	definitions: {
		pluginManifestPath: "testapp/pkg/plugin.api.json"
	}
}
