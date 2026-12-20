package plugin

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"

	groupv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/groupdefinition/v1alpha1"
	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"

	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/pluginmanifest/v1alpha1"
)

// WritePluginManifest writes m as a versioned PluginManifest containing GroupDefinitions.
// Validate and convert the complete manifest before writing anything.
func WritePluginManifest(m sdkapp.PluginManifest, w io.Writer) error {
	if err := m.Validate(); err != nil {
		return err
	}
	spec := pluginv1alpha1.Spec{
		Id: m.ID, Server: m.Server, Apis: make([]pluginv1alpha1.API, 0, len(m.APIs)),
	}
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
	rawAccess, err := json.Marshal(m.Access)
	if err != nil {
		return err
	}
	if string(rawAccess) != "{}" {
		if err := json.Unmarshal(rawAccess, &spec.Access); err != nil {
			return fmt.Errorf("write plugin access: %w", err)
		}
	}

	rawRoles, err := json.Marshal(m.Roles)
	if err != nil {
		return err
	}
	if string(rawRoles) != "{}" {
		if err := json.Unmarshal(rawRoles, &spec.Roles); err != nil {
			return fmt.Errorf("write plugin roles: %w", err)
		}
	}

	for _, api := range m.APIs {
		api = api.DeepCopy()
		apiSpec, err := groupv1alpha1.SpecFromGroupDefinition(api)
		if err != nil {
			return fmt.Errorf("group %q: %w", api.Group, err)
		}

		for i, version := range api.Versions {
			if apiSpec.Versions[i].Openapi != nil {
				manifestutil.RestoreOperationExtensions(apiSpec.Versions[i].Openapi.Paths, version.OpenAPI.Paths)
			}
			for j, kind := range version.Kinds {
				if len(kind.Routes) > 0 {
					paths, err := manifestutil.PathsToMap(kind.Routes)
					if err != nil {
						return fmt.Errorf("group %q version %q kind %q routes: %w", api.Group, version.Name, j, err)
					}
					k := apiSpec.Versions[i].Kinds[j]
					k.Routes = paths
					apiSpec.Versions[i].Kinds[j] = k
				}
			}
		}
		raw, err := json.Marshal(apiSpec)
		if err != nil {
			return err
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields, manifestutil.JSONNumbers); err != nil {
			return err
		}
		spec.Apis = append(spec.Apis, pluginv1alpha1.API{
			ApiVersion: groupv1alpha1.GroupVersion.String(), Kind: "GroupDefinition",
			Metadata: map[string]any{"name": api.Group}, Spec: fields,
		})
	}
	raw, err := json.Marshal(struct {
		APIVersion string              `json:"apiVersion"`
		Kind       string              `json:"kind"`
		Spec       pluginv1alpha1.Spec `json:"spec"`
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
