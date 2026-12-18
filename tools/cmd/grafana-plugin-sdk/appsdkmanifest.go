package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// appSDKManifestFile is the AppManifest that Grafana reads from the plugin's files until it reads
// plugin.api.json. Remove writeAppSDKManifest once Grafana reads the APIs from plugin.api.json.
const appSDKManifestFile = "app-sdk-manifest.json"

// writeAppSDKManifest copies the AppManifest this run generated to app-sdk-manifest.json in
// pluginDir, where Grafana reads it. It does nothing when the kinds config already writes that file,
// and only notes it when the run generated more than one AppManifest, since the file holds one.
// An existing file for another API group is an error, not overwritten.
func writeAppSDKManifest(pluginDir string, apis []string) error {
	target := filepath.Join(pluginDir, appSDKManifestFile)
	var sources []string
	for _, api := range apis {
		if filepath.Clean(api) == filepath.Clean(target) {
			return nil
		}
		sources = append(sources, api)
	}
	switch len(sources) {
	case 0:
		return nil
	case 1:
	default:
		fmt.Printf(" * Not writing %s: it holds one AppManifest, and this run generated %d\n", target, len(sources))
		return nil
	}
	data, err := os.ReadFile(sources[0])
	if err != nil {
		return err
	}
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
			return fmt.Errorf("%s holds the AppManifest of group %q, not %q from %s: move it, or set definitions.path and manifestFileName to write it", target, currentGroup, group, sources[0])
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
