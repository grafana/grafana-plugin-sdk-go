// Package manifest imports plugin.json and exchanges AppManifest files with app-sdk.
package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	appcompat "github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/appmanifest"

	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck"
)

var ensureMu sync.Mutex

// Options controls script diagnostics when preparing a plugin manifest.
type Options struct {
	StrictScripts bool
	Warn          func(error)
}

func (o Options) scriptCheck() plugin.ManifestLoadOption {
	if o.StrictScripts {
		return plugin.WithStrictScripts(manifestcheck.Scripts)
	}
	return plugin.WithScriptWarnings(manifestcheck.Scripts, o.Warn)
}

// Ensure validates plugin.api.json beside plugin.json, or derives it if absent.
// AppManifest files are appended only when creating the file; existing modern
// manifests are authoritative and are never rewritten. Legacy inputs are kept.
func Ensure(pluginDir string, appManifestFiles ...string) error {
	return Options{}.Ensure(pluginDir, appManifestFiles...)
}

// Ensure prepares the manifest using the selected script policy.
func (o Options) Ensure(pluginDir string, appManifestFiles ...string) error {
	ensureMu.Lock()
	defer ensureMu.Unlock()
	return o.ensure(pluginDir, appManifestFiles...)
}

// ensure is Ensure, with ensureMu held.
func (o Options) ensure(pluginDir string, appManifestFiles ...string) error {
	legacy, err := os.ReadFile(filepath.Join(pluginDir, "plugin.json")) // #nosec G304 -- caller selects the plugin.
	if err != nil {
		return err
	}
	target := filepath.Join(pluginDir, "plugin.api.json")
	validate := func() error {
		modern, err := plugin.LoadPluginManifest(target, o.scriptCheck())
		if err != nil {
			return err
		}
		if err := plugin.ValidatePluginJSON(modern, bytes.NewReader(legacy)); err != nil {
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
	for _, name := range appManifestFiles {
		raw, err := os.ReadFile(name) // #nosec G304 -- caller explicitly supplies legacy APIs.
		if err != nil {
			return err
		}
		derived, err = appcompat.ImportAppManifests(derived, bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	var output bytes.Buffer
	if err := plugin.WritePluginManifest(derived, &output); err != nil {
		return err
	}
	raw := output.Bytes()
	modern, err := plugin.ReadPluginManifest(bytes.NewReader(raw), o.scriptCheck())
	if err != nil {
		return err
	}
	if err := plugin.ValidatePluginJSON(modern, bytes.NewReader(legacy)); err != nil {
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
	if _, err := temp.Write(raw); err != nil {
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
