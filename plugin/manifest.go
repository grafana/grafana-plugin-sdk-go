package plugin

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/kube-openapi/pkg/spec3"

	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/plugins/pluginmanifest/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// Manifest declares a plugin's properties and the API groups it owns.
// ReadPluginManifest converts plugin.api.json; DeriveManifestFromPluginJSON converts legacy app plugin.json.
type Manifest struct {
	ID      string
	Name    string
	Version string
	APIs    []app.APIDefinition
	// Server declares that the plugin provides a gRPC server. It must be true
	// when RunOpts configures handlers or additional gRPC services.
	Server bool
	// Runnables declares the targets implemented by RunOpts.Runnables.
	Runnables []ManifestRunnable
	// Permissions preserves legacy IAM grants temporarily and may be replaced.
	Permissions []Permission
}

// ManifestRunnable describes a background task available as a named run target.
// Target must match the implementation's Runnable.Target().
// TODO: Support required permissions per runnable; when unspecified, inherit
// the global CAP token.
type ManifestRunnable struct {
	Target      string
	Description string
}

// Permission is a legacy IAM action/scope grant. This temporary representation
// may be replaced as plugin permissions evolve.
type Permission struct {
	Action string
	Scope  string
}

// Validate checks the plugin identity, group ownership and manifest declarations.
func (d Manifest) Validate() error {
	if problems := validation.IsDNS1123Subdomain(d.ID); len(problems) > 0 {
		return fmt.Errorf("invalid plugin ID %q: %s", d.ID, strings.Join(problems, "; "))
	}
	tasks := make(map[string]struct{}, len(d.Runnables))
	for _, task := range d.Runnables {
		if !validRunnerName(task.Target) {
			return fmt.Errorf("invalid runnable target %q: use 1-15 lowercase letters, digits or hyphens, starting and ending with a letter or digit; all and none are reserved", task.Target)
		}
		if _, exists := tasks[task.Target]; exists {
			return fmt.Errorf("duplicate runnable target %q", task.Target)
		}
		tasks[task.Target] = struct{}{}
	}
	seen := make(map[string]struct{}, len(d.APIs))
	for i := range d.APIs {
		manifest := &d.APIs[i]
		group := manifest.Group
		if problems := validation.IsDNS1123Subdomain(group); len(problems) > 0 {
			return fmt.Errorf("invalid group %q: %s", group, strings.Join(problems, "; "))
		}
		prefix, external := strings.CutSuffix(group, pluginGroupSuffix)
		if group != d.ID && group != d.ID+".datasource.grafana.app" && (!external || prefix == "") {
			return fmt.Errorf("group %q must match plugin ID %q, its .datasource.grafana.app group, or end in %s", group, d.ID, pluginGroupSuffix)
		}
		if _, exists := seen[group]; exists {
			return fmt.Errorf("duplicate group %q", group)
		}
		seen[group] = struct{}{}
		if err := manifest.Validate(); err != nil {
			return fmt.Errorf("group %q: %w", group, err)
		}
	}
	return nil
}

// LoadPluginManifest reads a plugin.api.json file. Run does not discover or load files.
// Loading is strict unless WithPartialRoutes is supplied.
func LoadPluginManifest(filename string, options ...ManifestLoadOption) (Manifest, error) {
	f, err := os.Open(filename) // #nosec G304 -- the caller selects the manifest.
	if err != nil {
		return Manifest{}, fmt.Errorf("load plugin manifest %q: %w", filename, err)
	}
	defer func() { _ = f.Close() }()
	manifest, err := ReadPluginManifest(f, options...)
	if err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", filename, err)
	}
	return manifest, nil
}

// ReadPluginManifest reads one versioned PluginManifest, including from an embedded
// plugin.api.json. Each group is a versioned APIDefinition document. Unsupported
// PluginManifest and APIDefinition versions are rejected independently.
// Older PluginManifests containing AppManifest documents can still be read.
// WithPartialRoutes permits route-local failures; fatal errors return no manifest.
func ReadPluginManifest(r io.Reader, options ...ManifestLoadOption) (Manifest, error) {
	opts, err := manifestOptions(options)
	if err != nil {
		return Manifest{}, err
	}
	var envelope struct {
		APIVersion string         `json:"apiVersion"`
		Kind       string         `json:"kind"`
		Spec       jsontext.Value `json:"spec"`
		Metadata   jsontext.Value `json:"metadata,omitempty"`
		Status     jsontext.Value `json:"status,omitempty"`
	}
	if err := json.UnmarshalRead(r, &envelope, json.RejectUnknownMembers(true)); err != nil {
		return Manifest{}, fmt.Errorf("read plugin.api.json: %w", err)
	}
	if envelope.Kind != "PluginManifest" {
		return Manifest{}, fmt.Errorf("expected PluginManifest, got kind %q", envelope.Kind)
	}
	var manifest Manifest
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
		return Manifest{}, err
	}
	return manifest, nil
}

