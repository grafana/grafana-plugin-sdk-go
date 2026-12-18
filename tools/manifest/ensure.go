// Package manifest prepares the plugin API manifest for builds.
package manifest

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	appv1alpha2 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/appmanifest/v1alpha2"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

var ensureMu sync.Mutex

// Ensure validates plugin.api.json beside plugin.json, or derives it if absent.
// AppManifest files are appended only when creating the file; existing modern
// manifests are authoritative and are never rewritten. Legacy inputs are kept.
func Ensure(pluginDir string, appManifestFiles ...string) error {
	ensureMu.Lock()
	defer ensureMu.Unlock()
	return ensure(pluginDir, appManifestFiles...)
}

// ensure is Ensure, with ensureMu held.
func ensure(pluginDir string, appManifestFiles ...string) error {
	legacy, err := os.ReadFile(filepath.Join(pluginDir, "plugin.json")) // #nosec G304 -- caller selects the plugin.
	if err != nil {
		return err
	}
	target := filepath.Join(pluginDir, "plugin.api.json")
	validate := func() error {
		modern, err := plugin.LoadManifest(target)
		if err != nil {
			return err
		}
		if err := modern.ValidatePluginJSON(bytes.NewReader(legacy)); err != nil {
			return fmt.Errorf("%s: %w", target, err)
		}
		return nil
	}
	if _, err := os.Lstat(target); err == nil {
		return validate()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	derived, err := plugin.DeriveManifestFromPluginJSON(bytes.NewReader(legacy))
	if err != nil {
		return err
	}
	apis := make([]jsontext.Value, 0, len(derived.APIs)+len(appManifestFiles))
	for _, api := range derived.APIs {
		spec, err := appv1alpha2.SpecFromManifestData(api)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(map[string]any{"apiVersion": "apps.grafana.app/v1alpha2", "kind": "AppManifest", "spec": spec})
		if err != nil {
			return err
		}
		apis = append(apis, raw)
	}
	for _, name := range appManifestFiles {
		raw, err := os.ReadFile(name) // #nosec G304 -- caller explicitly supplies additional APIs.
		if err != nil {
			return err
		}
		apis = append(apis, raw)
	}
	permissions := make([]map[string]string, 0, len(derived.Permissions))
	for _, p := range derived.Permissions {
		permissions = append(permissions, map[string]string{"action": p.Action, "scope": p.Scope})
	}
	raw, err := json.Marshal(map[string]any{
		"apiVersion": "plugins.grafana.app/v1alpha1", "kind": "PluginManifest",
		"spec": map[string]any{"id": derived.ID, "name": derived.Name, "version": derived.Version, "server": derived.Server, "apis": apis, "permissions": permissions},
	}, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	modern, err := plugin.ReadManifest(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	if err := modern.ValidatePluginJSON(bytes.NewReader(legacy)); err != nil {
		return err
	}
	// Publish a complete file without ever replacing an existing manifest, even
	// when separate build processes race to create it.
	temp, err := os.CreateTemp(pluginDir, ".plugin-api-*.json")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	if err := temp.Chmod(0644); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(append(raw, '\n')); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Link(temp.Name(), target); err != nil {
		if errors.Is(err, os.ErrExist) {
			return validate()
		}
		return err
	}
	return nil
}
