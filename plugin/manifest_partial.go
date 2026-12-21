package plugin

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	pluginv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/routepolicy"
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
	accepted, problems := routes.Parse(api, version.Name, routes.Options{})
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
	// Filter each declaration in place so surviving methods stay with their owner.
	kept := make(map[string]spec3.PathProps, len(accepted))
	for _, route := range accepted {
		kept[route.Declared] = route.Operations
	}
	filter := func(paths map[string]spec3.PathProps, prefix string) {
		for path := range paths {
			full := routepolicy.RoutePath(prefix, path)
			if props, ok := kept["/"+strings.TrimPrefix(full, "/")]; ok {
				paths[path] = props
			} else {
				delete(paths, path)
			}
		}
	}
	filter(version.OpenAPI.Paths, "")
	for _, kind := range api.Kinds {
		filter(kind.Versions[version.Name].Routes, routepolicy.KindRoutePrefix(kind.Resource, kind.ClusterScoped != nil))
	}
	return nil
}

func forEachKindRouteMap(group pluginv1alpha1.PluginManifestGroupDefinition, version string, yield func(map[string]any, string)) {
	for _, name := range slices.Sorted(maps.Keys(group.Kinds)) {
		def := group.Kinds[name]
		if paths := def.Versions[version].Routes; len(paths) > 0 {
			yield(paths, routepolicy.KindRoutePrefix(def.Resource, def.ClusterScoped != nil))
		}
	}
}

func versionPaths(version pluginv1alpha1.PluginManifestVersionDefinition) map[string]any {
	if version.Openapi == nil {
		return nil
	}
	return version.Openapi.Paths
}

// Remove an undecodable path as a unit so a broken HEAD cannot fall through to GET.
func (o manifestLoadOptions) filterRawPaths(group pluginv1alpha1.PluginManifestGroupDefinition) error {
	for _, version := range group.Versions {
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
					full := routepolicy.RoutePath(prefix, path)
					problem := routes.Problem{Version: version.Name, Path: full, Reason: err.Error()}
					o.report(ManifestRouteProblem{Group: group.Group, Problem: problem})
					delete(paths, path)
				}
			}
		}
		paths := versionPaths(version)
		all := make(map[string]any, len(paths))
		maps.Copy(all, paths)
		var conflict error
		forEachKindRouteMap(group, version.Name, func(routes map[string]any, prefix string) {
			if conflict == nil {
				conflict = routepolicy.AddKindPaths(all, prefix, routes)
			}
		})
		if conflict != nil {
			return fmt.Errorf("version %q: %w", version.Name, conflict)
		}
		filter(paths, "")
		forEachKindRouteMap(group, version.Name, filter)
	}
	return nil
}

// declaredRolePaths snapshots route identities before partial filtering. It only
// retains paths and authz targets, so an undecodable operation can still explain
// why a previously valid role grant must be omitted.
func declaredRolePaths(group pluginv1alpha1.PluginManifestGroupDefinition) []map[string]spec3.PathProps {
	result := make([]map[string]spec3.PathProps, len(group.Versions))
	for i, version := range group.Versions {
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
		add(versionPaths(version), "/")
		forEachKindRouteMap(group, version.Name, add)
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
