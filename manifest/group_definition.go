package manifest

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/go-multierror"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/routepolicy"
)

// GroupDefinition describes one API group, its versions, kinds and routes.
type GroupDefinition struct {
	// Group is the group used for all kinds maintained by this app.
	// The containing PluginManifest owns this group.
	Group string

	// Versions lists the versions supported by this group.
	Versions []VersionDefinition

	// PreferredVersion is the preferred version for API use. If empty, it will use the latest from versions.
	PreferredVersion string

	// Kinds maps each kind name to its shared properties, hooks and version definitions.
	Kinds map[string]KindDefinition
}

func (m *GroupDefinition) IsEmpty() bool {
	return m.Group == "" && len(m.Versions) == 0 && len(m.Kinds) == 0 && m.PreferredVersion == ""
}

// VersionDefinition describes a single version of an API group.
type VersionDefinition struct {
	// Name is the version name string, such as "v1" or "v1alpha1"
	Name string
	// Rewrite names an identical version. Runtime rewriting is not yet supported.
	Rewrite string
	// Served dictates whether this version is served by the API server.
	// A version cannot be removed from a manifest until it is no longer served.
	Served bool
	// OpenAPI describes custom routes and their reusable schemas.
	OpenAPI VersionOpenAPI
}

// KindNamesForVersion returns the names of kinds that declare version, in lexical order.
func (m GroupDefinition) KindNamesForVersion(version string) []string {
	names := make([]string, 0, len(m.Kinds))
	for name, kind := range m.Kinds {
		if _, ok := kind.Versions[version]; ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// ResolvedPaths returns a new map of version-relative routes, including object
// routes declared on kinds. The operations are shared with the manifest.
func (v VersionDefinition) ResolvedPaths(kinds map[string]KindDefinition) (map[string]spec3.PathProps, error) {
	paths := make(map[string]spec3.PathProps, len(v.OpenAPI.Paths))
	maps.Copy(paths, v.OpenAPI.Paths)
	for _, name := range (GroupDefinition{Kinds: kinds}).KindNamesForVersion(v.Name) {
		kind := kinds[name]
		prefix := routepolicy.KindRoutePrefix(kind.Resource, kind.ClusterScoped != nil)
		if err := routepolicy.AddKindPaths(paths, prefix, kind.Versions[v.Name].Routes); err != nil {
			return nil, fmt.Errorf("kind %q version %q: %w", name, v.Name, err)
		}
	}
	return paths, nil
}

// Validate checks group and kind declarations across versions.
//
//nolint:gocognit,funlen,gocyclo
func (m *GroupDefinition) Validate() error {
	if err := m.validateVersionRewrites(); err != nil {
		return err
	}
	hasPreferredVersion := false
	var errs error
	for _, version := range m.Versions {
		if _, err := version.ResolvedPaths(m.Kinds); err != nil {
			errs = multierror.Append(errs, err)
		}
		namespacedRoutes := make(map[string]struct{})
		clusterRoutes := make(map[string]struct{})
		if version.Name == m.PreferredVersion {
			if !version.Served {
				errs = multierror.Append(errs, fmt.Errorf("preferred version %q must be served", version.Name))
			}
			hasPreferredVersion = true
		}
		for _, name := range m.KindNamesForVersion(version.Name) {
			kind := m.Kinds[name]
			entry := kind.Versions[version.Name]
			if entry.Query != nil && (name != "DataSource" || kind.Resource != "datasources") {
				errs = multierror.Append(errs, fmt.Errorf("query is only supported for datasources/DataSource, got %s/%s in version %s", kind.Resource, name, version.Name))
			}
			settings := (name == "Settings" && kind.Resource == "app") || (name == "DataSource" && kind.Resource == "datasources")
			if settings && entry.Health == nil {
				errs = multierror.Append(errs, fmt.Errorf("kind %s in version %s requires health", name, version.Name))
			}
			if settings && entry.Health != nil && entry.Health.Endpoint != nil && !*entry.Health.Endpoint {
				errs = multierror.Append(errs, fmt.Errorf("kind %s in version %s requires health.endpoint to be true", name, version.Name))
			}

			if kind.Plural == "" {
				errs = multierror.Append(errs, fmt.Errorf("kind '%s' in version '%s' has no plural", name, version.Name))
			}
			if kind.Resource == "" {
				errs = multierror.Append(errs, fmt.Errorf("kind '%s' in version '%s' has no resource", name, version.Name))
			}
			if kind.Resource != "" {
				// The resource is used as a path segment in the k8s GroupVersionResource URL, so it must be a valid lowercase DNS label
				if msgs := validation.IsDNS1123Label(kind.Resource); len(msgs) > 0 {
					errs = multierror.Append(errs, fmt.Errorf("kind '%s' in version '%s' has an invalid resource '%s': %s", name, version.Name, kind.Resource, strings.Join(msgs, "; ")))
				}
			}
			if kind.ClusterScoped != nil {
				clusterRoutes[kind.Resource] = struct{}{}
			} else {
				namespacedRoutes[kind.Resource] = struct{}{}
			}
		}
		namespacedPaths := make(map[string]spec3.PathProps)
		clusterPaths := make(map[string]spec3.PathProps)
		for path, props := range version.OpenAPI.Paths {
			if relative, ok := strings.CutPrefix(path, "/namespaces/{namespace}"); ok {
				namespacedPaths[relative] = props
			} else {
				clusterPaths[path] = props
			}
		}
		for _, rpath := range slices.Sorted(maps.Keys(namespacedPaths)) {
			key := strings.Trim(strings.ToLower(rpath), "/")
			if _, ok := namespacedRoutes[key]; ok {
				errs = multierror.Append(errs, fmt.Errorf("namespaced custom route '%s' conflicts with already-registered kind '%s'", rpath, key))
			}
			if resource, endpoint, ok := routepolicy.ReservedKindRoute(key); ok {
				if _, exists := namespacedRoutes[resource]; exists {
					errs = multierror.Append(errs, fmt.Errorf("namespaced custom route '%s' conflicts with reserved '%s' route for kind '%s'", rpath, endpoint, resource))
				}
			}
		}
		for _, rpath := range slices.Sorted(maps.Keys(clusterPaths)) {
			key := strings.Trim(strings.ToLower(rpath), "/")
			if _, ok := clusterRoutes[key]; ok {
				errs = multierror.Append(errs, fmt.Errorf("cluster-scoped custom route '%s' conflicts with already-registered kind '%s'", rpath, key))
			}
			if resource, endpoint, ok := routepolicy.ReservedKindRoute(key); ok {
				if _, exists := clusterRoutes[resource]; exists {
					errs = multierror.Append(errs, fmt.Errorf("cluster-scoped custom route '%s' conflicts with reserved '%s' route for kind '%s'", rpath, endpoint, resource))
				}
			}
		}
	}
	if !hasPreferredVersion && m.PreferredVersion != "" {
		errs = multierror.Append(errs, fmt.Errorf("unknown preferred version: %q", m.PreferredVersion))
	}
	_, routeErr := m.routeSubresources()
	return multierror.Append(errs, m.validateKindRoutes(), routeErr, m.validateEmbed(), m.validateKindDefinitions()).ErrorOrNil()
}

func (m *GroupDefinition) validateKindRoutes() error {
	var errs error
	for _, version := range m.Versions {
		for _, name := range m.KindNamesForVersion(version.Name) {
			kind := m.Kinds[name]
			entry := kind.Versions[version.Name]
			for _, rpath := range slices.Sorted(maps.Keys(entry.Routes)) {
				if sub := firstSegment(rpath); routepolicy.IsBuiltinSubresource(sub) {
					errs = multierror.Append(errs, fmt.Errorf("kind %q version %q: custom route %q conflicts with the built-in %q subresource", name, version.Name, rpath, strings.ToLower(sub)))
				}
			}
			prefix := routepolicy.KindRoutePrefix(kind.Resource, kind.ClusterScoped != nil)
			for _, path := range slices.Sorted(maps.Keys(version.OpenAPI.Paths)) {
				if relative, ok := strings.CutPrefix("/"+strings.TrimPrefix(path, "/"), prefix); ok {
					if sub := firstSegment(relative); routepolicy.IsBuiltinSubresource(sub) {
						errs = multierror.Append(errs, fmt.Errorf("kind %q version %q: custom route %q conflicts with the built-in %q subresource", name, version.Name, path, strings.ToLower(sub)))
					}
				}
			}
		}
	}
	return errs
}

func (m *GroupDefinition) validateRoleKinds(name string, kinds []RoleKind) error {
	resources := make(map[string]string, len(m.Kinds))
	for name, kind := range m.Kinds {
		resources[strings.ToLower(name)] = kind.Resource
	}
	routeSubresources, _ := m.routeSubresources()
	var errs error
	for _, k := range kinds {
		kind, sub, isSub := strings.Cut(k.Kind, "/")
		resource, ok := resources[strings.ToLower(kind)]
		var err error
		switch {
		case isSub && routepolicy.IsBuiltinSubresource(sub):
			err = fmt.Errorf("invalid role %s: kind %q names the built-in %q subresource, which is not grantable", name, k.Kind, strings.ToLower(sub))
		case !ok:
			err = fmt.Errorf("invalid role %s: kind %q does not exist in manifest", name, kind)
		case isSub && !routeSubresources[resource][sub]:
			err = fmt.Errorf("invalid role %s: kind %q names %q, which is not a custom route of %s", name, k.Kind, sub, kind)
		default:
			continue
		}
		errs = multierror.Append(errs, err)
	}
	return errs
}

// routeSubresources returns, by resource, the subresources custom routes are authorized against:
// the first path segment of each kind route, or the subresource a route's authz declares.
// It reports declared resources and subresources that contain a slash, as neither can name a real check.
func (m *GroupDefinition) routeSubresources() (map[string]map[string]bool, error) {
	var errs error
	subresources := make(map[string]map[string]bool)
	add := func(resource, sub string) {
		if resource == "" || sub == "" {
			return
		}
		resource = strings.ToLower(resource)
		if subresources[resource] == nil {
			subresources[resource] = make(map[string]bool)
		}
		subresources[resource][sub] = true
	}
	visit := func(where, resource, sub string, props spec3.PathProps) {
		add(resource, sub)
		for _, op := range []*spec3.Operation{props.Get, props.Put, props.Post, props.Delete, props.Options, props.Head, props.Patch, props.Trace} {
			if op == nil {
				continue
			}
			declared, _ := op.Extensions.GetString(OpenAPIExtensionAuthzResource)
			declaredSub, ok := op.Extensions.GetString(OpenAPIExtensionAuthzSubresource)
			if strings.Contains(declared, "/") {
				errs = multierror.Append(errs, fmt.Errorf("%s: %s must be a resource name, not %q; declare the subresource in %s",
					where, OpenAPIExtensionAuthzResource, declared, OpenAPIExtensionAuthzSubresource))
				continue
			}
			if strings.Contains(declaredSub, "/") {
				errs = multierror.Append(errs, fmt.Errorf("%s: %s must be a single path segment, not %q",
					where, OpenAPIExtensionAuthzSubresource, declaredSub))
				continue
			}
			if !ok {
				declaredSub = sub
			}
			add(declared, declaredSub)
		}
	}
	for _, version := range m.Versions {
		for _, name := range m.KindNamesForVersion(version.Name) {
			kind := m.Kinds[name]
			entry := kind.Versions[version.Name]
			for _, rpath := range slices.Sorted(maps.Keys(entry.Routes)) {
				visit(fmt.Sprintf("kind %q version %q route %q", name, version.Name, rpath), kind.Resource, firstSegment(rpath), entry.Routes[rpath])
			}
		}
		for _, rpath := range slices.Sorted(maps.Keys(version.OpenAPI.Paths)) {
			resource, sub := kindRouteSubresource(rpath)
			visit(fmt.Sprintf("version %q route %q", version.Name, rpath), resource, sub, version.OpenAPI.Paths[rpath])
		}
	}
	return subresources, errs
}

// kindRouteSubresource returns the resource and subresource of a version-relative kind route path,
// such as namespaces/{namespace}/widgets/{name}/render, or empty strings for any other path.
func kindRouteSubresource(path string) (resource, subresource string) {
	resource, rest, _ := strings.Cut(strings.TrimPrefix(strings.Trim(path, "/"), "namespaces/{namespace}/"), "/")
	if rest, ok := strings.CutPrefix(rest, "{name}/"); ok {
		return resource, firstSegment(rest)
	}
	return "", ""
}

// firstSegment returns the first segment of a path, which is the subresource of a kind route.
func firstSegment(path string) string {
	segment, _, _ := strings.Cut(strings.Trim(path, "/"), "/")
	return segment
}

func (m *GroupDefinition) validateEmbed() error {
	var errs error
	for _, name := range slices.Sorted(maps.Keys(m.Kinds)) {
		kind := m.Kinds[name]
		revision := kind.Capabilities.Embed
		if revision != nil && revision.ReembedVersion <= 0 {
			errs = multierror.Append(errs, fmt.Errorf("kind %q capabilities.embed.reembedVersion must be greater than zero", name))
		}
		for _, version := range slices.Sorted(maps.Keys(kind.Versions)) {
			document := kind.Versions[version].Embed
			if document == nil {
				continue
			}
			if revision == nil {
				errs = multierror.Append(errs, fmt.Errorf("kind %q version %q declares embedding fields without capabilities.embed for resource %q", name, version, kind.Resource))
			}
			for _, field := range document.Fields {
				if field.Path == "" {
					errs = multierror.Append(errs, fmt.Errorf("kind %q version %q embed field %q requires a path", name, version, field.Name))
				}
			}
		}
	}
	return errs
}

func (m *GroupDefinition) validateKindDefinitions() error {
	resources := make(map[string]map[string]string, len(m.Versions))
	for _, v := range m.Versions {
		if v.Rewrite == "" {
			resources[v.Name] = make(map[string]string)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(m.Kinds)) {
		if name == "" {
			return fmt.Errorf("empty kind name")
		}
		kind := m.Kinds[name]
		if err := kind.validateSettings(); err != nil {
			return fmt.Errorf("kind %q: %w", name, err)
		}
		versions := make(map[string]bool, len(kind.Versions))
		for _, version := range slices.Sorted(maps.Keys(kind.Versions)) {
			seen, ok := resources[version]
			if !ok {
				return fmt.Errorf("kind %q references unknown or non-concrete version %q", name, version)
			}
			if resource := kind.Resource; resource != "" {
				if other, ok := seen[resource]; ok {
					return fmt.Errorf("duplicate resource %q for kinds %s and %s in %s", resource, other, name, version)
				}
				seen[resource] = name
			}
			if err := kind.Versions[version].validate(name); err != nil {
				return fmt.Errorf("kind %q version %q: %w", name, version, err)
			}
			versions[version] = true
		}
		if len(versions) == 0 {
			return fmt.Errorf("kind definition %q has no concrete version", name)
		}
		if err := kind.Hooks.validateAdmission(versions); err != nil {
			return fmt.Errorf("%s admission: %w", name, err)
		}
		if err := kind.validateConversions(m.Group, name, versions); err != nil {
			return err
		}
	}
	return nil
}
