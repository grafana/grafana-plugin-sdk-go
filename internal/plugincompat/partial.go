package plugincompat

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginjson"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

// DerivePartial imports valid routes and reports each rejected declaration.
func DerivePartial(reader io.Reader, report func(string, routes.Problem)) (sdkmanifest.PluginManifest, error) {
	var document map[string]jsontext.Value
	if err := json.UnmarshalRead(reader, &document); err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	var declarations []jsontext.Value
	if raw, ok := document["routes"]; ok {
		if err := json.Unmarshal(raw, &declarations); err != nil {
			return sdkmanifest.PluginManifest{}, fmt.Errorf("plugin.json routes: %w", err)
		}
	}
	delete(document, "routes")
	raw, err := json.Marshal(document)
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	legacy, err := pluginjson.Read(bytes.NewReader(raw))
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	result, err := manifestFromPluginJSON(legacy)
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	for i, raw := range declarations {
		var route *pluginjson.Route
		err := json.Unmarshal(raw, &route)
		if err == nil && route == nil {
			err = errors.New("route must be an object")
		}
		path := fmt.Sprintf("routes[%d]", i)
		if route != nil {
			path += " (" + strings.TrimSpace(route.Path) + ")"
		}
		if err == nil {
			candidate := *legacy
			candidate.Routes = append(slices.Clone(legacy.Routes), route)
			var next sdkmanifest.PluginManifest
			next, err = manifestFromPluginJSON(&candidate)
			if err == nil {
				legacy, result = &candidate, next
			}
		}
		if err != nil {
			problem := routes.Problem{Version: "v0alpha1", Path: path, Reason: err.Error()}
			report(result.APIs[0].Group, problem)
		}
	}
	return result, nil
}
