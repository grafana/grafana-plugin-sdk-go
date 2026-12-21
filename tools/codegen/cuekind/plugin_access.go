package cuekind

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"cuelang.org/go/cue"
	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/pluginmanifest/v1alpha1"
)

func resolvePluginAccess(document cue.Value) (jsontext.Value, error) {
	var wire pluginv1alpha1.Access
	source := document.LookupPath(cue.MakePath(cue.Str("access")))
	if source.Exists() {
		raw, err := source.MarshalJSON()
		if err != nil {
			return nil, fmt.Errorf("access: %w", err)
		}
		if err := json.Unmarshal(raw, &wire, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("access: %w", err)
		}
	}
	access := wire.ToPluginAccess()
	if err := access.Validate(); err != nil {
		return nil, fmt.Errorf("access: %w", err)
	}
	return json.Marshal(pluginv1alpha1.AccessFromPluginAccess(access), json.Deterministic(true))
}
