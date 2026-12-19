package kinds

// The SDK generates Go types, not a deployable plugin manifest.
_sdkConfig: {
	definitions: genManifest: false
	codegen: tsEnabled:       false
}
config: _sdkConfig & {
	kinds: grouping:    "group"
	codegen: goGenPath: "apis"
	manifestSelectors: ["plugin"]
}
pluginManifestConfig: _sdkConfig & {
	codegen: goGenPath: "apis/api"
	kinds: grouping:    "kind"
	manifestSelectors: ["pluginManifestDefinition"]
}
