package v1alpha2

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// MarshalJSONTo emits only name and rewrite for aliases and preserves concrete version fields.
func (v AppManifestManifestVersion) MarshalJSONTo(enc *jsontext.Encoder) error {
	type plain AppManifestManifestVersion
	if v.Rewrite != nil || len(v.Kinds) > 0 {
		return json.MarshalEncode(enc, plain(v))
	}
	return json.MarshalEncode(enc, struct {
		plain
		Kinds []AppManifestManifestVersionKind `json:"kinds"`
	}{plain(v), v.Kinds})
}
