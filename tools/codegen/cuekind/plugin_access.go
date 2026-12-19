package cuekind

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"cuelang.org/go/cue"
	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

func resolvePluginAccess(document cue.Value) (jsontext.Value, error) {
	var access app.PluginAccess
	source := document.LookupPath(cue.MakePath(cue.Str("access")))
	if source.Exists() {
		raw, err := source.MarshalJSON()
		if err != nil {
			return nil, fmt.Errorf("access: %w", err)
		}
		if err := json.Unmarshal(raw, &access, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("access: %w", err)
		}
	}
	if err := access.Validate(); err != nil {
		return nil, fmt.Errorf("access: %w", err)
	}
	return json.Marshal(access, json.Deterministic(true))
}
