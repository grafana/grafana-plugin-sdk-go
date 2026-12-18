package kinds

// config is the codegen configuration for the kinds the SDK owns. Paths are relative to the
// root of the repository: regenerate from there with `mage kinds`.
config: {
	codegen: {
		goGenPath: "apis"
	}
	definitions: {
		// The SDK uses generated Go types, not a deployable app manifest.
		genManifest: false
	}
	kinds: {
		grouping: "group"
	}
}
