package v1alpha1

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
)

type groupDefinitionRole struct {
	Title       string                    `json:"title"`
	Description string                    `json:"description"`
	Kinds       []groupDefinitionRoleKind `json:"kinds"`
	Routes      []string                  `json:"routes"`
}

type groupDefinitionRoleKind struct {
	Kind          string   `json:"kind"`
	PermissionSet *string  `json:"permissionSet,omitempty"`
	Verbs         []string `json:"verbs,omitempty"`
}

// UnmarshalJSON to unmarshal Kinds into the correct type
func (r *Role) UnmarshalJSON(data []byte) error {
	m := groupDefinitionRole{}
	err := json.Unmarshal(data, &m, jsonv1.DefaultOptionsV1())
	if err != nil {
		return err
	}
	r.Title = m.Title
	r.Description = m.Description
	r.Routes = make([]string, len(m.Routes))
	copy(r.Routes, m.Routes)
	r.Kinds = make([]RoleKind, len(m.Kinds))
	for idx, k := range m.Kinds {
		if k.PermissionSet != nil {
			r.Kinds[idx] = RoleKindWithPermissionSet{
				Kind:          k.Kind,
				PermissionSet: RoleKindWithPermissionSetPermissionSet(*k.PermissionSet),
			}
		} else {
			verbs := make([]string, len(k.Verbs))
			copy(verbs, k.Verbs)
			r.Kinds[idx] = RoleKindWithVerbs{
				Kind:  k.Kind,
				Verbs: verbs,
			}
		}
	}
	return nil
}
