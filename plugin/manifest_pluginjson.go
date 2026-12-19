package plugin

import (
	"fmt"
	"io"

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

func manifestFromPluginJSON(legacy *pluginjson.Plugin) (sdkapp.PluginManifest, error) {
	if legacy.Type != "app" {
		return sdkapp.PluginManifest{}, fmt.Errorf("plugin.json conversion supports only app plugins, got %q", legacy.Type)
	}
	schema, err := sdkapp.VersionSchemaFromMap(map[string]any{
		"Settings": map[string]any{
			"type": "object", "required": []string{"spec"},
			"properties": map[string]any{"spec": map[string]any{"$ref": "#/components/schemas/spec"}},
		},
		"spec": map[string]any{"type": "object", "additionalProperties": true},
	}, "Settings")
	if err != nil {
		return sdkapp.PluginManifest{}, err
	}
	version := sdkapp.ManifestVersion{
		Name: "v0alpha1", Served: true,
		Kinds: []sdkapp.ManifestVersionKind{{
			Kind: "Settings", Plural: "Settings", Resource: "app", Scope: "Namespaced",
			Schema: schema, FolderScoped: new(false), FixedNames: []string{"instance"},
			Search:       &sdkapp.ManifestVersionKindSearch{Endpoint: new(false), Trash: new(false)},
			Health:       &sdkapp.ManifestVersionKindHealth{Endpoint: new(true)},
			SecureValues: []sdkapp.ManifestVersionKindSecureValue{{Key: "*"}},
		}},
	}

	version.OpenAPI.Paths, err = legacyAppRoutes(legacy)
	if err != nil {
		return sdkapp.PluginManifest{}, err
	}

	manifest := sdkapp.PluginManifest{
		ID: legacy.ID, Title: legacy.Name, Description: legacy.Info.Description, Version: legacy.Info.Version, Server: legacy.Backend,
		APIs: []sdkapp.GroupDefinition{{
			Group:            legacy.ID,
			PreferredVersion: version.Name, Versions: []sdkapp.ManifestVersion{version},
		}},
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
