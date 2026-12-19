package plugin

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"

	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/plugins/pluginmanifest/v1alpha1"
)

// WritePluginManifest writes m as a versioned PluginManifest containing APIDefinitions.
// Validate and convert the complete manifest before writing anything.
func (m Manifest) WritePluginManifest(w io.Writer) error {
	if err := m.Validate(); err != nil {
		return err
	}
	spec := pluginv1alpha1.PluginManifestSpec{
		Id: m.ID, Server: m.Server, Apis: make([]pluginv1alpha1.PluginManifestAPI, 0, len(m.APIs)),
	}
	if m.Name != "" {
		spec.Name = new(m.Name)
	}
	if m.Version != "" {
		spec.Version = new(m.Version)
	}
	for _, runnable := range m.Runnables {
		task := pluginv1alpha1.PluginManifestRunnable{Target: runnable.Target}
		if runnable.Description != "" {
			task.Description = new(runnable.Description)
		}
		spec.Runnable = append(spec.Runnable, task)
	}
	for _, permission := range m.Permissions {
		spec.Permissions = append(spec.Permissions, pluginv1alpha1.PluginManifestV1alpha1SpecPermissions{Action: permission.Action, Scope: permission.Scope})
	}
	for _, api := range m.APIs {
		apiSpec, err := pluginv1alpha1.SpecFromAPIDefinition(api.DeepCopy())
		if err != nil {
			return fmt.Errorf("group %q: %w", api.Group, err)
		}
		raw, err := json.Marshal(apiSpec)
		if err != nil {
			return err
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields, manifestJSONNumbers); err != nil {
			return err
		}
		spec.Apis = append(spec.Apis, pluginv1alpha1.PluginManifestAPI{
			ApiVersion: pluginv1alpha1.GroupVersion.String(), Kind: "APIDefinition",
			Metadata: map[string]any{"name": api.AppName}, Spec: fields,
		})
	}
	raw, err := json.Marshal(struct {
		APIVersion string                            `json:"apiVersion"`
		Kind       string                            `json:"kind"`
		Spec       pluginv1alpha1.PluginManifestSpec `json:"spec"`
	}{pluginv1alpha1.GroupVersion.String(), "PluginManifest", spec}, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	n, err := w.Write(raw)
	if err == nil && n != len(raw) {
		return io.ErrShortWrite
	}
	return err
}
