package plugin

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"io"
	"slices"

	appv1alpha2 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/appmanifest/v1alpha2"
	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/plugins/pluginmanifest/v1alpha1"
)

// ImportAppManifests appends legacy AppManifest documents to a copy of m.
// The caller supplies plugin properties: an AppManifest cannot describe them.
// This is a temporary migration helper. Native APIs belong in plugin.api.json.
// A failure returns no manifest; m and its API definitions are never modified.
func (m Manifest) ImportAppManifests(readers ...io.Reader) (Manifest, error) {
	m.APIs = slices.Clone(m.APIs)
	for i := range m.APIs {
		m.APIs[i] = m.APIs[i].DeepCopy()
	}
	m.Runnables = slices.Clone(m.Runnables)
	m.Permissions = slices.Clone(m.Permissions)
	for i, reader := range readers {
		var document pluginv1alpha1.PluginManifestAPI
		if err := json.UnmarshalRead(reader, &document, manifestJSONNumbers, json.RejectUnknownMembers(true)); err != nil {
			return Manifest{}, fmt.Errorf("AppManifest[%d]: %w", i, err)
		}
		api, err := readAppManifest(document, manifestLoadOptions{})
		if err != nil {
			return Manifest{}, fmt.Errorf("AppManifest[%d]: %w", i, err)
		}
		m.APIs = append(m.APIs, api)
	}
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// ExportAppManifests returns one legacy AppManifest document per API, in API order.
// This temporary compatibility projection omits plugin properties, runnables and
// legacy IAM grants. It is not a lossless round trip. A plugin with no APIs exports
// an empty slice. New consumers should use the PluginManifest instead.
func (m Manifest) ExportAppManifests() ([]jsontext.Value, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	documents := make([]jsontext.Value, 0, len(m.APIs))
	for _, api := range m.APIs {
		spec, err := appv1alpha2.SpecFromManifestData(api.DeepCopy())
		if err != nil {
			return nil, fmt.Errorf("group %q: %w", api.Group, err)
		}
		raw, err := json.Marshal(struct {
			APIVersion string                       `json:"apiVersion"`
			Kind       string                       `json:"kind"`
			Metadata   map[string]string            `json:"metadata"`
			Spec       *appv1alpha2.AppManifestSpec `json:"spec"`
		}{appv1alpha2.GroupVersion.String(), "AppManifest", map[string]string{"name": api.AppName}, spec})
		if err != nil {
			return nil, fmt.Errorf("group %q: %w", api.Group, err)
		}
		documents = append(documents, raw)
	}
	return documents, nil
}

func readAppManifest(group pluginv1alpha1.PluginManifestAPI, options manifestLoadOptions) (app.APIDefinition, error) {
	if group.Kind != "AppManifest" {
		return app.APIDefinition{}, fmt.Errorf("expected AppManifest, got kind %q", group.Kind)
	}
	if group.Spec == nil {
		return app.APIDefinition{}, errors.New("AppManifest spec is required")
	}
	switch group.ApiVersion {
	case appv1alpha2.GroupVersion.String():
		if options.partial {
			options.filterRawPaths(group.Spec)
		}
		data, err := json.Marshal(group.Spec)
		if err != nil {
			return app.APIDefinition{}, err
		}
		var spec appv1alpha2.AppManifestSpec
		if err := json.Unmarshal(data, &spec, manifestJSONNumbers); err != nil {
			return app.APIDefinition{}, err
		}
		converted, err := spec.ToManifestData()
		if err != nil && (!options.partial || converted.Group == "") {
			return app.APIDefinition{}, err
		}
		// kube-openapi's decoder represents extension numbers as float64.
		// Keep the original declarations, including proxy bodies and templates.
		for i, version := range spec.Versions {
			if version.Openapi != nil {
				preserveOperationExtensions(converted.Versions[i].OpenAPI.Paths, version.Openapi.Paths)
			}
			if version.Routes != nil {
				preserveOperationExtensions(converted.Versions[i].Routes.Namespaced, version.Routes.Namespaced) //nolint:staticcheck // Legacy AppManifest routes still decode.
				preserveOperationExtensions(converted.Versions[i].Routes.Cluster, version.Routes.Cluster)       //nolint:staticcheck // Legacy AppManifest routes still decode.
			}
			for j, kind := range version.Kinds {
				preserveOperationExtensions(converted.Versions[i].Kinds[j].Routes, kind.Routes)
			}
		}
		for i := range converted.Versions {
			normalizeManifestRoutes(&converted.Versions[i])
			if err := options.filter(converted.Group, &converted.Versions[i]); err != nil {
				return app.APIDefinition{}, err
			}
		}
		return converted, converted.Validate()
	default:
		return app.APIDefinition{}, fmt.Errorf("unsupported AppManifest apiVersion %q", group.ApiVersion)
	}
}