func readManifestV1Alpha1(raw jsontext.Value, options manifestLoadOptions) (Manifest, error) {
	var spec pluginv1alpha1.PluginManifestSpec
	// Group specs are open JSON objects until their own version is selected.
	// Preserve numbers while passing them to that version's AppManifest decoder.
	err := json.Unmarshal(raw, &spec, manifestJSONNumbers, json.RejectUnknownMembers(true))
	if err != nil {
		return Manifest{}, fmt.Errorf("read PluginManifest spec: %w", err)
	}
	// Generated scalar fields cannot distinguish omission or null from false.
	var required struct {
		Server *bool `json:"server"`
	}
	if err := json.Unmarshal(raw, &required); err != nil {
		return Manifest{}, fmt.Errorf("read PluginManifest spec: %w", err)
	}
	if required.Server == nil {
		return Manifest{}, errors.New("PluginManifest spec.server must be a boolean")
	}
	if spec.Apis == nil {
		return Manifest{}, errors.New("PluginManifest spec.apis must be an array")
	}
	manifest := Manifest{ID: spec.Id, Server: spec.Server, APIs: make([]app.APIDefinition, 0, len(spec.Apis))}
	if spec.Name != nil {
		manifest.Name = *spec.Name
	}
	if spec.Version != nil {
		manifest.Version = *spec.Version
	}
	for _, runnable := range spec.Runnable {
		task := ManifestRunnable{Target: runnable.Target}
		if runnable.Description != nil {
			task.Description = *runnable.Description
		}
		manifest.Runnables = append(manifest.Runnables, task)
	}
	for _, permission := range spec.Permissions {
		manifest.Permissions = append(manifest.Permissions, Permission{Action: permission.Action, Scope: permission.Scope})
	}
	for i, group := range spec.Apis {
		converted, err := readAPIDefinition(group, options)
		if err != nil {
			return Manifest{}, fmt.Errorf("apis[%d]: %w", i, err)
		}
		manifest.APIs = append(manifest.APIs, converted)
	}
	return manifest, nil
}

func readAPIDefinition(group pluginv1alpha1.PluginManifestAPI, options manifestLoadOptions) (app.APIDefinition, error) {
	// Accept the former embedded format while callers regenerate plugin.api.json.
	if group.Kind == "AppManifest" {
		return readAppManifest(group, options)
	}
	if group.Kind != "APIDefinition" {
		return app.APIDefinition{}, fmt.Errorf("expected APIDefinition, got kind %q", group.Kind)
	}
	if group.Spec == nil {
		return app.APIDefinition{}, errors.New("APIDefinition spec is required")
	}
	switch group.ApiVersion {
	case pluginv1alpha1.GroupVersion.String():
		if options.partial {
			options.filterRawPaths(group.Spec)
		}
		data, err := json.Marshal(group.Spec)
		if err != nil {
			return app.APIDefinition{}, err
		}
		var spec pluginv1alpha1.APIDefinitionSpec
		if err := json.Unmarshal(data, &spec, manifestJSONNumbers); err != nil {
			return app.APIDefinition{}, err
		}
		converted, err := spec.ToAPIDefinition()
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
				preserveOperationExtensions(converted.Versions[i].Routes.Namespaced, version.Routes.Namespaced) //nolint:staticcheck // Legacy APIDefinition routes still decode.
				preserveOperationExtensions(converted.Versions[i].Routes.Cluster, version.Routes.Cluster)       //nolint:staticcheck // Legacy APIDefinition routes still decode.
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
		return app.APIDefinition{}, fmt.Errorf("unsupported APIDefinition apiVersion %q", group.ApiVersion)
	}
}

func preserveOperationExtensions(paths map[string]spec3.PathProps, source map[string]any) {
	for path, props := range paths {
		rawPath, _ := source[path].(map[string]any)
		for method, operation := range map[string]*spec3.Operation{
			"get": props.Get, "put": props.Put, "post": props.Post, "delete": props.Delete,
			"options": props.Options, "head": props.Head, "patch": props.Patch, "trace": props.Trace,
		} {
			if operation == nil {
				continue
			}
			rawOperation, _ := rawPath[method].(map[string]any)
			for name, value := range rawOperation {
				if strings.HasPrefix(name, "x-") {
					if operation.Extensions == nil {
						operation.Extensions = make(map[string]any)
					}
					operation.Extensions[name] = value
				}
			}
		}
	}
}

var manifestJSONNumbers = json.WithUnmarshalers(json.UnmarshalFromFunc(func(dec *jsontext.Decoder, value *any) error {
	if dec.PeekKind() != '0' {
		return errors.ErrUnsupported
	}
	number, err := dec.ReadValue()
	if err == nil {
		*value = jsonv1.Number(number)
	}
	return err
}))

func validRunnerName(name string) bool {
	return len(name) < 16 && len(validation.IsDNS1123Label(name)) == 0 && name != TargetAll && name != TargetNone
}
