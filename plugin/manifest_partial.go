package plugin

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginjson"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"k8s.io/kube-openapi/pkg/spec3"
)

// ManifestRouteProblem identifies a route or operation omitted during partial setup.
// A nonempty Method means only that method was omitted. Path is version-relative;
// Legacy decoding errors may instead identify a plugin.json routes[index] entry.
// An omitted role grant uses its Kind/subresource as Path and names the role in Reason.
type ManifestRouteProblem struct {
	Group string
	routes.Problem
}

// Error formats a route diagnostic with its API group.
func (p ManifestRouteProblem) Error() string { return p.Group + "/" + p.Problem.Error() }

// ManifestLoadOption configures manifest loading and legacy derivation.
type ManifestLoadOption func(*manifestLoadOptions)

type manifestLoadOptions struct {
	check         func(sdkmanifest.KindHooks) []error
	strictScripts bool
	warnScripts   bool
	scriptWarning func(error)
	report        func(ManifestRouteProblem)
	partial       bool
}

// WithPartialRoutes allows valid routes to load when other routes are invalid.
// report is required and receives every omitted route, method, or dependent role grant. Structural errors
// still return an error and no manifest. Diagnostics may precede a fatal error.
// Omit this option for strict route checks.
func WithPartialRoutes(report func(ManifestRouteProblem)) ManifestLoadOption {
	return func(options *manifestLoadOptions) { options.partial, options.report = true, report }
}

func manifestOptions(options []ManifestLoadOption) (manifestLoadOptions, error) {
	var result manifestLoadOptions
	for _, option := range options {
		if option == nil {
			return result, errors.New("manifest load option cannot be nil")
		}
		option(&result)
	}
	if (result.strictScripts || result.warnScripts) && result.check == nil {
		return result, errors.New("script validation requires a checker")
	}
	if result.partial && result.report == nil {
		return result, errors.New("partial routes require a diagnostic callback")
	}
	return result, nil
}

func (o manifestLoadOptions) filter(api sdkmanifest.GroupDefinition, version *sdkmanifest.VersionDefinition) error {
	group := api.Group
	accepted, problems := routes.Parse(*version, routes.Options{Kinds: api.Kinds})
	if len(problems) == 0 {
		return nil
	}
	if !o.partial {
		errs := make([]error, 0, len(problems))
		for _, problem := range problems {
			errs = append(errs, problem)
		}
		return errors.Join(errs...)
	}
	for _, problem := range problems {
		o.report(ManifestRouteProblem{Group: group, Problem: problem})
	}
	version.OpenAPI.Paths = make(map[string]spec3.PathProps, len(accepted))
	for _, route := range accepted {
		version.OpenAPI.Paths[route.Declared] = route.Operations
	}
	return nil
}

// rawKinds pairs routes with the shared identity before partial route filtering.
func rawKinds(spec, version map[string]any, yield func(kind map[string]any, prefix string)) {
	definitions, _ := spec["kinds"].(map[string]any)
	versionName, _ := version["name"].(string)
	for _, name := range slices.Sorted(maps.Keys(definitions)) {
		def, _ := definitions[name].(map[string]any)
		versions, _ := def["versions"].(map[string]any)
		if kind, ok := versions[versionName].(map[string]any); ok {
			yield(kind, rawKindPrefix(def))
		}
	}
}

func rawKindPrefix(identity map[string]any) string {
	resource, _ := identity["resource"].(string)
	if resource == "" {
		plural, _ := identity["plural"].(string)
		resource = strings.ToLower(plural)
	}
	prefix := "/" + resource + "/{name}/"
	if identity["clusterScoped"] == nil {
		prefix = "/namespaces/{namespace}" + prefix
	}
	return prefix
}

// Check each raw path independently before the GroupDefinition decoder sees it. An
// undecodable path is removed as a unit, so a broken HEAD cannot fall through to GET.
func (o manifestLoadOptions) filterRawPaths(spec map[string]any) {
	group, _ := spec["group"].(string)
	versions, _ := spec["versions"].([]any)
	for _, raw := range versions {
		version, _ := raw.(map[string]any)
		name, _ := version["name"].(string)
		filter := func(paths map[string]any, prefix string) {
			for _, path := range slices.Sorted(maps.Keys(paths)) {
				data, err := json.Marshal(paths[path])
				if err == nil {
					var props *spec3.PathProps
					err = json.Unmarshal(data, &props)
					if err == nil && props == nil {
						err = errors.New("route must be an object")
					}
				}
				if err != nil {
					problem := routes.Problem{Version: name, Path: prefix + path, Reason: err.Error()}
					o.report(ManifestRouteProblem{Group: group, Problem: problem})
					delete(paths, path)
				}
			}
		}
		openapi, _ := version["openapi"].(map[string]any)
		paths, _ := openapi["paths"].(map[string]any)
		// An explicit OpenAPI path overrides only the matching kind route.
		modern := maps.Clone(paths)
		filter(paths, "")
		rawKinds(spec, version, func(kind map[string]any, prefix string) {
			old, _ := kind["routes"].(map[string]any)
			for path := range old {
				if _, exists := modern[prefix+strings.TrimPrefix(path, "/")]; exists {
					delete(old, path)
				}
			}
			filter(old, prefix)
		})
	}
}

