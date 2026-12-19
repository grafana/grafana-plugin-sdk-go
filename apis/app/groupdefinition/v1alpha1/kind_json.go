package v1alpha1

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
)

// UnmarshalJSONFrom requires an explicit boolean in the wire format.
// CUE supplies the default before emitting JSON.
func (k *ManifestVersionKind) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain ManifestVersionKind
	var value struct {
		plain
		Namespaced *bool          `json:"namespaced"`
		Scope      jsontext.Value `json:"scope"`
	}
	if err := json.UnmarshalDecode(dec, &value); err != nil {
		return err
	}
	if len(value.Scope) > 0 {
		return errors.New("kind.scope is not supported; use namespaced")
	}
	if value.Namespaced == nil {
		return errors.New("kind.namespaced must be a boolean")
	}
	*k = ManifestVersionKind(value.plain)
	k.Namespaced = *value.Namespaced
	return nil
}
