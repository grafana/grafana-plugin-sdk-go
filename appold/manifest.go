package appold

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"

	appv1alpha2 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/appmanifest/v1alpha2"
)

// ImportAppManifests appends legacy AppManifest documents to a copy of m.
// The caller supplies plugin properties: an AppManifest cannot describe them.
// This is a temporary migration helper. Native APIs belong in plugin.api.json.
// A failure returns no manifest; m and its API definitions are never modified.
func ImportAppManifests(m sdkapp.PluginManifest, readers ...io.Reader) (sdkapp.PluginManifest, error) {
	m.APIs = slices.Clone(m.APIs)
	for i := range m.APIs {
		m.APIs[i] = m.APIs[i].DeepCopy()
	}
	m.Runnables = slices.Clone(m.Runnables)
	m.Permissions = slices.Clone(m.Permissions)
	for i, reader := range readers {
		var document legacyDocument
		if err := json.UnmarshalRead(reader, &document, manifestutil.JSONNumbers, json.RejectUnknownMembers(true)); err != nil {
			return sdkapp.PluginManifest{}, fmt.Errorf("AppManifest[%d]: %w", i, err)
		}
		api, err := readAppManifest(document)
		if err != nil {
			return sdkapp.PluginManifest{}, fmt.Errorf("AppManifest[%d]: %w", i, err)
		}
		m.APIs = append(m.APIs, api)
	}
	if err := m.Validate(); err != nil {
		return sdkapp.PluginManifest{}, err
	}
	return m, nil
}

// ExportAppManifests returns one legacy AppManifest document per API, in API order.
// This temporary compatibility projection omits plugin properties, runnables and
// legacy IAM grants. It is not a lossless round trip. A plugin with no APIs exports
// an empty slice. New consumers should use the PluginManifest instead.
func ExportAppManifests(m sdkapp.PluginManifest) ([]jsontext.Value, error) {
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

func readAppManifest(group legacyDocument) (sdkapp.GroupDefinition, error) {
	if group.Kind != "AppManifest" {
		return sdkapp.GroupDefinition{}, fmt.Errorf("expected AppManifest, got kind %q", group.Kind)
	}
	if group.Spec == nil {
		return sdkapp.GroupDefinition{}, errors.New("AppManifest spec is required")
	}
	switch group.ApiVersion {
	case appv1alpha2.GroupVersion.String():
		data, err := json.Marshal(group.Spec)
		if err != nil {
			return sdkapp.GroupDefinition{}, err
		}
		var spec appv1alpha2.AppManifestSpec
		if err := json.Unmarshal(data, &spec, manifestutil.JSONNumbers); err != nil {
			return sdkapp.GroupDefinition{}, err
		}
		converted, err := spec.ToManifestData()
		if err != nil {
			return sdkapp.GroupDefinition{}, err
		}
		// kube-openapi's decoder represents extension numbers as float64.
		// Keep the original declarations, including proxy bodies and templates.
		for i, version := range spec.Versions {
			if version.Openapi != nil {
				manifestutil.PreserveOperationExtensions(converted.Versions[i].OpenAPI.Paths, version.Openapi.Paths)
			}
			if version.Routes != nil {
				manifestutil.PreserveOperationExtensions(converted.Versions[i].Routes.Namespaced, version.Routes.Namespaced) //nolint:staticcheck // Legacy AppManifest routes still decode.
				manifestutil.PreserveOperationExtensions(converted.Versions[i].Routes.Cluster, version.Routes.Cluster)       //nolint:staticcheck // Legacy AppManifest routes still decode.
			}
			for j, kind := range version.Kinds {
				manifestutil.PreserveOperationExtensions(converted.Versions[i].Kinds[j].Routes, kind.Routes)
			}
		}
		for i := range converted.Versions {
			manifestutil.NormalizeRoutes(&converted.Versions[i])
		}
		return converted, converted.Validate()
	default:
		return sdkapp.GroupDefinition{}, fmt.Errorf("unsupported AppManifest apiVersion %q", group.ApiVersion)
	}
}

type legacyDocument struct {
	ApiVersion string         `json:"apiVersion"`
	Kind       string         `json:"kind"`
	Spec       map[string]any `json:"spec"`
	Metadata   jsontext.Value `json:"metadata,omitempty"`
	Status     jsontext.Value `json:"status,omitempty"`
}
