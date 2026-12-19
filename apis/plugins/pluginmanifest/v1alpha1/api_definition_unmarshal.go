package v1alpha1

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
)

type apiDefinitionRole struct {
	Title       string                  `json:"title"`
	Description string                  `json:"description"`
	Kinds       []apiDefinitionRoleKind `json:"kinds"`
	Routes      []string                `json:"routes"`
}

type apiDefinitionRoleKind struct {
	Kind          string   `json:"kind"`
	PermissionSet *string  `json:"permissionSet,omitempty"`
	Verbs         []string `json:"verbs,omitempty"`
}

// UnmarshalJSON to unmarshal Kinds into the correct type
func (r *APIDefinitionRole) UnmarshalJSON(data []byte) error {
	m := apiDefinitionRole{}
	err := json.Unmarshal(data, &m, jsonv1.DefaultOptionsV1())
	if err != nil {
		return err
	}
	r.Title = m.Title
	r.Description = m.Description
	r.Routes = make([]string, len(m.Routes))
	copy(r.Routes, m.Routes)
	r.Kinds = make([]APIDefinitionRoleKind, len(m.Kinds))
	for idx, k := range m.Kinds {
		if k.PermissionSet != nil {
			r.Kinds[idx] = APIDefinitionRoleKindWithPermissionSet{
				Kind:          k.Kind,
				PermissionSet: APIDefinitionRoleKindWithPermissionSetPermissionSet(*k.PermissionSet),
			}
		} else {
			verbs := make([]string, len(k.Verbs))
			copy(verbs, k.Verbs)
			r.Kinds[idx] = APIDefinitionRoleKindWithVerbs{
				Kind:  k.Kind,
				Verbs: verbs,
			}
		}
	}
	return nil
}
