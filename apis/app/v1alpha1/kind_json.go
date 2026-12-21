package v1alpha1

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
)

// UnmarshalJSONFrom rejects obsolete scope fields that could change a kind's scope.
func (k *PluginManifestKindDefinition) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain PluginManifestKindDefinition
	return json.UnmarshalDecode(dec, (*plain)(k), json.RejectUnknownMembers(true))
}

// UnmarshalJSONFrom rejects obsolete selectors that could turn a pair into a default.
func (r *PluginManifestObjectConversion) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain PluginManifestObjectConversion
	return json.UnmarshalDecode(dec, (*plain)(r), json.RejectUnknownMembers(true))
}

// UnmarshalJSONFrom rejects shared fields misplaced on version entries.
func (k *PluginManifestVersionedKindDefinition) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain PluginManifestVersionedKindDefinition
	if err := json.UnmarshalDecode(dec, (*plain)(k), json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if k.Schemas == nil {
		return errors.New("kind version requires a schemas object")
	}
	return nil
}

// UnmarshalJSONFrom rejects version-specific fields in shared settings.
func (c *PluginManifestKindCapabilities) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain PluginManifestKindCapabilities
	return json.UnmarshalDecode(dec, (*plain)(c), json.RejectUnknownMembers(true))
}
