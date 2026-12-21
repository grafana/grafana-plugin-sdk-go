package manifest

// KindCapabilities configures behavior shared by all versions of a kind.
type KindCapabilities struct {
	// Embed sets the revision shared by all version-specific embedding documents.
	Embed *ManifestResourceEmbed

	// Storage declares storage-related behavior for this kind.
	Storage *ManifestVersionKindStorage

	// Search declares which search endpoints are served for this kind.
	// A nil value, or a nil field within it, means the endpoint takes its default.
	Search *ManifestVersionKindSearch

	// Provisioning declares whether provisioning (Git Sync) manages this kind.
	Provisioning *ManifestVersionKindProvisioning

	// UI declares how user interfaces display this kind.
	UI *ManifestVersionKindUI
}

// ManifestResourceEmbed configures declarative embeddings across all API versions of a resource.
type ManifestResourceEmbed struct {
	// ReembedVersion is a manual revision for requesting re-embedding of existing resources.
	// Increase it when a backfill is needed; changing the declared inputs does not require a bump by itself.
	ReembedVersion int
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

// ManifestVersionKindStorage declares storage-related behavior for a kind.
type ManifestVersionKindStorage struct {
	// ListKeys controls whether the kind serves generic list-keys endpoints. Nil defaults to true.
	ListKeys *bool
}

// ManifestVersionKindSearch declares which search endpoints are served for a kind.
// Each field is a pointer so that an unset value can keep the endpoint's default.
// The /search, /trash, and /search/hybrid paths remain reserved for the kind when endpoints are disabled.
type ManifestVersionKindSearch struct {
	// Endpoint declares whether the kind serves the /search endpoint. A nil value defaults to true.
	Endpoint *bool
	// Trash declares whether the kind serves the /trash endpoint. A nil value defaults to true.
	Trash *bool
	// Hybrid declares whether the kind serves the /search/hybrid endpoint. A nil value
	// defaults to false: serving it requires embeddings for the kind, so kinds opt in
	// rather than out.
	Hybrid *bool
	// Global declares whether the kind is included in the namespace-wide search index.
	// A nil value defaults to false: each kind must check how its documents are
	// authorized before they can be returned next to other kinds.
	Global *bool
}

// ManifestVersionKindProvisioning declares whether provisioning (Git Sync) manages a kind.
type ManifestVersionKindProvisioning struct {
	// Enabled declares whether provisioning manages resources of this kind. A nil value defaults to true.
	Enabled *bool
}

// ManifestVersionKindUI declares how user interfaces display a kind.
type ManifestVersionKindUI struct {
	// Icon is the name of a Grafana UI icon for the kind.
	Icon string
	// Route is the path of the page of one resource, such as "/a/my-app/widgets/{name}".
	// User interfaces replace {name} with the name of the resource.
	Route string
	// CreateRoute is the path of the page that creates a resource of the kind, such as "/a/my-app/widgets/new".
	CreateRoute string
	// Label is the English name of the kind as it reads inside a sentence, such as "widget".
	// Without it, user interfaces use Kind in lower case.
	Label string
	// LabelPlural is the plural of Label, such as "widgets". Without it, user interfaces use Plural.
	LabelPlural string
}