func derivePartialPluginJSON(reader io.Reader, options manifestLoadOptions) (sdkmanifest.PluginManifest, error) {
	var document map[string]jsontext.Value
	if err := json.UnmarshalRead(reader, &document); err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	var declarations []jsontext.Value
	if raw, ok := document["routes"]; ok {
		if err := json.Unmarshal(raw, &declarations); err != nil {
			return sdkmanifest.PluginManifest{}, fmt.Errorf("plugin.json routes: %w", err)
		}
	}
	delete(document, "routes")
	raw, err := json.Marshal(document)
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	legacy, err := pluginjson.Read(bytes.NewReader(raw))
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	result, err := manifestFromPluginJSON(legacy)
	if err != nil {
		return sdkmanifest.PluginManifest{}, err
	}
	for i, raw := range declarations {
		var route *pluginjson.Route
		err := json.Unmarshal(raw, &route)
		if err == nil && route == nil {
			err = errors.New("route must be an object")
		}
		path := fmt.Sprintf("routes[%d]", i)
		if route != nil {
			path += " (" + strings.TrimSpace(route.Path) + ")"
		}
		if err == nil {
			candidate := *legacy
			candidate.Routes = append(slices.Clone(legacy.Routes), route)
			var next sdkmanifest.PluginManifest
			next, err = manifestFromPluginJSON(&candidate)
			if err == nil {
				legacy, result = &candidate, next
			}
		}
		if err != nil {
			problem := routes.Problem{Version: "v0alpha1", Path: path, Reason: err.Error()}
			options.report(ManifestRouteProblem{Group: legacy.ID, Problem: problem})
		}
	}
	return result, nil
}

// declaredRolePaths snapshots route identities before partial filtering. It only
// retains paths and authz targets, so an undecodable operation can still explain
// why a previously valid role grant must be omitted.
func declaredRolePaths(group map[string]any) []map[string]spec3.PathProps {
	versions, _ := group["versions"].([]any)
	result := make([]map[string]spec3.PathProps, len(versions))
	for i, raw := range versions {
		version, _ := raw.(map[string]any)
		paths := make(map[string]spec3.PathProps)
		add := func(rawPaths map[string]any, prefix string) {
			for path, rawProps := range rawPaths {
				path = prefix + strings.TrimPrefix(path, "/")
				props, _ := rawProps.(map[string]any)
				// Flatten authz targets into synthetic kind paths used only for validating
				// role references. No synthetic paths are added to the loaded manifest.
				paths[path] = spec3.PathProps{}
				for _, method := range []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"} {
					op, _ := props[method].(map[string]any)
					resource, _ := op[sdkmanifest.OpenAPIExtensionAuthzResource].(string)
					sub, explicitSub := op[sdkmanifest.OpenAPIExtensionAuthzSubresource].(string)
					if !explicitSub {
						if _, rest, ok := strings.Cut(path, "/{name}/"); ok {
							sub, _, _ = strings.Cut(rest, "/")
						}
					}
					if resource != "" && sub != "" && !strings.ContainsAny(resource+sub, "/") {
						paths["/"+resource+"/{name}/"+sub] = spec3.PathProps{}
					}
				}
			}
		}
		openapi, _ := version["openapi"].(map[string]any)
		modern, _ := openapi["paths"].(map[string]any)
		add(modern, "/")
		rawKinds(group, version, func(kind map[string]any, prefix string) {
			kindPaths, _ := kind["routes"].(map[string]any)
			for path, props := range kindPaths {
				if _, exists := modern[prefix+strings.TrimPrefix(path, "/")]; !exists {
					add(map[string]any{path: props}, prefix)
				}
			}
		})
		result[i] = paths
	}
	return result
}

func (o manifestLoadOptions) filterRoleGrants(manifest *sdkmanifest.PluginManifest, declared []sdkmanifest.GroupDefinition) error {
	// Misspelled kinds, invalid permissions and genuinely undeclared routes are
	// structural errors, even in partial mode.
	if err := manifest.Roles.Validate(declared); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(manifest.Roles.Declare)) {
		role := manifest.Roles.Declare[name]
		kept := make([]sdkmanifest.RoleKind, 0, len(role.Kinds))
		for _, grant := range role.Kinds {
			probe := sdkmanifest.PluginRoles{Declare: map[string]sdkmanifest.Role{name: {Kinds: []sdkmanifest.RoleKind{grant}}}}
			if err := probe.Validate(manifest.APIs); err != nil {
				o.report(ManifestRouteProblem{Group: grant.Group, Path: grant.Kind, Reason: fmt.Sprintf("omitted role %q grant after its routes were omitted", name)})
				continue
			}
			kept = append(kept, grant)
		}
		role.Kinds = kept
		manifest.Roles.Declare[name] = role
	}
	return nil
}
