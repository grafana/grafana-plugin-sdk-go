package plugin

import (
	"fmt"
	"io"

	sdkapi "github.com/grafana/grafana-plugin-sdk-go/v3/api"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginjson"
)

// DeriveManifestFromPluginJSON is a temporary migration helper for app plugins that
// do not yet ship plugin.api.json. Callers must use ReadPluginManifest whenever that
// document is available; readers provide no filesystem context to check for it.
// Do not use this helper as a fallback for an invalid plugin.api.json.
// Its API uses the plugin ID as its group and declares app/Settings at v0alpha1.
// Additional APIs can be appended to sdkapi.PluginManifest.APIs by the caller.
// WithPartialRoutes skips invalid legacy declarations and reports their original indexes.
func DeriveManifestFromPluginJSON(r io.Reader, options ...ManifestLoadOption) (sdkapi.PluginManifest, error) {
	opts, err := manifestOptions(options)
	if err != nil {
		return sdkapi.PluginManifest{}, err
	}
	if opts.partial {
		return derivePartialPluginJSON(r, opts)
	}
	legacy, err := pluginjson.Read(r)
	if err != nil {
		return sdkapi.PluginManifest{}, err
	}
	return manifestFromPluginJSON(legacy)
}

func manifestFromPluginJSON(legacy *pluginjson.Plugin) (sdkapi.PluginManifest, error) {
	if legacy.Type != "app" {
		return sdkapi.PluginManifest{}, fmt.Errorf("plugin.json conversion supports only app plugins, got %q", legacy.Type)
	}
	schema, err := sdkapi.VersionSchemaFromMap(map[string]any{
		"Settings": map[string]any{
			"type": "object", "required": []string{"spec"},
			"properties": map[string]any{"spec": map[string]any{"$ref": "#/components/schemas/spec"}},
		},
		"spec": map[string]any{"type": "object", "additionalProperties": true},
	}, "Settings")
	if err != nil {
		return sdkapi.PluginManifest{}, err
	}
	version := sdkapi.ManifestVersion{
		Name: "v0alpha1", Served: true,
		Kinds: []sdkapi.ManifestVersionKind{{
			Kind: "Settings", Plural: "Settings", Resource: "app", Scope: "Namespaced",
			Schema: schema, FolderScoped: new(false), FixedNames: []string{"instance"},
			Search:       &sdkapi.ManifestVersionKindSearch{Endpoint: new(false), Trash: new(false)},
			Health:       &sdkapi.ManifestVersionKindHealth{Endpoint: new(true)},
			SecureValues: []sdkapi.ManifestVersionKindSecureValue{{Key: "*"}},
		}},
	}

	version.OpenAPI.Paths, err = legacyAppRoutes(legacy)
	if err != nil {
		return sdkapi.PluginManifest{}, err
	}

	manifest := sdkapi.PluginManifest{
		ID: legacy.ID, Name: legacy.Name, Version: legacy.Info.Version, Server: legacy.Backend,
		APIs: []sdkapi.GroupDefinition{{
			AppName: legacy.ID, AppDisplayName: legacy.Name, Group: legacy.ID,
			PreferredVersion: version.Name, Versions: []sdkapi.ManifestVersion{version},
		}},
	}

	if legacy.IAM != nil {
		for _, permission := range legacy.IAM.Permissions {
			manifest.Permissions = append(manifest.Permissions, sdkapi.Permission{Action: permission.Action, Scope: permission.Scope})
		}
	}
	if err := manifest.Validate(); err != nil {
		return sdkapi.PluginManifest{}, fmt.Errorf("plugin.json: %w", err)
	}
	return manifest, nil
}
