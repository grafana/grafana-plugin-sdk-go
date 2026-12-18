package kinds

// Paths are relative to the repository root. Regenerate both configurations with mage kinds.
_sdkConfig: {
	definitions: {
		// The SDK uses generated Go types, not a deployable app manifest.
		genManifest: false
	}
	kinds: grouping: "group"
}

config: _sdkConfig & {
	codegen: goGenPath: "apis"
	manifestSelectors: ["manifest"]
}

pluginManifestConfig: _sdkConfig & {
	codegen: goGenPath: "apis/plugins"
	manifestSelectors: ["pluginManifestDefinition"]
}
