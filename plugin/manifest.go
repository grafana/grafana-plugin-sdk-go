package plugin

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"

	groupv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/groupdefinition/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"

	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/pluginmanifest/v1alpha1"
	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// LoadPluginManifest reads a plugin.api.json file. Run does not discover or load files.
// Loading is strict unless WithPartialRoutes is supplied.
func LoadPluginManifest(filename string, options ...ManifestLoadOption) (sdkapp.PluginManifest, error) {
	f, err := os.Open(filename) // #nosec G304 -- the caller selects the manifest.
	if err != nil {
		return sdkapp.PluginManifest{}, fmt.Errorf("load plugin manifest %q: %w", filename, err)
	}
	defer func() { _ = f.Close() }()
	manifest, err := ReadPluginManifest(f, options...)
	if err != nil {
		return sdkapp.PluginManifest{}, fmt.Errorf("%s: %w", filename, err)
	}
	return manifest, nil
}

// ReadPluginManifest reads one versioned PluginManifest, including from an embedded
// plugin.api.json. Each group is a versioned GroupDefinition document. Unsupported
// PluginManifest and GroupDefinition versions are rejected independently.
// Legacy AppManifests must first be converted with the temporary appold package.
// WithPartialRoutes permits route-local failures; fatal errors return no manifest.
func ReadPluginManifest(r io.Reader, options ...ManifestLoadOption) (sdkapp.PluginManifest, error) {
	opts, err := manifestOptions(options)
	if err != nil {
		return sdkapp.PluginManifest{}, err
	}
	var envelope struct {
		APIVersion string         `json:"apiVersion"`
		Kind       string         `json:"kind"`
		Spec       jsontext.Value `json:"spec"`
		Metadata   jsontext.Value `json:"metadata,omitempty"`
		Status     jsontext.Value `json:"status,omitempty"`
	}
	if err := json.UnmarshalRead(r, &envelope, json.RejectUnknownMembers(true)); err != nil {
		return sdkapp.PluginManifest{}, fmt.Errorf("read plugin.api.json: %w", err)
	}
	if envelope.Kind != "PluginManifest" {
		return sdkapp.PluginManifest{}, fmt.Errorf("expected PluginManifest, got kind %q", envelope.Kind)
	}
	var manifest sdkapp.PluginManifest
	switch envelope.APIVersion {
	case pluginv1alpha1.GroupVersion.String():
		manifest, err = readManifestV1Alpha1(envelope.Spec, opts)
	default:
		err = fmt.Errorf("unsupported PluginManifest apiVersion %q", envelope.APIVersion)
	}
	if err == nil {
		err = manifest.Validate()
	}
	if err != nil {
		return sdkapp.PluginManifest{}, err
	}
	return manifest, nil
}

func readManifestV1Alpha1(raw jsontext.Value, options manifestLoadOptions) (sdkapp.PluginManifest, error) {
	var spec pluginv1alpha1.Spec
	// Group specs are open JSON objects until their own version is selected.
	// Preserve numbers while passing them to that version's GroupDefinition decoder.
	err := json.Unmarshal(raw, &spec, manifestutil.JSONNumbers, json.RejectUnknownMembers(true))
	if err != nil {
		return sdkapp.PluginManifest{}, fmt.Errorf("read PluginManifest spec: %w", err)
	}
	// Generated scalar fields cannot distinguish omission or null from false.
	var required struct {
		Server *bool `json:"server"`
	}
	if err := json.Unmarshal(raw, &required); err != nil {
		return sdkapp.PluginManifest{}, fmt.Errorf("read PluginManifest spec: %w", err)
	}
	if required.Server == nil {
		return sdkapp.PluginManifest{}, errors.New("PluginManifest spec.server must be a boolean")
	}
	if spec.Apis == nil {
		return sdkapp.PluginManifest{}, errors.New("PluginManifest spec.apis must be an array")
	}
	manifest := sdkapp.PluginManifest{ID: spec.Id, Server: spec.Server, APIs: make([]sdkapp.GroupDefinition, 0, len(spec.Apis))}
	if spec.Name != nil {
		manifest.Name = *spec.Name
	}
	if spec.Version != nil {
		manifest.Version = *spec.Version
	}
	for _, runnable := range spec.Runnable {
		task := sdkapp.Runnable{Target: runnable.Target}
		if runnable.Description != nil {
			task.Description = *runnable.Description
		}
		manifest.Runnables = append(manifest.Runnables, task)
	}
	for _, permission := range spec.Permissions {
		manifest.Permissions = append(manifest.Permissions, sdkapp.Permission{Action: permission.Action, Scope: permission.Scope})
	}
	for i, group := range spec.Apis {
		converted, err := readGroupDefinition(group, options)
		if err != nil {
			return sdkapp.PluginManifest{}, fmt.Errorf("apis[%d]: %w", i, err)
		}
		manifest.APIs = append(manifest.APIs, converted)
	}
	return manifest, nil
}

func readGroupDefinition(group pluginv1alpha1.API, options manifestLoadOptions) (sdkapp.GroupDefinition, error) {
	if group.Kind != "GroupDefinition" {
		return sdkapp.GroupDefinition{}, fmt.Errorf("expected GroupDefinition, got kind %q", group.Kind)
	}
	if group.Spec == nil {
		return sdkapp.GroupDefinition{}, errors.New("GroupDefinition spec is required")
	}
	switch group.ApiVersion {
	case groupv1alpha1.GroupVersion.String():
		if options.partial {
			options.filterRawPaths(group.Spec)
		}
		data, err := json.Marshal(group.Spec)
		if err != nil {
			return sdkapp.GroupDefinition{}, err
		}
		var spec groupv1alpha1.Spec
		if err := json.Unmarshal(data, &spec, manifestutil.JSONNumbers); err != nil {
			return sdkapp.GroupDefinition{}, err
		}
		converted, err := spec.ToGroupDefinition()
		if err != nil && (!options.partial || converted.Group == "") {
			return sdkapp.GroupDefinition{}, err
		}
		// kube-openapi's decoder represents extension numbers as float64.
		// Keep the original declarations, including proxy bodies and templates.
		for i, version := range spec.Versions {
			if version.Openapi != nil {
				manifestutil.PreserveOperationExtensions(converted.Versions[i].OpenAPI.Paths, version.Openapi.Paths)
			}
			if version.Routes != nil {
				manifestutil.PreserveOperationExtensions(converted.Versions[i].Routes.Namespaced, version.Routes.Namespaced) //nolint:staticcheck // Legacy GroupDefinition routes still decode.
				manifestutil.PreserveOperationExtensions(converted.Versions[i].Routes.Cluster, version.Routes.Cluster)       //nolint:staticcheck // Legacy GroupDefinition routes still decode.
			}
			for j, kind := range version.Kinds {
				manifestutil.PreserveOperationExtensions(converted.Versions[i].Kinds[j].Routes, kind.Routes)
			}
		}
		for i := range converted.Versions {
			manifestutil.NormalizeRoutes(&converted.Versions[i])
			if err := options.filter(converted.Group, &converted.Versions[i]); err != nil {
				return sdkapp.GroupDefinition{}, err
			}
		}
		return converted, converted.Validate()
	default:
		return sdkapp.GroupDefinition{}, fmt.Errorf("unsupported GroupDefinition apiVersion %q", group.ApiVersion)
	}
}
