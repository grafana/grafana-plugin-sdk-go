package app

import "reflect"

// KindCapabilities is the indexing, storage, embedding, and feature view of a kind.
// It is not a resource and has no identity, schema, routes, or resource envelope.
// Omitted settings retain the defaults declared by their corresponding kind fields.
type KindCapabilities struct {
	Search           *ManifestVersionKindSearch       `json:"search,omitzero" yaml:"search,omitempty"`
	SelectableFields []string                         `json:"selectableFields,omitempty" yaml:"selectableFields,omitempty"`
	SearchFields     []ManifestVersionKindSearchField `json:"searchFields,omitempty" yaml:"searchFields,omitempty"`
	Storage          *ManifestVersionKindStorage      `json:"storage,omitzero" yaml:"storage,omitempty"`
	Embed            *ManifestVersionKindEmbed        `json:"embed,omitzero" yaml:"embed,omitempty"`
	Extensions       *ManifestVersionKindExtensions   `json:"extensions,omitzero" yaml:"extensions,omitempty"`
}

// Capabilities returns an independent view of this kind's capabilities.
// It preserves omitted settings and explicit false values without applying defaults.
func (k ManifestVersionKind) Capabilities() KindCapabilities {
	view := KindCapabilities{
		Search: k.Search, SelectableFields: k.SelectableFields, SearchFields: k.SearchFields,
		Storage: k.Storage, Embed: k.Embed, Extensions: k.Extensions,
	}
	return copyManifestValue(reflect.ValueOf(view)).Interface().(KindCapabilities)
}
