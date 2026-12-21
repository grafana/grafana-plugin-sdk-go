package plugin

import (
	"fmt"
	"io"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/kube-openapi/pkg/spec3"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginjson"
)

// DeriveManifestFromPluginJSON is a temporary migration helper for app plugins that
// do not yet ship plugin.api.json. Callers must use ReadPluginManifest whenever that
// document is available; readers provide no filesystem context to check for it.
// Do not use this helper as a fallback for an invalid plugin.api.json.
// Its API uses the plugin ID as its group and declares app/Settings at v0alpha1.
// Additional APIs can be appended to sdkapp.PluginManifest.APIs by the caller.
// WithPartialRoutes skips invalid legacy declarations and reports their original indexes.
func DeriveManifestFromPluginJSON(r io.Reader, options ...ManifestLoadOption) (sdkapp.PluginManifest, error) {
	opts, err := manifestOptions(options)
	if err != nil {
		return sdkapp.PluginManifest{}, err
	}
	if opts.partial {
		return derivePartialPluginJSON(r, opts)
	}
	legacy, err := pluginjson.Read(r)
	if err != nil {
		return sdkapp.PluginManifest{}, err
	}
	return manifestFromPluginJSON(legacy)
}

// DeriveSettingsFromPluginJSON returns the settings group for an installed app.
// Older app IDs need not end in -app. The host can supply version-relative
// resource and proxy paths from a legacy schema or app manifest. Each set of
// supplied paths replaces the corresponding plugin.json defaults.
func DeriveSettingsFromPluginJSON(r io.Reader, paths map[string]spec3.PathProps) (sdkapp.GroupDefinition, error) {
	legacy, err := pluginjson.Read(r)
	if err != nil {
		return sdkapp.GroupDefinition{}, err
	}
	if problems := validation.IsDNS1123Label(legacy.ID); len(problems) != 0 {
		return sdkapp.GroupDefinition{}, fmt.Errorf("invalid settings group %q: %s", legacy.ID, strings.Join(problems, "; "))
	}
	for path := range paths {
		relative, ok := strings.CutPrefix(path, legacySettingsRoot+"/")
		if !ok {
			return sdkapp.GroupDefinition{}, fmt.Errorf("unsupported settings path %q", path)
		}
		subresource, _, _ := strings.Cut(relative, "/")
		switch subresource {
		case "resources":
			legacy.Backend = false
		case "proxy":
			legacy.Routes = nil
		default:
			return sdkapp.GroupDefinition{}, fmt.Errorf("unsupported settings path %q", path)
		}
	}
	return settingsFromPluginJSON(legacy, paths)
}

func settingsFromPluginJSON(legacy *pluginjson.Plugin, paths map[string]spec3.PathProps) (sdkapp.GroupDefinition, error) {
	if legacy.Type != "app" {
		return sdkapp.GroupDefinition{}, fmt.Errorf("plugin.json conversion supports only app plugins, got %q", legacy.Type)
	}
	schema, err := sdkapp.VersionSchemaFromMap(map[string]any{
		"Settings": map[string]any{
			"type": "object", "required": []string{"spec"},
			"properties": map[string]any{"spec": map[string]any{"$ref": "#/components/schemas/spec"}},
		},
		"spec": map[string]any{"type": "object", "additionalProperties": true},
	}, "Settings")
	if err != nil {
		return sdkapp.GroupDefinition{}, err
	}
	version := sdkapp.VersionDefinition{Name: "v0alpha1", Served: true}
	defs := settingsDefinitions()
	defs["Settings"].Versions[version.Name] = sdkapp.VersionedKindDefinition{
		Schema:       schema,
		Health:       &sdkapp.ManifestVersionKindHealth{Endpoint: new(true)},
		SecureValues: []sdkapp.ManifestVersionKindSecureValue{{Key: "*"}},
	}

	version.OpenAPI.Paths, err = legacyAppRoutes(legacy, paths)
	if err != nil {
		return sdkapp.GroupDefinition{}, err
	}
	return sdkapp.GroupDefinition{
		Group: legacy.ID, Kinds: defs, PreferredVersion: version.Name, Versions: []sdkapp.VersionDefinition{version},
	}, nil
}

func manifestFromPluginJSON(legacy *pluginjson.Plugin) (sdkapp.PluginManifest, error) {
	group, err := settingsFromPluginJSON(legacy, nil)
	if err != nil {
		return sdkapp.PluginManifest{}, err
	}
	manifest := sdkapp.PluginManifest{
		ID: legacy.ID, Title: legacy.Name, Description: legacy.Info.Description, Version: legacy.Info.Version, Server: legacy.Backend,
		APIs: []sdkapp.GroupDefinition{group},
	}

	if legacy.IAM != nil {
		for _, permission := range legacy.IAM.Permissions {
			manifest.Access.Permissions = append(manifest.Access.Permissions, sdkapp.Permission{Action: permission.Action, Scope: permission.Scope})
		}
	}
	if err := manifest.Validate(); err != nil {
		return sdkapp.PluginManifest{}, fmt.Errorf("plugin.json: %w", err)
	}
	return manifest, nil
}

func settingsDefinitions() map[string]sdkapp.KindDefinition {
	return map[string]sdkapp.KindDefinition{"Settings": {Capabilities: sdkapp.KindCapabilities{Search: &sdkapp.ManifestVersionKindSearch{Endpoint: new(false), Trash: new(false)}}, Versions: map[string]sdkapp.VersionedKindDefinition{"v0alpha1": {}}, Plural: "Settings", Resource: "app", FolderScoped: new(false), FixedNames: []string{"instance"}}}
}
