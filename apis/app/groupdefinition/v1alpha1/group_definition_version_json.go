package v1alpha1

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// UnmarshalJSONFrom rejects kind declarations under the group version.
func (v *VersionDefinition) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type plain VersionDefinition
	return json.UnmarshalDecode(dec, (*plain)(v), json.RejectUnknownMembers(true))
}
