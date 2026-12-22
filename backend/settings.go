package backend

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// SettingsJSONData returns the plugin's own settings in a settings object, as JSON: the spec of
// an app's Settings, whose fields are the app's settings, or the spec.jsonData of a DataSource.
// It is what plugin SDK v0 called JSONData. It returns nil if the object has none, or if its JSON
// does not parse.
//
// It exists for code ported from plugin SDK v0, where migrate replaces each read of JSONData with
// it. Code written for v3 decodes GetRaw() into the type generated for the plugin's settings kind,
// which declares the settings and reports a decoding error.
func SettingsJSONData(obj *pluginproto.ResourceObject) []byte {
	raw := obj.GetRaw()
	if len(raw) == 0 {
		return nil
	}
	var value jsontext.Value
	if obj.GetResource() == "app" {
		var o struct {
			Spec jsontext.Value `json:"spec"`
		}
		if json.Unmarshal(raw, &o) != nil {
			return nil
		}
		value = o.Spec
	} else {
		var o struct {
			Spec struct {
				JSONData jsontext.Value `json:"jsonData"`
			} `json:"spec"`
		}
		if json.Unmarshal(raw, &o) != nil {
			return nil
		}
		value = o.Spec.JSONData
	}
	if len(value) == 0 || value.Kind() == 'n' {
		return nil
	}
	return value
}
