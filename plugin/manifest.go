package plugin

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"

	"k8s.io/kube-openapi/pkg/spec3"

	groupv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/groupdefinition/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"

	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/pluginmanifest/v1alpha1"
	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// LoadPluginManifest reads a plugin.api.json file. Run does not discover or load files.
// To check hook scripts, use WithScriptWarnings or WithStrictScripts.
// Route validation is strict unless WithPartialRoutes is supplied.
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
// plugin.api.json. Its apiVersion selects the schema for every group in spec.apis.
// Legacy AppManifests must first be converted with the migration CLI or app-sdk/app/pluginmanifest.
// WithPartialRoutes permits route-local failures. WithStrictScripts makes script
// compilation errors fatal. WithScriptWarnings reports them and retains the rules.
// By default the loader checks hook structure without linking a script compiler.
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
	if err == nil {
		err = opts.checkScripts(manifest)
	}
	if err != nil {
		return sdkapp.PluginManifest{}, err
	}
	return manifest, nil
}

// Use the group codec for inline APIs. Partial loading needs the raw paths
// before decoding, while writing uses the GroupDefinition spec directly.
type manifestSpecV1Alpha1[T any] struct {
	pluginv1alpha1.Spec
	APIs []T `json:"apis"`
}

func readManifestV1Alpha1(raw jsontext.Value, options manifestLoadOptions) (sdkapp.PluginManifest, error) {
	var spec manifestSpecV1Alpha1[map[string]any]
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
	if spec.APIs == nil {
		return sdkapp.PluginManifest{}, errors.New("PluginManifest spec.apis must be an array")
	}
	manifest := sdkapp.PluginManifest{ID: spec.Id, Server: spec.Server, APIs: make([]sdkapp.GroupDefinition, 0, len(spec.APIs))}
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
		task := sdkapp.Runnable{Target: runnable.Target}
		if runnable.Description != nil {
			task.Description = *runnable.Description
		}
		manifest.Runnables = append(manifest.Runnables, task)
	}
	var access struct {
		Access sdkapp.PluginAccess `json:"access"`
		Roles  sdkapp.PluginRoles  `json:"roles"`
	}
	if err := json.Unmarshal(raw, &access); err != nil {
		return sdkapp.PluginManifest{}, fmt.Errorf("read plugin roles and access: %w", err)
	}
	manifest.Access = access.Access
	manifest.Roles = access.Roles

	var declaredGroups []sdkapp.GroupDefinition
	for i, group := range spec.APIs {
		var declaredPaths []map[string]spec3.PathProps
		if options.partial {
			declaredPaths = declaredRolePaths(group)
		}
		converted, err := readGroupDefinition(group, options)
		if err != nil {
			return sdkapp.PluginManifest{}, fmt.Errorf("spec.apis[%d]: %w", i, err)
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
			return sdkapp.PluginManifest{}, err
		}
	}
	return manifest, nil
}

func readGroupDefinition(group map[string]any, options manifestLoadOptions) (sdkapp.GroupDefinition, error) {
	for _, field := range []string{"apiVersion", "kind", "metadata", "spec", "status"} {
		if _, exists := group[field]; exists {
			return sdkapp.GroupDefinition{}, fmt.Errorf("unexpected %q: declare group and versions directly in spec.apis", field)
		}
	}
	for _, field := range []string{"operator", "operatorURL", "dryRunKinds"} {
		if _, exists := group[field]; exists {
			return sdkapp.GroupDefinition{}, fmt.Errorf("GroupDefinition.%s is not supported; plugins use gRPC handlers", field)
		}
	}
	for _, field := range []string{"roles", "roleBindings", "extraPermissions"} {
		if _, exists := group[field]; exists {
			return sdkapp.GroupDefinition{}, fmt.Errorf("move GroupDefinition.%s to the plugin root", field)
		}
	}
	if _, old := group["embed"]; old {
		return sdkapp.GroupDefinition{}, errors.New("move group embed to kinds.<Kind>.capabilities.embed")
	}
	if _, old := group["conversions"]; old {
		return sdkapp.GroupDefinition{}, errors.New("move group conversions to their kind definitions")
	}
	versions, ok := group["versions"].([]any)
	if !ok {
		return sdkapp.GroupDefinition{}, errors.New("versions must be an array")
	}
	for i, raw := range versions {
		version, _ := raw.(map[string]any)
		if _, old := version["kinds"]; old {
			return sdkapp.GroupDefinition{}, fmt.Errorf("versions[%d].kinds is not supported; declare kinds.<Kind>.versions instead", i)
		}
		if _, exists := version["routes"]; exists {
			return sdkapp.GroupDefinition{}, fmt.Errorf("versions[%d].routes is not supported in JSON; use openapi.paths and openapi.components", i)
		}
	}
	if options.partial {
		options.filterRawPaths(group)
	}
	data, err := json.Marshal(group)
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
		for name, def := range spec.Kinds {
			kind := def.Versions[version.Name]
			manifestutil.PreserveOperationExtensions(converted.Kinds[name].Versions[version.Name].Routes, kind.Routes)
		}
	}
	for i := range converted.Versions {
		manifestutil.NormalizeRoutes(&converted.Versions[i], converted.Kinds)
		if err := options.filter(converted, &converted.Versions[i]); err != nil {
			return sdkapp.GroupDefinition{}, err
		}
	}
	return converted, converted.Validate()
}
