package v1alpha1

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
)

// UnmarshalJSONFrom rejects obsolete scope fields that could change a kind's scope.
func (k *KindDefinition) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain KindDefinition
	return json.UnmarshalDecode(dec, (*plain)(k), json.RejectUnknownMembers(true))
}

// UnmarshalJSONFrom rejects obsolete selectors that could turn a pair into a default.
func (r *ObjectConversion) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain ObjectConversion
	return json.UnmarshalDecode(dec, (*plain)(r), json.RejectUnknownMembers(true))
}

// UnmarshalJSONFrom rejects shared fields misplaced on version entries.
func (k *VersionedKindDefinition) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain VersionedKindDefinition
	if err := json.UnmarshalDecode(dec, (*plain)(k), json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if k.Schemas == nil {
		return errors.New("kind version requires a schemas object")
	}
	return nil
}

// UnmarshalJSONFrom rejects version-specific fields in shared settings.
func (c *KindCapabilities) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain KindCapabilities
	return json.UnmarshalDecode(dec, (*plain)(c), json.RejectUnknownMembers(true))
}
