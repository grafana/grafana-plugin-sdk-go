package kinds

#VersionOpenAPI: {
	// The path values are relative to the version root (eg, they do NOT include /apis/{group}/{version})
	paths: {
		[string]: _ // follows the openapi 3.0 spec implemented by k8s
	}
	components?: #OpenAPIComponents
}

#OpenAPIComponents: {
	schemas?: {
		[string]: _ // follows the openapi 3.0 spec implemented by k8s
	}
	responses?: {
		[string]: _
	}
	examples?: {
		[string]: _
	}
}

#VersionDefinition: {
	// Name is the version name string, such as "v1" or "v1alpha1"
	name: =~"^v(0|[1-9][0-9]*)((alpha|beta)(0|[1-9][0-9]*))?$"
	// Rewrite declares an identical version. Runtime rewriting is not yet supported.
	rewrite?: string
	// Served dictates whether this version is served by the API server.
	// A version cannot be removed from a manifest until it is no longer served.
	served?: bool | *true
	// Define custom routes (cluster, namespaced, and sub-resources) and additional schemas
	openapi?: #VersionOpenAPI
}

// GroupDefinition describes one group in a PluginManifest.
#GroupDefinition: {
	group: string
	// Versions is the list of versions for this manifest, in order.
	versions: [...#VersionDefinition]
	// Kind definitions keyed by kind name.
	kinds?: {[string]: #KindDefinition}
	// PreferredVersion is the preferred version for API use. If empty, it will use the latest from versions.
	preferredVersion?: string
}
