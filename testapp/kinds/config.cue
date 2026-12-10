package kinds

// config is the codegen configuration for the test app. Paths are relative to the root of the
// repository: regenerate from there with `mage testapp`.
config: {
	codegen: {
		goGenPath: "testapp/pkg/apis"
	}
	definitions: {
		path: "testapp/pkg/apis/definitions"
	}
	kinds: {
		grouping: "group"
	}
}
