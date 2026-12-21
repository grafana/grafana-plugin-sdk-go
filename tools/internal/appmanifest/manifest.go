package appmanifest

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/appmanifest/internal/manifestutil"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"

	appv1alpha2 "github.com/grafana/grafana-plugin-sdk-go/tools/v3/internal/appmanifest/v1alpha2"
)

// ImportAppManifests appends legacy AppManifest documents to a copy of m.
// The caller supplies plugin properties: an AppManifest cannot describe them.
// This is a temporary migration helper. Native APIs belong in plugin.api.json.
// A failure returns no manifest; m and its API definitions are never modified.
func ImportAppManifests(m sdkmanifest.PluginManifest, readers ...io.Reader) (sdkmanifest.PluginManifest, error) {
	m.APIs = slices.Clone(m.APIs)
	for i := range m.APIs {
		m.APIs[i] = m.APIs[i].DeepCopy()
	}
	m.Runnables = slices.Clone(m.Runnables)
	m.Access = m.Access.DeepCopy()
	m.Roles = m.Roles.DeepCopy()
	for i, reader := range readers {
		if reader == nil {
			return sdkmanifest.PluginManifest{}, fmt.Errorf("AppManifest[%d]: reader is nil", i)
		}
		var document legacyDocument
		if err := json.UnmarshalRead(reader, &document, manifestutil.JSONNumbers, json.RejectUnknownMembers(true)); err != nil {
			return sdkmanifest.PluginManifest{}, fmt.Errorf("AppManifest[%d]: %w", i, err)
		}
		api, err := readAppManifest(document)
		if err != nil {
			return sdkmanifest.PluginManifest{}, fmt.Errorf("AppManifest[%d]: %w", i, err)
		}
		m.Access = sdkmanifest.MergeAccess(m.Access, legacyAccess(api))
		roles, err := legacyRoles(api)
		if err != nil {
			return sdkmanifest.PluginManifest{}, fmt.Errorf("AppManifest[%d]: %w", i, err)
		}
		m.Roles, err = sdkmanifest.MergeRoles(m.Roles, roles)
		if err != nil {
			return sdkmanifest.PluginManifest{}, fmt.Errorf("AppManifest[%d]: %w", i, err)
		}
		m.APIs = append(m.APIs, api.GroupDefinition())
	}
	if err := m.Validate(); err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	return m, nil
}

// ExportAppManifests returns one legacy AppManifest document per API, in API order.
// This temporary compatibility projection omits plugin properties, runnables and
// legacy IAM grants. It is not a lossless round trip. A plugin with no APIs exports
// an empty slice. Output is deterministic for unchanged declarations.
// New consumers should use the PluginManifest instead.
func ExportAppManifests(m sdkmanifest.PluginManifest) ([]jsontext.Value, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	documents := make([]jsontext.Value, 0, len(m.APIs))
	for _, api := range m.APIs {
		spec, err := appv1alpha2.SpecFromManifestData(legacyForGroup(m, api))
		if err != nil {
			return nil, fmt.Errorf("group %q: %w", api.Group, err)
		}
		raw, err := json.Marshal(struct {
			APIVersion string                       `json:"apiVersion"`
			Kind       string                       `json:"kind"`
			Metadata   map[string]string            `json:"metadata"`
			Spec       *appv1alpha2.AppManifestSpec `json:"spec"`
		}{appv1alpha2.GroupVersion.String(), "AppManifest", map[string]string{"name": api.Group}, spec}, json.Deterministic(true))
		if err != nil {
			return nil, fmt.Errorf("group %q: %w", api.Group, err)
		}
		documents = append(documents, raw)
	}
	return documents, nil
}

func readAppManifest(group legacyDocument) (appv1alpha2.ManifestData, error) {
	if group.Kind != "AppManifest" {
		return appv1alpha2.ManifestData{}, fmt.Errorf("expected AppManifest, got kind %q", group.Kind)
	}
	if group.Spec == nil {
		return appv1alpha2.ManifestData{}, errors.New("AppManifest spec is required")
	}
	switch group.ApiVersion {
	case appv1alpha2.GroupVersion.String():
		data, err := json.Marshal(group.Spec)
		if err != nil {
			return appv1alpha2.ManifestData{}, err
		}
		var spec appv1alpha2.AppManifestSpec
		if err := json.Unmarshal(data, &spec, manifestutil.JSONNumbers, json.RejectUnknownMembers(true)); err != nil {
			return appv1alpha2.ManifestData{}, err
		}
		converted, err := spec.ToManifestData()
		if err != nil {
			return appv1alpha2.ManifestData{}, err
		}
		return converted, converted.Validate()
	default:
		return appv1alpha2.ManifestData{}, fmt.Errorf("unsupported AppManifest apiVersion %q", group.ApiVersion)
	}
}

type legacyDocument struct {
	ApiVersion string         `json:"apiVersion"`
	Kind       string         `json:"kind"`
	Spec       map[string]any `json:"spec"`
	Metadata   jsontext.Value `json:"metadata,omitempty"`
	Status     jsontext.Value `json:"status,omitempty"`
}
