package plugin

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"

	groupv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/groupdefinition/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"

	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/pluginmanifest/v1alpha1"
)

// WritePluginManifest writes m as a versioned PluginManifest containing GroupDefinitions.
// Validate and convert the complete manifest before writing anything.
func WritePluginManifest(m sdkmanifest.PluginManifest, w io.Writer) error {
	if err := m.Validate(); err != nil {
		return err
	}
	spec := manifestSpecV1Alpha1[groupv1alpha1.Spec]{
		APIs: make([]groupv1alpha1.Spec, 0, len(m.APIs)),
	}
	spec.Id, spec.Server = m.ID, m.Server
	if m.Title != "" {
		spec.Title = new(m.Title)
	}
	if m.Description != "" {
		spec.Description = new(m.Description)
	}
	if m.Version != "" {
		spec.Version = new(m.Version)
	}
	for _, runnable := range m.Runnables {
		task := pluginv1alpha1.Runnable{Target: runnable.Target}
		if runnable.Description != "" {
			task.Description = new(runnable.Description)
		}
		spec.Runnable = append(spec.Runnable, task)
	}
	if len(m.Access.Kinds)+len(m.Access.Delegated)+len(m.Access.Permissions) > 0 {
		spec.Access = new(pluginv1alpha1.AccessFromPluginAccess(m.Access))
	}
	if len(m.Roles.Declare) > 0 || m.Roles.Bindings != nil {
		spec.Roles = new(pluginv1alpha1.RolesFromPluginRoles(m.Roles))
	}

	for _, api := range m.APIs {
		apiSpec, err := manifestutil.GroupSpec(api)
		if err != nil {
			return fmt.Errorf("group %q: %w", api.Group, err)
		}
		spec.APIs = append(spec.APIs, *apiSpec)
	}
	raw, err := json.Marshal(struct {
		APIVersion string                                   `json:"apiVersion"`
		Kind       string                                   `json:"kind"`
		Spec       manifestSpecV1Alpha1[groupv1alpha1.Spec] `json:"spec"`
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
