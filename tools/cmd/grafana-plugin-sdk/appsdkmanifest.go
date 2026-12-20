package main

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	appcompat "github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/appmanifest"
	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

// appSDKManifestFile is the AppManifest that Grafana reads from the plugin's files until it reads
// plugin.api.json. Remove writeAppSDKManifest once Grafana loads the APIs from plugin.api.json.
const appSDKManifestFile = "app-sdk-manifest.json"

// writeAppSDKManifest writes the AppManifest in pluginManifest, the generated plugin.api.json, to
// app-sdk-manifest.json in pluginDir, where Grafana reads it. The file holds one AppManifest, so it
// writes only for a plugin with one API, and only notes it for a plugin with several. An existing
// file for another API group is an error, not overwritten.
func writeAppSDKManifest(pluginDir string, pluginManifest []byte) error {
	manifest, err := plugin.ReadPluginManifest(bytes.NewReader(pluginManifest))
	if err != nil {
		return fmt.Errorf("reading the generated plugin.api.json: %w", err)
	}
	exported, err := appcompat.ExportAppManifests(manifest)
	if err != nil {
		return err
	}
	// Grafana reads an app's settings from plugin.json: the AppManifest is for the other API.
	// The documents follow the order of the APIs.
	var documents []jsontext.Value
	for i, doc := range exported {
		if api := manifest.APIs[i]; api.Group != manifest.ID || !onlySettings(api) {
			documents = append(documents, doc)
		}
	}

	target := filepath.Join(pluginDir, appSDKManifestFile)
	switch len(documents) {
	case 0:
		return nil
	case 1:
	default:
		fmt.Printf(" * Not writing %s: it holds one AppManifest, and the plugin has %d APIs\n", target, len(documents))
		return nil
	}
	data := documents[0]
	if err := data.Indent(jsontext.WithIndentPrefix(""), jsontext.WithIndent("  ")); err != nil {
		return err
	}
	data = append(data, '\n')

	current, err := os.ReadFile(target) // #nosec G304 -- inside the plugin directory the caller names.
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	case bytes.Equal(current, data):
		return nil
	default:
		group, currentGroup := appManifestGroup(data), appManifestGroup(current)
		if group == "" || group != currentGroup {
			return fmt.Errorf("%s holds the AppManifest of group %q, not %q: move it, or remove it to write the generated one", target, currentGroup, group)
		}
	}
	return writeFile(target, data)
}

// appManifestGroup returns spec.group of an AppManifest document, or "" if it has none.
func appManifestGroup(raw []byte) string {
	var m struct {
		Kind string `json:"kind"`
		Spec struct {
			Group string `json:"group"`
		} `json:"spec"`
	}
	if json.Unmarshal(raw, &m) != nil || m.Kind != "AppManifest" {
		return ""
	}
	return m.Spec.Group
}

// onlySettings reports whether every kind of the group is the app's Settings kind.
func onlySettings(api sdkapp.GroupDefinition) bool {
	for _, v := range api.Versions {
		for _, k := range v.Kinds {
			if k.Kind != sdkapp.SettingsKind || k.Resource != "app" {
				return false
			}
		}
	}
	return true
}
