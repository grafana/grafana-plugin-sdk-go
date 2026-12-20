package v1alpha1

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// MarshalJSONTo emits only name and rewrite for aliases and preserves concrete version fields.
func (v ManifestVersion) MarshalJSONTo(enc *jsontext.Encoder) error {
	type plain ManifestVersion
	if v.Rewrite != nil || len(v.Kinds) > 0 {
		return json.MarshalEncode(enc, plain(v))
	}
	return json.MarshalEncode(enc, struct {
		plain
		Kinds map[string]ManifestVersionKind `json:"kinds"`
	}{plain(v), v.Kinds})
}
