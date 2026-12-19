package kinds

// Only native SDK kinds are generated. Legacy AppManifest Go types are a compatibility snapshot.
config: {
	definitions: genManifest: false
	codegen: {
		typesOnly: true
		tsEnabled: false
		goGenPath: "apis/app"
	}
	kinds: grouping: "kind"
	manifestSelectors: ["pluginManifestDefinition"]
}
