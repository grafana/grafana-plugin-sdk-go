package testapp

import (
	"encoding/json/v2"
	"errors"
	"fmt"

	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
)

// Settings is the app's settings: the jsonData of the settings object that Grafana sends as the
// resource of each health check and query,
// {"apiVersion", "kind", "metadata", "spec": {"jsonData": …}}. Every field is optional.
type Settings struct {
	// Amplitude scales the wave that queries answer with. The default is 1. It must be above 0.
	Amplitude float64 `json:"amplitude,omitzero"`
	// Unit is the unit of the value field, such as "celsius".
	Unit string `json:"unit,omitempty"`
}

// readSettings reads the settings from a request's resource, the settings object. A request
// without one gets the defaults.
func readSettings(obj *pluginv3.ResourceObject) (Settings, error) {
	var o struct {
		Spec struct {
			JSONData Settings `json:"jsonData"`
		} `json:"spec"`
	}
	o.Spec.JSONData.Amplitude = 1
	if raw := obj.GetRaw(); len(raw) > 0 {
		if err := json.Unmarshal(raw, &o); err != nil {
			return Settings{}, fmt.Errorf("settings: %w", err)
		}
	}
	if o.Spec.JSONData.Amplitude <= 0 {
		return Settings{}, errors.New("settings: amplitude must be above 0")
	}
	return o.Spec.JSONData, nil
}
