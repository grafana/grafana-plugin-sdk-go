package kinds

// The SDK generates Go types, not a deployable plugin manifest.
_sdkConfig: {
	definitions: genManifest: false
	codegen: tsEnabled: false
	kinds: grouping: "group"
}
config: _sdkConfig & {
	codegen: goGenPath: "apis"
	manifestSelectors: ["plugin"]
}
pluginManifestConfig: _sdkConfig & {
	codegen: goGenPath: "apis/plugins"
	manifestSelectors: ["pluginManifestDefinition"]
}
