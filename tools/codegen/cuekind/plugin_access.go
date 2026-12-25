package cuekind

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"cuelang.org/go/cue"
	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1"
)

func resolvePluginAccess(document cue.Value) (jsontext.Value, error) {
	var wire pluginv1alpha1.PluginManifestAccess
	source := document.LookupPath(cue.MakePath(cue.Str("access")))
	if source.Exists() {
		raw, err := source.MarshalJSON()
		if err != nil {
			return nil, fmt.Errorf("access: %w", err)
		}
		if err := json.Unmarshal(raw, &wire, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("access: %w", err)
		}
		// An empty resource covers the whole group, so it has to be written, not forgotten.
		type grant struct {
			Resource *string `json:"resource"`
		}
		var declared struct {
			Kinds     []grant `json:"kinds"`
			Delegated []grant `json:"delegated"`
		}
		if err := json.Unmarshal(raw, &declared); err != nil {
			return nil, fmt.Errorf("access: %w", err)
		}
		missing := func(g grant) bool { return g.Resource == nil }
		for _, list := range []struct {
			name   string
			grants []grant
		}{{"kinds", declared.Kinds}, {"delegated", declared.Delegated}} {
			if i := slices.IndexFunc(list.grants, missing); i >= 0 {
				return nil, fmt.Errorf(`access: %s[%d] requires resource; use "" for every resource of the group`, list.name, i)
			}
		}
	}
	access := wire.ToPluginAccess()
	if err := access.Validate(); err != nil {
		return nil, fmt.Errorf("access: %w", err)
	}
	return json.Marshal(pluginv1alpha1.AccessFromPluginAccess(access), json.Deterministic(true))
}
