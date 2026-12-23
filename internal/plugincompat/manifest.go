// Package plugincompat translates app and data source settings, permissions and routes from plugin.json.
package plugincompat

import (
	"fmt"
	"io"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginjson"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// DeriveManifestFromPluginJSON imports an app or data source plugin with all its routes.
func DeriveManifestFromPluginJSON(r io.Reader) (sdkmanifest.PluginManifest, error) {
	legacy, err := pluginjson.Read(r)
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	return manifestFromPluginJSON(legacy)
}

// DeriveSettingsFromPluginJSON returns the settings group for an installed app.
// Older app IDs need not end in -app. The host can supply version-relative
// resource and proxy paths from a legacy schema or app manifest. Each set of
// supplied paths replaces the corresponding plugin.json defaults.
func DeriveSettingsFromPluginJSON(r io.Reader, paths map[string]spec3.PathProps) (sdkmanifest.GroupDefinition, error) {
	legacy, err := pluginjson.Read(r)
	if err != nil {
		return sdkmanifest.GroupDefinition{}, err
	}
	if problems := validation.IsDNS1123Label(legacy.ID); len(problems) != 0 {
		return sdkmanifest.GroupDefinition{}, fmt.Errorf("invalid settings group %q: %s", legacy.ID, strings.Join(problems, "; "))
	}
	for path := range paths {
		relative, ok := strings.CutPrefix(path, legacySettingsRoot+"/")
		if !ok {
			return sdkmanifest.GroupDefinition{}, fmt.Errorf("unsupported settings path %q", path)
		}
		subresource, _, _ := strings.Cut(relative, "/")
		switch subresource {
		case "resources":
			legacy.Backend = false
		case "proxy":
			legacy.Routes = nil
		default:
			return sdkmanifest.GroupDefinition{}, fmt.Errorf("unsupported settings path %q", path)
		}
	}
	return settingsFromPluginJSON(legacy, paths)
}

func settingsFromPluginJSON(legacy *pluginjson.Plugin, paths map[string]spec3.PathProps) (sdkmanifest.GroupDefinition, error) {
	if legacy.Type != "app" {
		return sdkmanifest.GroupDefinition{}, fmt.Errorf("plugin.json settings conversion supports only app plugins, got %q", legacy.Type)
	}
	schema, err := sdkmanifest.RawSchemaFromMap(map[string]any{
		"Settings": map[string]any{
			"type": "object", "required": []string{"spec"},
			"properties": map[string]any{"spec": map[string]any{"$ref": "#/components/schemas/spec"}},
		},
		"spec": map[string]any{"type": "object", "additionalProperties": true},
	}, "Settings")
	if err != nil {
		return sdkmanifest.GroupDefinition{}, err
	}
	version := sdkmanifest.VersionDefinition{Name: "v0alpha1", Served: true}
	defs := settingsDefinitions()
	defs["Settings"].Versions[version.Name] = sdkmanifest.VersionedKindDefinition{
		Schema:       schema,
		Health:       &sdkmanifest.Health{},
		SecureValues: []sdkmanifest.SecureValue{{Key: "*"}},
	}

	version.OpenAPI.Paths, err = legacyRoutes(legacy, appObject, paths)
	if err != nil {
		return sdkmanifest.GroupDefinition{}, err
	}
	return sdkmanifest.GroupDefinition{
		Group: legacy.ID, Kinds: defs, PreferredVersion: version.Name, Versions: []sdkmanifest.VersionDefinition{version},
	}, nil
}

// dataSourceFromPluginJSON returns a data source's group: its DataSource kind at v0alpha1, with
// an open jsonData, any secure values, the query and health endpoints, and the routes of
// plugin.json on the kind.
func dataSourceFromPluginJSON(legacy *pluginjson.Plugin) (sdkmanifest.GroupDefinition, error) {
	schema, err := sdkmanifest.RawSchemaFromMap(map[string]any{
		"DataSourceJsonData": map[string]any{"type": "object", "additionalProperties": true},
	}, "DataSource")
	if err != nil {
		return sdkmanifest.GroupDefinition{}, err
	}
	paths, err := legacyRoutes(legacy, dataSourceObject, nil)
	if err != nil {
		return sdkmanifest.GroupDefinition{}, err
	}
	version := sdkmanifest.VersionDefinition{Name: "v0alpha1", Served: true}
	defs := dataSourceDefinitions()
	defs["DataSource"].Versions[version.Name] = sdkmanifest.VersionedKindDefinition{
		Schema:       schema,
		Health:       &sdkmanifest.Health{},
		Query:        &sdkmanifest.Query{},
		SecureValues: []sdkmanifest.SecureValue{{Key: "*"}},
		Routes:       dataSourceObject.relative(paths),
	}
	return sdkmanifest.GroupDefinition{
		Group: dataSourceObject.group(legacy.ID), Kinds: defs, PreferredVersion: version.Name, Versions: []sdkmanifest.VersionDefinition{version},
	}, nil
}

func manifestFromPluginJSON(legacy *pluginjson.Plugin) (sdkmanifest.PluginManifest, error) {
	object, err := objectFor(legacy.Type)
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	var group sdkmanifest.GroupDefinition
	if object.kind == dataSourceObject.kind {
		group, err = dataSourceFromPluginJSON(legacy)
	} else {
		group, err = settingsFromPluginJSON(legacy, nil)
	}
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	manifest := sdkmanifest.PluginManifest{
		ID: legacy.ID, Title: legacy.Name, Description: legacy.Info.Description, Version: legacy.Info.Version, Server: legacy.Backend,
		APIs: []sdkmanifest.GroupDefinition{group},
	}

	if legacy.IAM != nil {
		for _, permission := range legacy.IAM.Permissions {
			manifest.Access.Permissions = append(manifest.Access.Permissions, sdkmanifest.Permission{Action: permission.Action, Scope: permission.Scope})
		}
	}
	if err := manifest.Validate(); err != nil {
		return sdkmanifest.PluginManifest{}, fmt.Errorf("plugin.json: %w", err)
	}
	return manifest, nil
}

func dataSourceDefinitions() map[string]sdkmanifest.KindDefinition {
	return map[string]sdkmanifest.KindDefinition{"DataSource": {Resource: "datasources", Versions: map[string]sdkmanifest.VersionedKindDefinition{"v0alpha1": {}}}}
}

func settingsDefinitions() map[string]sdkmanifest.KindDefinition {
	return map[string]sdkmanifest.KindDefinition{"Settings": {Capabilities: sdkmanifest.KindCapabilities{Search: &sdkmanifest.Search{Endpoint: new(false), Trash: new(false)}}, Versions: map[string]sdkmanifest.VersionedKindDefinition{"v0alpha1": {}}, Resource: "app", FolderScoped: new(false), FixedNames: []string{"instance"}}}
}
