// Package manifestio reads and writes versioned plugin.api.json documents.
// The plugin.json adapters are explicit and never run during normal loading.
package manifestio

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"

	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// Load reads a plugin.api.json file. Run does not discover or load files.
// To check hook scripts, use WithScriptWarnings or WithStrictScripts.
// Route validation is strict unless WithPartialRoutes is supplied.
func Load(filename string, options ...Option) (sdkmanifest.PluginManifest, error) {
	f, err := os.Open(filename) // #nosec G304 -- the caller selects the manifest.
	if err != nil {
		return sdkmanifest.PluginManifest{}, fmt.Errorf("load plugin manifest %q: %w", filename, err)
	}
	defer func() { _ = f.Close() }()
	manifest, err := Read(f, options...)
	if err != nil {
		return sdkmanifest.PluginManifest{}, fmt.Errorf("%s: %w", filename, err)
	}
	return manifest, nil
}

// Read reads one versioned PluginManifest, including from an embedded
// plugin.api.json. Its apiVersion selects the schema for every group in spec.apis.
// Legacy AppManifests must first be converted with the migration CLI or app-sdk/app/pluginmanifest.
// WithPartialRoutes permits route-local failures. WithStrictScripts makes script
// compilation errors fatal. WithScriptWarnings reports them and retains the rules.
// By default the loader checks hook structure without linking a script compiler.
func Read(r io.Reader, options ...Option) (sdkmanifest.PluginManifest, error) {
	opts, err := manifestOptions(options)
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	var envelope struct {
		APIVersion string         `json:"apiVersion"`
		Kind       string         `json:"kind"`
		Spec       jsontext.Value `json:"spec"`
		Metadata   jsontext.Value `json:"metadata,omitempty"`
		Status     jsontext.Value `json:"status,omitempty"`
	}
	if err := json.UnmarshalRead(r, &envelope, json.RejectUnknownMembers(true)); err != nil {
		return sdkmanifest.PluginManifest{}, fmt.Errorf("read plugin.api.json: %w", err)
	}
	if envelope.Kind != "PluginManifest" {
		return sdkmanifest.PluginManifest{}, fmt.Errorf("expected PluginManifest, got kind %q", envelope.Kind)
	}
	var manifest sdkmanifest.PluginManifest
	switch envelope.APIVersion {
	case pluginv1alpha1.GroupVersion.String(), "app.grafana.app/v1alpha1":
		manifest, err = readManifestV1Alpha1(envelope.Spec, opts)
	default:
		err = fmt.Errorf("unsupported PluginManifest apiVersion %q", envelope.APIVersion)
	}
	if err == nil {
		err = manifest.Validate()
	}
	if err == nil {
		err = opts.checkScripts(manifest)
	}
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	return manifest, nil
}

// requireAccessResources rejects a kind grant that leaves out resource. An empty
// resource covers the whole group, so it has to be written, not forgotten.
func requireAccessResources(spec jsontext.Value) error {
	type grant struct {
		Resource *string `json:"resource"`
	}
	var declared struct {
		Access struct {
			Kinds     []grant `json:"kinds"`
			Delegated []grant `json:"delegated"`
		} `json:"access"`
	}
	if err := json.Unmarshal(spec, &declared); err != nil {
		return fmt.Errorf("read PluginManifest spec.access: %w", err)
	}
	missing := func(g grant) bool { return g.Resource == nil }
	for _, list := range []struct {
		name   string
		grants []grant
	}{{"kinds", declared.Access.Kinds}, {"delegated", declared.Access.Delegated}} {
		if i := slices.IndexFunc(list.grants, missing); i >= 0 {
			return fmt.Errorf(`PluginManifest spec.access.%s[%d] requires resource; use "" for every resource of the group`, list.name, i)
		}
	}
	return nil
}

func readManifestV1Alpha1(raw jsontext.Value, options manifestLoadOptions) (sdkmanifest.PluginManifest, error) {
	// A pointer distinguishes an explicit false from a missing or null server.
	var spec struct {
		pluginv1alpha1.PluginManifestSpec
		Server *bool `json:"server"`
	}
	err := json.Unmarshal(raw, &spec, manifestutil.JSONNumbers, json.RejectUnknownMembers(true))
	if err != nil {
		return sdkmanifest.PluginManifest{}, fmt.Errorf("read PluginManifest spec: %w", err)
	}
	if spec.Server == nil {
		return sdkmanifest.PluginManifest{}, errors.New("PluginManifest spec.server must be a boolean")
	}
	if spec.Apis == nil {
		return sdkmanifest.PluginManifest{}, errors.New("PluginManifest spec.apis must be an array")
	}
	manifest := sdkmanifest.PluginManifest{ID: spec.Id, Server: *spec.Server, APIs: make([]sdkmanifest.GroupDefinition, 0, len(spec.Apis))}
	if spec.Title != nil {
		manifest.Title = *spec.Title
	}
	if spec.Description != nil {
		manifest.Description = *spec.Description
	}
	if spec.Version != nil {
		manifest.Version = *spec.Version
	}
	for _, runnable := range spec.Runnable {
		task := sdkmanifest.Runnable{Target: runnable.Target}
		if runnable.Description != nil {
			task.Description = *runnable.Description
		}
		manifest.Runnables = append(manifest.Runnables, task)
	}
	if err := requireAccessResources(raw); err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	manifest.Access = spec.Access.ToPluginAccess()
	manifest.Roles = spec.Roles.ToPluginRoles()

	var declaredGroups []sdkmanifest.GroupDefinition
	for i, group := range spec.Apis {
		var declaredPaths []map[string]spec3.PathProps
		if options.partial {
			declaredPaths = declaredRolePaths(group)
		}
		converted, err := readGroupDefinition(group, options)
		if err != nil {
			return sdkmanifest.PluginManifest{}, fmt.Errorf("spec.apis[%d]: %w", i, err)
		}
		manifest.APIs = append(manifest.APIs, converted)
		if options.partial {
			declared := converted.DeepCopy()
			for j := range declared.Versions {
				declared.Versions[j].OpenAPI.Paths = declaredPaths[j]
			}
			declaredGroups = append(declaredGroups, declared)
		}
	}
	if options.partial {
		if err := options.filterRoleGrants(&manifest, declaredGroups); err != nil {
			return sdkmanifest.PluginManifest{}, err
		}
	}
	return manifest, nil
}

func readGroupDefinition(spec pluginv1alpha1.PluginManifestGroupDefinition, options manifestLoadOptions) (sdkmanifest.GroupDefinition, error) {
	if spec.Versions == nil {
		return sdkmanifest.GroupDefinition{}, errors.New("versions must be an array")
	}
	if options.partial {
		if err := options.filterRawPaths(spec); err != nil {
			return sdkmanifest.GroupDefinition{}, err
		}
	}
	converted, err := spec.ToGroupDefinition()
	if err != nil && (!options.partial || converted.Group == "") {
		return sdkmanifest.GroupDefinition{}, err
	}
	for i := range converted.Versions {
		if err := options.filter(converted, &converted.Versions[i]); err != nil {
			return sdkmanifest.GroupDefinition{}, err
		}
	}
	return converted, converted.Validate()
}
