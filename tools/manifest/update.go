package manifest

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	appcompat "github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/appmanifest"
	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
)

// Update writes the AppManifest files into plugin.api.json beside plugin.json. Without
// plugin.api.json it creates the file as Ensure does. In an existing file, each AppManifest
// replaces the API with the same group, or is added after the others; every other field and API,
// such as the runnables and the settings API, is kept. Role kind grants for each
// updated group are replaced; root access remains the union of requested grants.
// The result must load and match plugin.json.
// The file is rewritten only when it changes, and never partially.
func Update(pluginDir string, appManifestFiles ...string) error {
	return Options{}.Update(pluginDir, appManifestFiles...)
}

// Update checks scripts before replacing any existing manifest.
func (o Options) Update(pluginDir string, appManifestFiles ...string) error {
	ensureMu.Lock()
	defer ensureMu.Unlock()
	target := filepath.Join(pluginDir, "plugin.api.json")
	current, err := os.ReadFile(target) // #nosec G304 -- caller selects the plugin.
	if errors.Is(err, os.ErrNotExist) {
		return o.ensure(pluginDir, appManifestFiles...)
	}
	if err != nil {
		return err
	}
	legacy, err := os.ReadFile(filepath.Join(pluginDir, "plugin.json")) // #nosec G304 -- caller selects the plugin.
	if err != nil {
		return err
	}

	// Keep apiVersion and kind first while preserving the remaining envelope fields.
	var doc struct {
		APIVersion string                    `json:"apiVersion"`
		Kind       string                    `json:"kind"`
		Metadata   jsontext.Value            `json:"metadata,omitzero"`
		Spec       map[string]jsontext.Value `json:"spec"`
		Status     jsontext.Value            `json:"status,omitzero"`
	}
	if err := json.Unmarshal(current, &doc, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	spec := doc.Spec
	if spec == nil {
		return fmt.Errorf("%s: missing PluginManifest spec", target)
	}
	var apis []jsontext.Value
	if raw, ok := spec["apis"]; ok {
		if err := json.Unmarshal(raw, &apis); err != nil {
			return fmt.Errorf("%s: spec.apis: %w", target, err)
		}
	}
	roles, access, err := readPluginPolicy(spec)
	if err != nil {
		return err
	}
	for _, name := range appManifestFiles {
		raw, err := os.ReadFile(name) // #nosec G304 -- caller explicitly supplies the APIs.
		if err != nil {
			return err
		}
		group, err := apiDefinitionGroup(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		var pluginID string
		if err := json.Unmarshal(spec["id"], &pluginID); err != nil {
			return err
		}
		imported, api, err := importGroup(pluginID, group, raw, legacy)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		access = sdkmanifest.MergeAccess(access, imported.Access)
		roles, err = replaceGroupRoles(roles, imported.Roles, group)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		raw = api
		replaced := false
		for i, api := range apis {
			if g, err := apiDefinitionGroup(api); err == nil && g == group {
				apis[i], replaced = raw, true
				break
			}
		}
		if !replaced {
			apis = append(apis, raw)
		}
	}
	if len(appManifestFiles) > 0 {
		if spec["roles"], err = json.Marshal(pluginv1alpha1.RolesFromPluginRoles(roles)); err != nil {
			return err
		}
		if spec["access"], err = json.Marshal(pluginv1alpha1.AccessFromPluginAccess(access)); err != nil {
			return err
		}
	}
	if spec["apis"], err = json.Marshal(apis); err != nil {
		return err
	}
	out, err := json.Marshal(doc, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	out = append(out, '\n')
	modern, err := manifestio.Read(bytes.NewReader(out), o.scriptCheck())
	if err != nil {
		return err
	}
	if err := manifestio.ValidatePluginJSON(modern, bytes.NewReader(legacy)); err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	if bytes.Equal(out, current) {
		return nil
	}
	return replaceFile(pluginDir, target, out)
}

// readPluginPolicy rejects obsolete fields before an update can rewrite them.
func readPluginPolicy(spec map[string]jsontext.Value) (sdkmanifest.PluginRoles, sdkmanifest.PluginAccess, error) {
	var roles pluginv1alpha1.PluginManifestRoles
	var access pluginv1alpha1.PluginManifestAccess
	if raw, ok := spec["roles"]; ok {
		if err := json.Unmarshal(raw, &roles, json.RejectUnknownMembers(true)); err != nil {
			return sdkmanifest.PluginRoles{}, sdkmanifest.PluginAccess{}, fmt.Errorf("roles: %w", err)
		}
	}
	if raw, ok := spec["access"]; ok {
		if err := json.Unmarshal(raw, &access, json.RejectUnknownMembers(true)); err != nil {
			return sdkmanifest.PluginRoles{}, sdkmanifest.PluginAccess{}, fmt.Errorf("access: %w", err)
		}
	}
	return roles.ToPluginRoles(), access.ToPluginAccess(), nil
}

// apiDefinitionGroup reads the group from a native definition or legacy AppManifest.
func apiDefinitionGroup(raw []byte) (string, error) {
	var m struct {
		Group string `json:"group"`
		Kind  string `json:"kind"`
		Spec  struct {
			Group string `json:"group"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", fmt.Errorf("read API definition: %w", err)
	}
	if m.Kind == "" && m.Group != "" {
		return m.Group, nil
	}
	if m.Kind != "AppManifest" || m.Spec.Group == "" {
		return "", fmt.Errorf("expected an AppManifest with spec.group, got kind %q", m.Kind)
	}
	return m.Spec.Group, nil
}

// replaceFile writes data to target through a temporary file in dir, so that readers see the old
// file or the new one, never part of it.
func replaceFile(dir, target string, data []byte) error {
	temp, err := os.CreateTemp(dir, ".plugin-api-*.json")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	if err := temp.Chmod(0644); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), target)
}

// importBase is the plugin that one AppManifest is imported into. An app plugin's manifest
// must declare its Settings kind in the group named by its ID, which an AppManifest for
// another group does not hold, so the import starts from the settings group plugin.json
// derives. Only the imported group is taken from the result.
func importBase(pluginID, group string, pluginJSON []byte) (sdkmanifest.PluginManifest, error) {
	base := sdkmanifest.PluginManifest{ID: pluginID}
	if group == pluginID || !strings.HasSuffix(pluginID, "-app") {
		return base, nil
	}
	derived, err := manifestio.FromPluginJSON(bytes.NewReader(pluginJSON))
	if err != nil {
		return base, fmt.Errorf("plugin.json: %w", err)
	}
	base.APIs = derived.APIs
	return base, nil
}

// importGroup imports one AppManifest of group, and returns the plugin it imports into and the
// group's native JSON.
func importGroup(pluginID, group string, raw, pluginJSON []byte) (sdkmanifest.PluginManifest, jsontext.Value, error) {
	base, err := importBase(pluginID, group, pluginJSON)
	if err != nil {
		return sdkmanifest.PluginManifest{}, nil, err
	}
	imported, err := appcompat.ImportAppManifests(base, bytes.NewReader(raw))
	if err != nil {
		return sdkmanifest.PluginManifest{}, nil, err
	}
	var native bytes.Buffer
	if err := manifestio.Write(&native, imported); err != nil {
		return sdkmanifest.PluginManifest{}, nil, err
	}
	var converted struct {
		Spec struct {
			APIs []jsontext.Value `json:"apis"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(native.Bytes(), &converted); err != nil {
		return sdkmanifest.PluginManifest{}, nil, err
	}
	for _, api := range converted.Spec.APIs {
		if g, err := apiDefinitionGroup(api); err == nil && g == group {
			return imported, api, nil
		}
	}
	return sdkmanifest.PluginManifest{}, nil, fmt.Errorf("group %q was not imported", group)
}
