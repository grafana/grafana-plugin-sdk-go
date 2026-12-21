package app

// KindCapabilities configures behavior shared by all versions of a kind.
type KindCapabilities struct {
	// Embed sets the revision shared by all version-specific embedding documents.
	Embed *ManifestResourceEmbed `json:"embed,omitzero" yaml:"embed,omitempty"`

	// Storage declares storage-related behavior for this kind.
	Storage *ManifestVersionKindStorage `json:"storage,omitzero" yaml:"storage,omitempty"`

	// Search declares which search endpoints are served for this kind.
	// A nil value, or a nil field within it, means the endpoint takes its default.
	Search *ManifestVersionKindSearch `json:"search,omitzero" yaml:"search,omitempty"`

	// Provisioning declares whether provisioning (Git Sync) manages this kind.
	Provisioning *ManifestVersionKindProvisioning `json:"provisioning,omitzero" yaml:"provisioning,omitempty"`

	// UI declares how user interfaces display this kind.
	UI *ManifestVersionKindUI `json:"ui,omitzero" yaml:"ui,omitempty"`
}

// ManifestResourceEmbed configures declarative embeddings across all API versions of a resource.
type ManifestResourceEmbed struct {
	// ReembedVersion is a manual revision for requesting re-embedding of existing resources.
	// Increase it when a backfill is needed; changing the declared inputs does not require a bump by itself.
	ReembedVersion int `json:"reembedVersion" yaml:"reembedVersion"`
}

// HasListKeysEndpoint reports whether the kind serves generic list-keys endpoints.
// Kinds serve them unless they explicitly opt out.
func (m KindCapabilities) HasListKeysEndpoint() bool {
	return m.Storage == nil || m.Storage.ListKeys == nil || *m.Storage.ListKeys
}

// HasSearchEndpoint reports whether the kind serves the /search endpoint.
// Kinds serve it unless they explicitly opt out.
func (m KindCapabilities) HasSearchEndpoint() bool {
	return m.Search == nil || m.Search.Endpoint == nil || *m.Search.Endpoint
}

// HasTrashEndpoint reports whether the kind serves the /trash endpoint.
// Kinds serve it unless they explicitly opt out.
func (m KindCapabilities) HasTrashEndpoint() bool {
	return m.Search == nil || m.Search.Trash == nil || *m.Search.Trash
}

// HasHybridEndpoint reports whether the kind serves the /search/hybrid endpoint.
// Kinds do not serve it unless they explicitly opt in, the reverse of the other two:
// it needs embeddings for the kind, which are neither free nor automatic.
func (m KindCapabilities) HasHybridEndpoint() bool {
	return m.Search != nil && m.Search.Hybrid != nil && *m.Search.Hybrid
}

// InGlobalSearchIndex reports whether the kind is included in the namespace-wide search index.
// Kinds are not included unless they explicitly opt in.
func (m KindCapabilities) InGlobalSearchIndex() bool {
	return m.Search != nil && m.Search.Global != nil && *m.Search.Global
}

// IsProvisionable reports whether provisioning (Git Sync) manages the kind.
// Kinds are provisionable unless they explicitly opt out.
func (m KindCapabilities) IsProvisionable() bool {
	return m.Provisioning == nil ||
		m.Provisioning.Enabled == nil || *m.Provisioning.Enabled
}
