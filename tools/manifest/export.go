package manifest

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	appcompat "github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/appmanifest"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"k8s.io/kube-openapi/pkg/spec3"
)

const appSDKManifestFile = "app-sdk-manifest.json"

// ExportAppManifest writes one API from plugin.api.json for hosts that require an AppManifest.
func (o Options) ExportAppManifest(pluginDir string) error {
	manifest, err := manifestio.Load(filepath.Join(pluginDir, "plugin.api.json"), o.scriptCheck())
	if err != nil {
		return fmt.Errorf("reading plugin.api.json: %w", err)
	}
	exported, err := appcompat.ExportAppManifests(manifest)
	if err != nil {
		return err
	}
	// Grafana reads an app's settings from plugin.json: the AppManifest is for the other API.
	// The documents follow the order of the APIs.
	var documents []jsontext.Value
	for i, doc := range exported {
		if api := manifest.APIs[i]; !onlySettings(manifest.ID, api) {
			documents = append(documents, doc)
		}
	}

	target := filepath.Join(pluginDir, appSDKManifestFile)
	if len(documents) != 1 {
		return fmt.Errorf("export requires one API besides app settings, found %d", len(documents))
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
	return os.WriteFile(target, data, 0600) // #nosec G703 -- caller selects the plugin directory.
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

// onlySettings skips the app settings and legacy routes Grafana derives from plugin.json.
func onlySettings(pluginID string, api sdkmanifest.GroupDefinition) bool {
	if api.Group != pluginID || !strings.HasSuffix(pluginID, "-app") {
		return false
	}
	found := false
	for _, version := range api.Versions {
		for _, name := range api.KindNamesForVersion(version.Name) {
			kind := api.Kinds[name]
			if name != sdkmanifest.SettingsKind || kind.Resource != "app" || kind.ClusterScoped != nil || len(kind.Versions[version.Name].Routes) != 0 {
				return false
			}
			found = true
		}
		const root = "/namespaces/{namespace}/app/{name}/"
		for path, props := range version.OpenAPI.Paths {
			relative, ok := strings.CutPrefix(path, root)
			if !ok || !defaultSettingsRoute(relative, routes.Operations(&props)) {
				return false
			}
		}
	}
	return found
}

// extensionAnyMethod is routes.ExtensionAnyMethod, which the runtime version tools/go.mod
// requires does not declare yet.
const extensionAnyMethod = "x-grafana-any-method"

// A backend gets its resource routes from plugin.json: a GET operation that answers every
// method, or, from earlier versions, seven operations. Keep custom overrides.
func defaultSettingsRoute(path string, ops map[string]*spec3.Operation) bool {
	switch {
	case path == "resources", path == "resources/{path:*}":
		if get := ops[http.MethodGet]; len(ops) == 1 && get != nil {
			if anyMethod, _ := get.Extensions[extensionAnyMethod].(bool); !anyMethod {
				return false
			}
		} else if len(ops) != 7 {
			return false
		}
		for _, op := range ops {
			if !strings.HasPrefix(op.OperationId, "resources") {
				return false
			}
		}
	case strings.HasPrefix(path, "proxy/"):
		for _, op := range ops {
			if _, ok := op.Extensions[routes.ExtensionProxy]; !ok {
				return false
			}
		}
	default:
		return false
	}
	return true
}
