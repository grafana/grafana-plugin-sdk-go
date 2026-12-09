package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/go-multierror"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"

	sdkresource "github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

const (
	OpenAPIExtensionPrefix                   = "x-grafana-app"
	OpenAPIExtensionUsesKubernetesObjectMeta = OpenAPIExtensionPrefix + "-uses-kubernetes-object-metadata"
	OpenAPIExtensionUsesKubernetesListMeta   = OpenAPIExtensionPrefix + "-uses-kubernetes-list-metadata"

	// OpenAPIExtensionAuthzResource and OpenAPIExtensionAuthzSubresource declare, on a route operation,
	// the resource and subresource its access check is made against.
	OpenAPIExtensionAuthzResource    = "x-grafana-declared-authz-resource"
	OpenAPIExtensionAuthzSubresource = "x-grafana-declared-authz-subresource"

	// OpenAPIExtensionAllowMissingParent declares, on a kind subresource route operation, that the
	// route is served even when no object is stored under the name in its path.
	OpenAPIExtensionAllowMissingParent = "x-grafana-allow-missing-parent"

	// OpenAPIExtensionLongRunning declares, on a route operation, that its requests may last as
	// long as a watch, so the host's request timeout does not end them. Its value is a boolean.
	OpenAPIExtensionLongRunning = "x-grafana-long-running"

	// OpenAPIExtensionProxy declares the plugin proxy target of an operation.
	OpenAPIExtensionProxy = "x-grafana-proxy"

	ManifestRolePermissionSetViewer = "viewer"
	ManifestRolePermissionSetEditor = "editor"
	ManifestRolePermissionSetAdmin  = "admin"
)

// NewEmbeddedManifest returns a Manifest which has the ManifestData embedded in it
func NewEmbeddedManifest(manifestData ManifestData) Manifest {
	manifestData.defaultKindResources()
	return Manifest{
		Location: ManifestLocation{
			Type: ManifestLocationEmbedded,
		},
		ManifestData: &manifestData,
	}
}

// NewOnDiskManifest returns a Manifest which points to a path on-disk to load ManifestData from
func NewOnDiskManifest(path string) Manifest {
	return Manifest{
		Location: ManifestLocation{
			Type: ManifestLocationFilePath,
			Path: path,
		},
	}
}

// NewAPIServerManifest returns a Manifest which points to a resource in an API server to load the ManifestData from
func NewAPIServerManifest(resourceName string) Manifest {
	return Manifest{
		Location: ManifestLocation{
			Type: ManifestLocationAPIServerResource,
			Path: resourceName,
		},
	}
}

// Manifest is a type which represents the Location and Data in an App Manifest.
type Manifest struct {
	// ManifestData must be present if Location.Type == "embedded"
	ManifestData *ManifestData
	// Location indicates the place where the ManifestData should be loaded from
	Location ManifestLocation
}

// ManifestLocation contains information of where a Manifest's ManifestData can be found.
type ManifestLocation struct {
	Type ManifestLocationType
	// Path is the path to the manifest, based on location.
	// For "filepath", it is the path on disk. For "apiserver", it is the NamespacedName. For "embedded", it is empty.
	Path string
}

type ManifestLocationType string

const (
	ManifestLocationFilePath          = ManifestLocationType("filepath")
	ManifestLocationAPIServerResource = ManifestLocationType("apiserver")
	ManifestLocationEmbedded          = ManifestLocationType("embedded")
)

// ManifestData is the data in a Manifest, representing the Kinds and Capabilities of an App.
// NOTE: ManifestData is still experimental and subject to change
type ManifestData struct {
	// AppName is the unique identifier for the App
	AppName string `json:"appName" yaml:"appName"`
	// AppDisplayName is the human-readable display name of the app. Unlike the AppName, any printable characters are allowed in this field
	AppDisplayName string `json:"appDisplayName" yaml:"appDisplayName"`
	// Group is the group used for all kinds maintained by this app.
	// This is usually "<AppName>.ext.grafana.app"
	Group string `json:"group" yaml:"group"`
	// Embed configures declarative embeddings by resource name (the lowercase plural) within Group.
	// Each resource has one re-embedding version shared by all of its API versions.
	// Custom embedding builders omit their entry and define their content version in Go.
	Embed map[string]ManifestResourceEmbed `json:"embed,omitempty" yaml:"embed,omitempty"`
	// Versions is a list of versions supported by this App
	Versions []ManifestVersion `json:"versions" yaml:"versions"`
	// PreferredVersion is the preferred version for API use. If empty, it will use the latest from versions.
	// For CRDs, this also dictates which version is used for storage.
	PreferredVersion string `json:"preferredVersion" yaml:"preferredVersion"`
	// ExtraPermissions is the extra permissions for non-owned kinds this app needs to operate its backend.
	// It may be nil if no extra permissions are required.
	ExtraPermissions *Permissions `json:"extraPermissions,omitempty" yaml:"extraPermissions,omitempty"`
	// Operator has information about the operator being run for the app, if there is one.
	// When present, it can indicate to the API server the URL and paths for webhooks, if applicable.
	// This is only required if you run your app as an operator and any of your kinds support webhooks for validation,
	// mutation, or conversion.
	Operator *ManifestOperatorInfo `json:"operator,omitempty" yaml:"operator,omitempty"`
	// Roles contains information for new user roles associated with this app.
	// It is a map of the role name (e.g. "dashboard:reader") to the set of permissions on resources managed by this app.
	Roles map[string]ManifestRole `json:"roles,omitempty" yaml:"roles,omitempty"`
	// RoleBindings binds the roles specified in Roles to groups.
	// Basic groups are "anonymous", "viewer", "editor", and "admin".
	// At this time, only these are supported.
	RoleBindings *ManifestRoleBindings `json:"roleBindings,omitempty" yaml:"roleBindings,omitempty"`
}

// ManifestResourceEmbed configures declarative embeddings across all API versions of a resource.
type ManifestResourceEmbed struct {
	// ReembedVersion is a manual revision for requesting re-embedding of existing resources.
	// Increase it when a backfill is needed; changing the declared inputs does not require a bump by itself.
	ReembedVersion int `json:"reembedVersion" yaml:"reembedVersion"`
}

func (m *ManifestData) IsEmpty() bool {
	return m.AppName == "" && m.Group == "" && len(m.Versions) == 0 && len(m.Embed) == 0 && m.PreferredVersion == "" && m.ExtraPermissions == nil && m.Operator == nil
}

// Validate validates the ManifestData to ensure that the kind data across all Versions is consistent
//
//nolint:gocognit,funlen,gocyclo
func (m *ManifestData) Validate() error {
	type kindData struct {
		kind         string
		plural       string
		resource     string
		scope        string
		conversion   bool
		userReadable bool
		folderScoped bool
		version      string
	}
	hasPreferredVersion := false
	var errs error
	kinds := make(map[string]kindData)
	for _, version := range m.Versions {
		namespacedRoutes := make(map[string]struct{})
		clusterRoutes := make(map[string]struct{})
		if version.Name == m.PreferredVersion {
			hasPreferredVersion = true
		}
		for _, kind := range version.Kinds {
			if kind.Plural == "" {
				errs = multierror.Append(errs, fmt.Errorf("kind '%s' in version '%s' has no plural", kind.Kind, version.Name))
			}
			if kind.Resource == "" {
				errs = multierror.Append(errs, fmt.Errorf("kind '%s' in version '%s' has no resource", kind.Kind, version.Name))
			}
			if kind.Resource != "" {
				// The resource is used as a path segment in the k8s GroupVersionResource URL, so it must be a valid lowercase DNS label
				if msgs := validation.IsDNS1123Label(kind.Resource); len(msgs) > 0 {
					errs = multierror.Append(errs, fmt.Errorf("kind '%s' in version '%s' has an invalid resource '%s': %s", kind.Kind, version.Name, kind.Resource, strings.Join(msgs, "; ")))
				}
			}
			if kind.Scope == "Cluster" {
				clusterRoutes[kind.Resource] = struct{}{}
			} else {
				namespacedRoutes[kind.Resource] = struct{}{}
			}
			if k, ok := kinds[kind.Kind]; !ok {
				k = kindData{
					kind:         kind.Kind,
					plural:       kind.Plural,
					resource:     kind.Resource,
					scope:        kind.Scope,
					conversion:   kind.Conversion,
					userReadable: kind.UserReadable,
					folderScoped: isFolderScoped(kind.FolderScoped),
					version:      version.Name,
				}
				kinds[kind.Kind] = k
			} else {
				if k.plural != kind.Plural {
					errs = multierror.Append(errs, fmt.Errorf("kind '%s' has a different plural in versions '%s' and '%s'", kind.Kind, k.version, version.Name))
				}
				if k.resource != kind.Resource {
					errs = multierror.Append(errs, fmt.Errorf("kind '%s' has a different resource in versions '%s' and '%s'", kind.Kind, k.version, version.Name))
				}
				if k.scope != kind.Scope {
					errs = multierror.Append(errs, fmt.Errorf("kind '%s' has a different scope in versions '%s' and '%s'", kind.Kind, k.version, version.Name))
				}
				if k.conversion != kind.Conversion {
					errs = multierror.Append(errs, fmt.Errorf("kind '%s' conversion does not match in versions '%s' and '%s'", kind.Kind, k.version, version.Name))
				}
				if k.userReadable != kind.UserReadable {
					errs = multierror.Append(errs, fmt.Errorf("kind '%s' has a different userReadable in versions '%s' and '%s'", kind.Kind, k.version, version.Name))
				}
				if k.folderScoped != isFolderScoped(kind.FolderScoped) {
					errs = multierror.Append(errs, fmt.Errorf("kind '%s' has a different folderScoped in versions '%s' and '%s'", kind.Kind, k.version, version.Name))
				}
			}
		}
		for rpath := range version.Routes.Namespaced {
			key := strings.Trim(strings.ToLower(rpath), "/")
			if _, ok := namespacedRoutes[key]; ok {
				errs = multierror.Append(errs, fmt.Errorf("namespaced custom route '%s' conflicts with already-registered kind '%s'", rpath, key))
			}
			if resource, endpoint, ok := reservedKindRoute(key); ok {
				if _, exists := namespacedRoutes[resource]; exists {
					errs = multierror.Append(errs, fmt.Errorf("namespaced custom route '%s' conflicts with reserved '%s' route for kind '%s'", rpath, endpoint, resource))
				}
			}
		}
		for rpath := range version.Routes.Cluster {
			key := strings.Trim(strings.ToLower(rpath), "/")
			if _, ok := clusterRoutes[key]; ok {
				errs = multierror.Append(errs, fmt.Errorf("cluster-scoped custom route '%s' conflicts with already-registered kind '%s'", rpath, key))
			}
			if resource, endpoint, ok := reservedKindRoute(key); ok {
				if _, exists := clusterRoutes[resource]; exists {
					errs = multierror.Append(errs, fmt.Errorf("cluster-scoped custom route '%s' conflicts with reserved '%s' route for kind '%s'", rpath, endpoint, resource))
				}
			}
		}
	}
	// checkRoleBinding adds to `errs` if there are issues with a rolebinding
	// it exists to avoid duplicating this code for each rolebinding
	checkRoleBinding := func(rb string, boundRoles []string) {
		for _, role := range boundRoles {
			role = strings.Trim(role, " ")
			if role == "" {
				continue
			}
			if m.Roles == nil {
				errs = multierror.Append(errs, fmt.Errorf("%s: cannot bind role '%s' as no roles are present in the manifest", rb, role))
				continue
			}

			if _, ok := m.Roles[role]; !ok {
				errs = multierror.Append(errs, fmt.Errorf("%s: cannot bind role '%s' as it is not present in manifest roles", rb, role))
			}
		}
	}
	if m.RoleBindings != nil {
		if len(m.RoleBindings.Viewer) > 0 {
			checkRoleBinding("viewer", m.RoleBindings.Viewer)
		}
		if len(m.RoleBindings.Editor) > 0 {
			checkRoleBinding("editor", m.RoleBindings.Editor)
		}
		if len(m.RoleBindings.Admin) > 0 {
			checkRoleBinding("admin", m.RoleBindings.Admin)
		}
		for k, v := range m.RoleBindings.Additional {
			if len(v) > 0 {
				checkRoleBinding(k, v)
			}
		}
	}
	if !hasPreferredVersion && m.PreferredVersion != "" {
		errs = multierror.Append(errs, fmt.Errorf("unknown preferred version: %q", m.PreferredVersion))
	}
	return multierror.Append(errs, m.validateKindRoutes(), m.validateRoles(), m.validateEmbed()).ErrorOrNil()
}

func (m *ManifestData) validateKindRoutes() error {
	var errs error
	for _, version := range m.Versions {
		for _, kind := range version.Kinds {
			for _, rpath := range slices.Sorted(maps.Keys(kind.Routes)) {
				if sub := firstSegment(rpath); isBuiltinSubresource(sub) {
					errs = multierror.Append(errs, fmt.Errorf("kind %q version %q: custom route %q conflicts with the built-in %q subresource", kind.Kind, version.Name, rpath, strings.ToLower(sub)))
				}
			}
		}
	}
	return errs
}

// validateRoles checks that each role kind is either a kind, or a kind and the subresource one of its custom routes is authorized against.
func (m *ManifestData) validateRoles() error {
	resources := make(map[string]string)
	for _, version := range m.Versions {
		for _, kind := range version.Kinds {
			resources[strings.ToLower(kind.Kind)] = kind.Resource
		}
	}
	routeSubresources, errs := m.routeSubresources()
	for _, name := range slices.Sorted(maps.Keys(m.Roles)) {
		for _, k := range m.Roles[name].Kinds {
			kind, sub, isSub := strings.Cut(k.Kind, "/")
			resource, ok := resources[strings.ToLower(kind)]
			var err error
			switch {
			case isSub && isBuiltinSubresource(sub):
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
	}
	return errs
}

// routeSubresources returns, by resource, the subresources custom routes are authorized against:
// the first path segment of each kind route, or the subresource a route's authz declares.
// It reports declared resources and subresources that contain a slash, as neither can name a real check.
func (m *ManifestData) routeSubresources() (map[string]map[string]bool, error) {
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
		for _, kind := range version.Kinds {
			for _, rpath := range slices.Sorted(maps.Keys(kind.Routes)) {
				visit(fmt.Sprintf("kind %q version %q route %q", kind.Kind, version.Name, rpath), kind.Resource, firstSegment(rpath), kind.Routes[rpath])
			}
		}
		routes := version.Routes //nolint:staticcheck // Routes is deprecated but older manifests still declare routes there
		for _, paths := range []map[string]spec3.PathProps{version.OpenAPI.Paths, routes.Namespaced, routes.Cluster} {
			for _, rpath := range slices.Sorted(maps.Keys(paths)) {
				resource, sub := kindRouteSubresource(rpath)
				visit(fmt.Sprintf("version %q route %q", version.Name, rpath), resource, sub, paths[rpath])
			}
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

// isBuiltinSubresource reports whether sub is served for every kind, so it is neither a custom route nor grantable.
func isBuiltinSubresource(sub string) bool {
	return strings.EqualFold(sub, "status") || strings.EqualFold(sub, "scale")
}

func (m *ManifestData) validateEmbed() error {
	resources := make(map[string]struct{})
	var errs error
	for _, version := range m.Versions {
		for _, kind := range version.Kinds {
			resource := kind.Resource
			resources[resource] = struct{}{}
			if _, ok := m.Embed[resource]; kind.Embed != nil && !ok {
				errs = multierror.Append(errs, fmt.Errorf("kind %q version %q declares embedding fields without embed configuration for resource %q", kind.Kind, version.Name, resource))
			}
			if kind.Embed != nil {
				for _, field := range kind.Embed.Fields {
					if field.Path == "" {
						errs = multierror.Append(errs, fmt.Errorf("kind %q version %q embed field %q requires a path", kind.Kind, version.Name, field.Name))
					}
				}
			}
		}
	}
	for _, resource := range slices.Sorted(maps.Keys(m.Embed)) {
		if _, ok := resources[resource]; !ok {
			errs = multierror.Append(errs, fmt.Errorf("embed configuration references unknown resource %q", resource))
		}
		if m.Embed[resource].ReembedVersion <= 0 {
			errs = multierror.Append(errs, fmt.Errorf("embed reembedVersion for resource %q must be greater than zero", resource))
		}
	}
	return errs
}

func reservedKindRoute(route string) (resource, endpoint string, ok bool) {
	// These paths remain reserved for kinds that opt out of the built-in endpoints.
	// Opting out controls which endpoints are served; it does not make their paths
	// available for custom routes. status and scale are built-in subresources.
	for _, endpoint = range []string{"search", "trash", "search/hybrid", "status", "scale"} {
		suffix := "/" + endpoint
		if before, ok0 := strings.CutSuffix(route, suffix); ok0 {
			resource = before
			return resource, endpoint, resource != ""
		}
	}
	return "", "", false
}

// Kinds returns a list of ManifestKinds parsed from Versions, for compatibility with kind-centric usage
//
// Deprecated: this exists to support current workflows, and should not be used for new ones.
func (m *ManifestData) Kinds() []ManifestKind {
	kinds := make(map[string]ManifestKind)
	for _, version := range m.Versions {
		for _, kind := range version.Kinds {
			k, ok := kinds[kind.Kind]
			if !ok {
				k = ManifestKind{
					Kind:         kind.Kind,
					Plural:       kind.Plural,
					Resource:     kind.Resource,
					Scope:        kind.Scope,
					Conversion:   kind.Conversion,
					UserReadable: kind.UserReadable,
					FolderScoped: kind.FolderScoped,
					Versions:     make([]ManifestKindVersion, 0),
				}
			}
			k.Versions = append(k.Versions, ManifestKindVersion{
				ManifestVersionKind: kind,
				VersionName:         version.Name,
			})
			kinds[kind.Kind] = k
		}
	}
	k := make([]ManifestKind, 0, len(kinds))
	for _, kind := range kinds {
		k = append(k, kind)
	}
	return k
}

// ManifestKind is the manifest for a particular kind, including its Kind, Scope, and Versions.
// The values for Kind, Plural, Scope, and Conversion are hoisted up from their namesakes in Versions entries
//
// Deprecated: this is used only for the deprecated method ManifestData.Kinds()
type ManifestKind struct {
	// Kind is the name of the kind
	Kind string `json:"kind" yaml:"kind"`
	// Scope if the scope of the kind, typically restricted to "Namespaced" or "Cluster"
	Scope string `json:"scope" yaml:"scope"`
	// Plural is the capitalized, human readable plural of the kind
	Plural string `json:"plural" yaml:"plural"`
	// Resource is the lowercase plural used in the k8s GroupVersionResource URL
	Resource string `json:"resource" yaml:"resource"`
	// Versions is the set of versions for the kind. This list should be ordered as a series of progressively later versions.
	Versions []ManifestKindVersion `json:"versions" yaml:"versions"`
	// Conversion is true if the app has a conversion capability for this kind
	Conversion bool `json:"conversion" yaml:"conversion"`
	// UserReadable is true when end users may get/list this cluster-scoped kind.
	UserReadable bool `json:"userReadable" yaml:"userReadable"`
	// FolderScoped declares whether resources of this namespaced kind are scoped to folders.
	// A nil value defaults to true (folder-scoped). Ignored for cluster-scoped kinds.
	FolderScoped *bool `json:"folderScoped,omitempty" yaml:"folderScoped,omitempty"`
}

// ManifestKindVersion is an extension on ManifestVersionKind that adds the version name
//
// Deprecated: this type if used only as part of the deprecated method ManifestData.Kinds()
type ManifestKindVersion struct {
	ManifestVersionKind `json:",inline" yaml:",inline"`
	VersionName         string `json:"versionName" yaml:"versionName"`
}

type ManifestVersion struct {
	// Name is the version name string, such as "v1" or "v1alpha1"
	Name string `json:"name" yaml:"name"`
	// Served dictates whether this version is served by the API server.
	// A version cannot be removed from a manifest until it is no longer served.
	Served bool `json:"served" yaml:"served"`
	// Kinds is a list of all the kinds served in this version.
	// Generally, kinds should exist in each version unless they have been deprecated (and no longer exist in a newer version)
	// or newly added (and didn't exist for older versions).
	Kinds []ManifestVersionKind `json:"kinds" yaml:"kinds"`
	// Routes is a map of path patterns to custom routes for this version.
	// Routes should not conflict with the plural name of any kinds for this version.
	//
	// Deprecated: this information is also represented in the OpenAPI paths
	Routes ManifestVersionRoutes `json:"routes,omitzero" yaml:"routes,omitzero"`
	// Defines the non-kind CRUD routes and any additional required schemas
	OpenAPI ManifestVersionOpenAPI `json:"openapi,omitzero" yaml:"openapi,omitzero"`
}

type ManifestVersionOpenAPI struct {
	// Paths are relative to the version
	// They do NOT include /apis/{group}/{version}
	Paths map[string]spec3.PathProps `json:"paths,omitempty,omitzero" yaml:"paths,omitempty,omitzero"`
	// Additional schemas and responses referenced by the above paths
	Components ManifestVersionOpenAPIComponents `json:"components,omitzero" yaml:"components,omitzero"`
}

type ManifestVersionOpenAPIComponents struct {
	// Schemas holds reusable Schema Objects
	Schemas map[string]spec.Schema `json:"schemas,omitempty" yaml:"schemas,omitempty"`

	// Responses holds reusable Responses Objects
	Responses map[string]*spec3.Response `json:"responses,omitempty" yaml:"responses,omitempty"`

	// Examples holds reusable Example objects
	Examples map[string]*spec3.Example `json:"examples,omitempty" yaml:"examples,omitempty"`
}

// IsZero reports whether there are no paths or reusable components.
func (o ManifestVersionOpenAPI) IsZero() bool {
	return len(o.Paths) == 0 && o.Components.IsZero()
}

// IsZero reports whether there are no reusable schemas, responses, or examples.
func (c ManifestVersionOpenAPIComponents) IsZero() bool {
	return len(c.Schemas) == 0 && len(c.Responses) == 0 && len(c.Examples) == 0
}

// Deprecated: routes now live in ManifestVersion#openapi
type ManifestVersionRoutes struct {
	Namespaced map[string]spec3.PathProps `json:"namespaced,omitempty" yaml:"namespaced,omitempty"`
	Cluster    map[string]spec3.PathProps `json:"cluster,omitempty" yaml:"cluster,omitempty"`
	// Schemas is the map of #/components/schemas references used by requests and responses in Namespaced and Cluster.
	Schemas map[string]spec.Schema `json:"schemas,omitempty" yaml:"schemas,omitempty"`
}

// IsZero reports whether there are no defined routes
func (r ManifestVersionRoutes) IsZero() bool {
	return len(r.Namespaced) == 0 && len(r.Cluster) == 0 && len(r.Schemas) == 0
}

// defaultKindResource returns the Resource used for manifests written before Resource was a required field.
func defaultKindResource(plural string) string {
	return strings.ToLower(plural)
}

// defaultKindResources fills in Resource with the lowercased Plural for every kind that has none.
// The versions and kinds slices are copied before being modified, so callers' data is untouched.
func (m *ManifestData) defaultKindResources() {
	versions := make([]ManifestVersion, len(m.Versions))
	copy(versions, m.Versions)
	for i := range versions {
		kinds := make([]ManifestVersionKind, len(versions[i].Kinds))
		copy(kinds, versions[i].Kinds)
		for j := range kinds {
			if kinds[j].Resource == "" {
				kinds[j].Resource = defaultKindResource(kinds[j].Plural)
			}
		}
		versions[i].Kinds = kinds
	}
	m.Versions = versions
}

// UnmarshalJSON decodes a ManifestVersionKind, defaulting Resource to the lowercased Plural when it is absent
// so that manifests written before Resource existed keep working.
func (m *ManifestVersionKind) UnmarshalJSON(data []byte) error {
	type plain ManifestVersionKind
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if p.Resource == "" {
		p.Resource = defaultKindResource(p.Plural)
	}
	*m = ManifestVersionKind(p)
	return nil
}

// ManifestVersionKind contains details for a version of a kind in a Manifest
type ManifestVersionKind struct {
	// Kind is the name of the kind. This should begin with a capital letter and be CamelCased
	Kind string `json:"kind" yaml:"kind"`
	// Plural is the capitalized, human readable plural version of `kind` (e.g. "Issues"). Plural is required.
	Plural string `json:"plural" yaml:"plural"`
	// Resource is the all-lowercase plural used as the resource in the k8s GroupVersionResource URL (e.g. "issues").
	// When loading from JSON or an embedded manifest, an empty Resource defaults to the lowercased Plural.
	// Validate still requires it to be set, so a hand-built ManifestData must set it explicitly.
	Resource string `json:"resource" yaml:"resource"`
	// Scope dictates the scope of the kind. This field must be the same for all versions of the kind.
	// Different values will result in an error or undefined behavior.
	Scope string `json:"scope" yaml:"scope"`
	// UserReadable declares that end users may get/list this kind when it is cluster-scoped.
	// Ignored for namespaced kinds. Must match across all versions of the same kind.
	UserReadable bool `json:"userReadable,omitempty" yaml:"userReadable,omitempty"`
	// FolderScoped declares whether resources of this kind are scoped to folders.
	// It is only meaningful for namespaced kinds and is ignored for cluster-scoped kinds.
	// A nil value defaults to true (folder-scoped). Set it to a pointer to false to opt out
	// of folder support. Must match across all versions of the same kind.
	FolderScoped *bool `json:"folderScoped,omitempty" yaml:"folderScoped,omitempty"`
	// Admission is the collection of admission capabilities for this version.
	// If nil, no admission capabilities exist for the version.
	Admission *AdmissionCapabilities `json:"admission,omitempty" yaml:"admission,omitempty"`
	// Schema is the schema of this version, as an OpenAPI document.
	// This is currently an `any` type as implementation is incomplete.
	Schema *VersionSchema `json:"schema,omitempty" yaml:"schema,omitempty"`
	// SecureValues describes the secure values used by this kind.
	SecureValues []ManifestVersionKindSecureValue `json:"secure,omitempty" yaml:"secure,omitempty"`
	// SelectableFields are the set of JSON paths in the schema which can be used as field selectors
	SelectableFields []string `json:"selectableFields,omitempty" yaml:"selectableFields,omitempty"`
	// Routes is a map of path patterns to custom routes for this kind to be used as custom subresource routes.
	Routes map[string]spec3.PathProps `json:"routes,omitempty" yaml:"routes,omitempty"`
	// Conversion indicates whether this kind supports custom conversion behavior exposed by the Convert method in the App.
	// It may not prevent automatic conversion behavior between versions of the kind when set to false
	// (for example, CRDs will always support simple conversion, and this flag enables webhook conversion).
	// This field should be the same for all versions of the kind. Different values will result in an error or undefined behavior.
	Conversion bool `json:"conversion" yaml:"conversion"`

	AdditionalPrinterColumns []ManifestVersionKindAdditionalPrinterColumn `json:"additionalPrinterColumns,omitempty" yaml:"additionalPrinterColumns,omitempty"`
	// SearchFields are the fields exposed for search indexing and querying.
	SearchFields []ManifestVersionKindSearchField `json:"searchFields,omitempty" yaml:"searchFields,omitempty"`
	// Storage declares storage-related behavior for this kind.
	Storage *ManifestVersionKindStorage `json:"storage,omitempty" yaml:"storage,omitempty"`
	// FixedNames are names of objects of this kind that are never stored: the app
	// answers requests for them itself. A route at exactly <plural>/<name> is
	// allowed for each, which would otherwise be rejected for shadowing the
	// kind's own resource.
	FixedNames []string `json:"fixedNames,omitempty" yaml:"fixedNames,omitempty"`
	// NamingStrategy declares what the name of an object of this kind means, and that access to
	// the object follows from it. A nil value means access does not follow from the name.
	NamingStrategy *ManifestKindNamingStrategy `json:"namingStrategy,omitempty" yaml:"namingStrategy,omitempty"`
	// Search declares which search endpoints are served for this kind.
	// A nil value, or a nil field within it, means the endpoint takes its default.
	Search *ManifestVersionKindSearch `json:"search,omitempty" yaml:"search,omitempty"`
	// Embed defines the embedding document independently of search fields.
	Embed *ManifestVersionKindEmbed `json:"embed,omitempty" yaml:"embed,omitempty"`
	// Extensions declares how other Grafana features, such as provisioning and user interfaces, treat this kind.
	Extensions *ManifestVersionKindExtensions `json:"extensions,omitempty" yaml:"extensions,omitempty"`
}

// ManifestVersionKindSecureValue describes a secure value used by a kind.
type ManifestVersionKindSecureValue struct {
	// Key is the key used in the secure value map. "*" accepts any key.
	Key string `json:"key" yaml:"key"`
	// Description explains how the secure value is used and where it should come from.
	// This text is intended to be exposed in the OpenAPI schema.
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

// ManifestVersionKindStorage declares storage-related behavior for a kind.
type ManifestVersionKindStorage struct {
	// ListKeys controls whether the kind serves generic list-keys endpoints. Nil defaults to true.
	ListKeys *bool `json:"listKeys,omitempty" yaml:"listKeys,omitempty"`
}

// ManifestVersionKindSearch declares which search endpoints are served for a kind.
// Each field is a pointer so that an unset value can keep the endpoint's default.
// The /search, /trash, and /search/hybrid paths remain reserved for the kind when endpoints are disabled.
type ManifestVersionKindSearch struct {
	// Endpoint declares whether the kind serves the /search endpoint. A nil value defaults to true.
	Endpoint *bool `json:"endpoint,omitempty" yaml:"endpoint,omitempty"`
	// Trash declares whether the kind serves the /trash endpoint. A nil value defaults to true.
	Trash *bool `json:"trash,omitempty" yaml:"trash,omitempty"`
	// Hybrid declares whether the kind serves the /search/hybrid endpoint. A nil value
	// defaults to false: serving it requires embeddings for the kind, so kinds opt in
	// rather than out.
	Hybrid *bool `json:"hybrid,omitempty" yaml:"hybrid,omitempty"`
	// Global declares whether the kind is included in the namespace-wide search index.
	// A nil value defaults to false: each kind must check how its documents are
	// authorized before they can be returned next to other kinds.
	Global *bool `json:"global,omitempty" yaml:"global,omitempty"`
}

// ManifestVersionKindEmbed defines the embedding document independently of search fields.
// Kinds with a custom embedding builder omit this configuration.
type ManifestVersionKindEmbed struct {
	// Fields supplies inputs, in declaration order, used only to generate the text to be embedded.
	// Declaring an embedding field does not enable filtering embeddings by that field.
	Fields []ManifestVersionKindEmbedField `json:"fields" yaml:"fields"`
}

// ManifestVersionKindExtensions declares how other Grafana features treat a kind.
// TODO: keep untyped keys for app-defined extensions, such as "kgatlas.ext.grafana.app".
type ManifestVersionKindExtensions struct {
	// Provisioning declares whether provisioning (Git Sync) manages this kind.
	Provisioning *ManifestVersionKindProvisioning `json:"provisioning,omitempty" yaml:"provisioning,omitempty"`
	// UI declares how user interfaces display this kind.
	UI *ManifestVersionKindUI `json:"ui,omitempty" yaml:"ui,omitempty"`
}

// ManifestVersionKindProvisioning declares whether provisioning (Git Sync) manages a kind.
type ManifestVersionKindProvisioning struct {
	// Enabled declares whether provisioning manages resources of this kind. A nil value defaults to true.
	Enabled *bool `json:"enabled,omitempty" yaml:"enabled,omitempty"`
}

// ManifestVersionKindUI declares how user interfaces display a kind.
type ManifestVersionKindUI struct {
	// Icon is the name of a Grafana UI icon for the kind.
	Icon string `json:"icon,omitempty" yaml:"icon,omitempty"`
	// Route is the path of the page of one resource, such as "/a/my-app/widgets/{name}".
	// User interfaces replace {name} with the name of the resource.
	Route string `json:"route,omitempty" yaml:"route,omitempty"`
	// CreateRoute is the path of the page that creates a resource of the kind, such as "/a/my-app/widgets/new".
	CreateRoute string `json:"createRoute,omitempty" yaml:"createRoute,omitempty"`
	// Label is the English name of the kind as it reads inside a sentence, such as "widget".
	// Without it, user interfaces use Kind in lower case.
	Label string `json:"label,omitempty" yaml:"label,omitempty"`
	// LabelPlural is the plural of Label, such as "widgets". Without it, user interfaces use Plural.
	LabelPlural string `json:"labelPlural,omitempty" yaml:"labelPlural,omitempty"`
}

// ManifestVersionKindEmbedField supplies text for the embedding document without exposing a search field.
type ManifestVersionKindEmbedField struct {
	// Name labels this input in the embedding document.
	Name string `json:"name" yaml:"name"`
	// Path supplies a string or string array from the resource and must not be empty.
	Path string `json:"path" yaml:"path"`
}

// NamingStrategyModeOwner is the naming strategy of a kind whose objects are named for their owner.
const NamingStrategyModeOwner = "owner"

// ManifestVersionKindNamingStrategy declares what the name of an object of a kind means. Mode says
// which strategy it is, and the field of that mode holds its settings.
type ManifestKindNamingStrategy struct {
	// Mode is the strategy. The only one so far is NamingStrategyModeOwner.
	Mode string `json:"mode" yaml:"mode"`
	// Owner is set when Mode is NamingStrategyModeOwner.
	Owner *ManifestKindNamingStrategyOwner `json:"owner,omitempty" yaml:"owner,omitempty"`
}

// ManifestKindNamingStrategyOwner is the naming strategy of a kind whose objects are named
// for their owner (see resource.OwnerReference): user-<id>, team-<id> or namespace.
type ManifestKindNamingStrategyOwner struct {
	// Owners are the kinds of owner a name can have.
	// A name that does not parse as one of them is not accessible, except the kind's FixedNames.
	Owners []sdkresource.Owner `json:"owners" yaml:"owners"`
	// AllowOrgAdmin lets an org admin do anything to the kind, whoever owns the object.
	AllowOrgAdmin bool `json:"allowOrgAdmin,omitempty" yaml:"allowOrgAdmin,omitempty"`
}

// HasFixedName reports whether name is one of the kind's fixed names.
func (m *ManifestVersionKind) HasFixedName(name string) bool {
	return slices.Contains(m.FixedNames, name)
}

// HasListKeysEndpoint reports whether the kind serves generic list-keys endpoints.
// Kinds serve them unless they explicitly opt out.
func (m *ManifestVersionKind) HasListKeysEndpoint() bool {
	return m.Storage == nil || m.Storage.ListKeys == nil || *m.Storage.ListKeys
}

// HasSearchEndpoint reports whether the kind serves the /search endpoint.
// Kinds serve it unless they explicitly opt out.
func (m *ManifestVersionKind) HasSearchEndpoint() bool {
	return m.Search == nil || m.Search.Endpoint == nil || *m.Search.Endpoint
}

// HasTrashEndpoint reports whether the kind serves the /trash endpoint.
// Kinds serve it unless they explicitly opt out.
func (m *ManifestVersionKind) HasTrashEndpoint() bool {
	return m.Search == nil || m.Search.Trash == nil || *m.Search.Trash
}

// HasHybridEndpoint reports whether the kind serves the /search/hybrid endpoint.
// Kinds do not serve it unless they explicitly opt in, the reverse of the other two:
// it needs embeddings for the kind, which are neither free nor automatic.
func (m *ManifestVersionKind) HasHybridEndpoint() bool {
	return m.Search != nil && m.Search.Hybrid != nil && *m.Search.Hybrid
}

// InGlobalSearchIndex reports whether the kind is included in the namespace-wide search index.
// Kinds are not included unless they explicitly opt in.
func (m *ManifestVersionKind) InGlobalSearchIndex() bool {
	return m.Search != nil && m.Search.Global != nil && *m.Search.Global
}

// IsProvisionable reports whether provisioning (Git Sync) manages the kind.
// Kinds are provisionable unless they explicitly opt out.
func (m *ManifestVersionKind) IsProvisionable() bool {
	return m.Extensions == nil || m.Extensions.Provisioning == nil ||
		m.Extensions.Provisioning.Enabled == nil || *m.Extensions.Provisioning.Enabled
}

// isFolderScoped returns the effective folderScoped value for a kind, treating a nil pointer
// as the default of true (folder-scoped).
func isFolderScoped(folderScoped *bool) bool {
	return folderScoped == nil || *folderScoped
}

// Subresources returns a list of all (stored) subresources for the kind.
// The list of subresources will not include "spec", "secure" or "metadata" as they are not subresources.
// Routes for the kind (subresource routes) will also not be included, as they are not stored.
//
//nolint:goconst
func (m *ManifestVersionKind) Subresources() []string {
	if m.Schema == nil {
		return []string{}
	}
	mp := m.Schema.AsOpenAPI3SchemasMap()
	k, ok := mp[m.Kind]
	if !ok {
		return []string{}
	}
	cast, ok := k.(map[string]any)
	if !ok {
		return []string{}
	}
	props, ok := cast["properties"]
	if !ok {
		return []string{}
	}
	cast, ok = props.(map[string]any)
	if !ok {
		return []string{}
	}
	subresources := make([]string, 0)
	for k := range cast {
		if k == "spec" || k == "metadata" || k == "apiVersion" || k == "kind" || k == "secure" {
			continue
		}
		subresources = append(subresources, k)
	}
	return subresources
}

type ManifestVersionKindAdditionalPrinterColumn struct {
	// name is a human readable name for the column.
	Name string `json:"name"`
	// type is an OpenAPI type definition for this column.
	// See https://github.com/OAI/OpenAPI-Specification/blob/master/versions/2.0.md#data-types for details.
	Type string `json:"type"`
	// format is an optional OpenAPI type definition for this column. The 'name' format is applied
	// to the primary identifier column to assist in clients identifying column is the resource name.
	// See https://github.com/OAI/OpenAPI-Specification/blob/master/versions/2.0.md#data-types for details.
	Format string `json:"format,omitempty"`
	// description is a human readable description of this column.
	Description string `json:"description,omitempty"`
	// priority is an integer defining the relative importance of this column compared to others. Lower
	// numbers are considered higher priority. Columns that may be omitted in limited space scenarios
	// should be given a priority greater than 0.
	Priority *int32 `json:"priority,omitempty"`
	// jsonPath is a simple JSON path (i.e. with array notation) which is evaluated against
	// each custom resource to produce the value for this column.
	JSONPath string `json:"jsonPath"`
}

type ManifestVersionKindSearchField struct {
	// Name is the field name as it appears in search documents and queries.
	Name string `json:"name" yaml:"name"`
	// Path is the JSON path within the resource that supplies this field's value
	// (for example "spec.email"). When empty, the field is populated by a custom
	// document builder rather than read directly from the resource.
	Path string `json:"path,omitempty" yaml:"path,omitempty"`
	// Type is the value type of the field. One of: string, int64, double, boolean, date.
	Type string `json:"type" yaml:"type"`
	// Array indicates that the field holds a list of values of the given type.
	Array bool `json:"array,omitempty" yaml:"array,omitempty"`
	// Capabilities lists what the field can be used for at query time, such as
	// filtering, full-text search, sorting, or faceting.
	Capabilities []string `json:"capabilities" yaml:"capabilities"`
	// EmitZeroIfAbsent indexes the type's zero value when Path resolves to nothing,
	// so sort and range queries see every document. Without it, a document missing
	// the path omits the field entirely.
	EmitZeroIfAbsent bool `json:"emitZeroIfAbsent,omitempty" yaml:"emitZeroIfAbsent,omitempty"`
	// Description is a human readable description of the field.
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

// ParsedCRDSchemaKindName is the placeholder schema name a VersionSchema uses for a kind parsed from
// CRD-shaped data, whose kind name is not known yet. Converters treat it as the kind schema.
const ParsedCRDSchemaKindName = "__KIND__"

// AdmissionCapabilities is the collection of admission capabilities of a kind
type AdmissionCapabilities struct {
	// Validation contains the validation capability details. If nil, the kind does not have a validation capability.
	Validation *ValidationCapability `json:"validation,omitempty" yaml:"validation,omitempty"`
	// Mutation contains the mutation capability details. If nil, the kind does not have a mutation capability.
	Mutation *MutationCapability `json:"mutation,omitempty" yaml:"mutation,omitempty"`
}

// SupportsAnyValidation returns true if the list of operations for validation is not empty.
// This is a convenience method to avoid having to make several nil and length checks.
func (c AdmissionCapabilities) SupportsAnyValidation() bool {
	if c.Validation == nil {
		return false
	}
	return len(c.Validation.Operations) > 0
}

// SupportsAnyMutation returns true if the list of operations for mutation is not empty.
// This is a convenience method to avoid having to make several nil and length checks.
func (c AdmissionCapabilities) SupportsAnyMutation() bool {
	if c.Mutation == nil {
		return false
	}
	return len(c.Mutation.Operations) > 0
}

// ValidationCapability is the details of a validation capability for a kind's admission control
type ValidationCapability struct {
	// Operations is the list of operations that the validation capability is used for.
	// If this list if empty or nil, this is equivalent to the app having no validation capability.
	Operations []AdmissionOperation `json:"operations,omitempty" yaml:"operations,omitempty"`
}

// MutationCapability is the details of a mutation capability for a kind's admission control
type MutationCapability struct {
	// Operations is the list of operations that the mutation capability is used for.
	// If this list if empty or nil, this is equivalent to the app having no mutation capability.
	Operations []AdmissionOperation `json:"operations,omitempty" yaml:"operations,omitempty"`
}

type AdmissionOperation string

const (
	AdmissionOperationAny     AdmissionOperation = "*"
	AdmissionOperationCreate  AdmissionOperation = "CREATE"
	AdmissionOperationUpdate  AdmissionOperation = "UPDATE"
	AdmissionOperationDelete  AdmissionOperation = "DELETE"
	AdmissionOperationConnect AdmissionOperation = "CONNECT"
)

// Permissions are the permissions an app needs on kinds it does not own.
type Permissions struct {
	// AccessKinds are granted to the app's own identity, and delegated on tokens
	// issued on behalf of a caller.
	AccessKinds []KindPermission `json:"accessKinds,omitempty" yaml:"accessKinds,omitempty"`
	// DelegatedAccessKinds are delegated on tokens issued on behalf of a caller only,
	// where they narrow what the caller may do. They are never granted to the app's own identity.
	DelegatedAccessKinds []KindPermission `json:"delegatedAccessKinds,omitempty" yaml:"delegatedAccessKinds,omitempty"`
}

type KindPermissionAction string

type KindPermission struct {
	Group    string                 `json:"group" yaml:"group"`
	Resource string                 `json:"resource" yaml:"resource"`
	Actions  []KindPermissionAction `json:"actions,omitempty" yaml:"actions,omitempty"`
}

// ManifestOperatorInfo contains information on the app's Operator deployment (if a deployment exists).
// This is primarily used to specify the location of webhook endpoints for the app.
type ManifestOperatorInfo struct {
	URL      string                             `json:"url" yaml:"url"`
	Webhooks *ManifestOperatorWebhookProperties `json:"webhooks,omitempty" yaml:"webhooks,omitempty"`
}

// ManifestOperatorWebhookProperties contains information on webhook paths for an app's operator deployment.
type ManifestOperatorWebhookProperties struct {
	ConversionPath string `json:"conversionPath" yaml:"conversionPath"`
	ValidationPath string `json:"validationPath" yaml:"validationPath"`
	MutationPath   string `json:"mutationPath" yaml:"mutationPath"`
}

// ManifestRole describes a role used in the ManifestData Roles map.
// A ManifestRole consists of a PermissionSet (such as "editor") and a set of versions with kinds to apply that permission set to.
type ManifestRole struct {
	Title       string             `json:"title" yaml:"title"`
	Description string             `json:"description" yaml:"description"`
	Kinds       []ManifestRoleKind `json:"kinds" yaml:"kinds"`
	// Routes is a list of route names to match.
	// To match the same route in multiple versions, it should share the same name.
	Routes []string `json:"routes" yaml:"routes"`
}

// ManifestRoleKind is an association between a kind and a set of permissions
type ManifestRoleKind struct {
	// Kind is the kind name
	Kind string `json:"kind" yaml:"kind"`
	// Verbs is a list of kubernetes verbs (get, list, watch, create, update, patch, delete, deletecollection).
	// It is mutually exclusive with PermissionSet
	Verbs []string `json:"verbs,omitempty" yaml:"verbs,omitempty"`
	// PermissionSet is a permission set (viewer, editor, admin) to associate with the kind.
	// It is mutually exclusive with Verbs
	PermissionSet *string `json:"permissionSet,omitempty" yaml:"permissionSet,omitempty"`
}

// ManifestRoleBindings is the set of RoleBindings for ManifestData.RoleBindings.
// It binds a grafana group to one or more roles as described by ManifestData.Roles (or other role strings defined by other apps).
type ManifestRoleBindings struct {
	// Viewer sets the role(s) granted to users in the "viewer" group
	Viewer []string `json:"viewer" yaml:"viewer"`
	// Editor sets the role(s) granted to users in the "editor" group
	Editor []string `json:"editor" yaml:"editor"`
	// Admin sets the role(s) granted to users in the "admin" group
	Admin []string `json:"admin" yaml:"admin"`
	// Additional is a map of additional group strings to their associated roles
	Additional map[string][]string `json:"additional,omitempty" yaml:"additional,omitempty"`
}

// VersionSchemaFromMap accepts an OpenAPI-shaped map[string]any, where the contents of the map are either a full openAPI document
// with a components.schemas section, or just the components.schemas section of an openAPI document.
// The schemas must contain a schema with a name which matches the kindName provided.
func VersionSchemaFromMap(openAPISchema map[string]any, kindName string) (*VersionSchema, error) {
	vs := &VersionSchema{
		raw: openAPISchema,
	}
	err := vs.fixRaw()
	// replace ParsedCRDSchemaKindName with the kindName
	if _, ok := vs.raw[ParsedCRDSchemaKindName]; ok {
		vs.raw[kindName] = vs.raw[ParsedCRDSchemaKindName]
		delete(vs.raw, ParsedCRDSchemaKindName)
	}
	if _, ok := vs.raw[kindName]; !ok && len(vs.raw) > 0 {
		return nil, fmt.Errorf("kind %q not found in map openAPI components", kindName)
	}
	return vs, err
}

// VersionSchema represents the schema of a KindVersion in a Manifest.
// It allows retrieval of the schema in a variety of ways, and can be unmarshaled from a CRD's version schema,
// an OpenAPI document for a kind, or from just the schemas component of an openAPI document.
// It marshals to the schemas component of an openAPI document.
// A Manifest VersionSchema does not contain a metadata object, as that is consistent between every app platform kind.
// This is modeled after kubernetes' behavior for describing a CRD schema.
type VersionSchema struct {
	// raw is the openAPI components.schemas section of an openAPI document, represented as a map[string]any
	raw map[string]any
}

func (v *VersionSchema) UnmarshalJSON(data []byte) error {
	v.raw = make(map[string]any)
	err := json.Unmarshal(data, &v.raw)
	if err != nil {
		return err
	}
	return v.fixRaw()
}

func (v *VersionSchema) MarshalJSON() ([]byte, error) {
	return json.Marshal(v.raw)
}

func (v *VersionSchema) UnmarshalYAML(unmarshal func(any) error) error {
	v.raw = make(map[string]any)
	err := unmarshal(&v.raw)
	if err != nil {
		return err
	}
	return v.fixRaw()
}

func (v *VersionSchema) MarshalYAML() (any, error) {
	// MarshalYAML needs to return an object to the marshaler, not bytes like MarshalJSON
	return v.raw, nil
}

// fixRaw turns a full OpenAPI document map[string]any in raw into a set of schemas (if required)
// nolint:gocognit,funlen
func (v *VersionSchema) fixRaw() error {
	if components, ok := v.raw["components"]; ok {
		cast, ok := components.(map[string]any)
		if !ok {
			return errors.New("'components' in an OpenAPI document must be an object")
		}
		s, ok := cast["schemas"]
		if !ok {
			v.raw = make(map[string]any)
			return nil
		}
		schemas, ok := s.(map[string]any)
		if !ok {
			return errors.New("'components.schemas' in an OpenAPI document must be an object")
		}
		v.raw = schemas
		return nil
	}

	// TODO: should we even accept CRD-shaped data when unmarshaling?
	// The process for working with the manifest should go through one of the versioned types first, which
	// will always use OpenAPI, and not call unmarshal directly.
	if _, ok := v.raw["openAPIV3Schema"]; ok {
		// CRD-like schema, we have to convert this into a set of "components",
		// but we don't know the object name. In this case, we use "KIND" as the name,
		// which can be corrected later if necessary.
		oapi, ok := v.raw["openAPIV3Schema"].(map[string]any)
		if !ok {
			return errors.New("'openAPIV3Schema' must be an object")
		}
		props, ok := oapi["properties"]
		if !ok {
			return errors.New("'openAPIV3Schema' must contain properties")
		}
		castProps, ok := props.(map[string]any)
		if !ok {
			return errors.New("'openAPIV3Schema' properties must be an object")
		}
		m := make(map[string]any)
		maps.Copy(m, castProps)
		v.raw = map[string]any{
			ParsedCRDSchemaKindName: map[string]any{
				"properties": m,
				"type":       "object",
			},
		}
		return nil
	}

	// There's another way something might be CRD-shaped, and that's the contents of openAPIV3Schema.properties
	// If the map contains `spec`, and none of the root objects have a `spec` property that references it,
	// we can make the assumption that this is actually a CRD-shaped-object
	if _, ok := v.raw["spec"]; ok {
		for k, v := range v.raw {
			if k == "spec" {
				continue
			}
			cast, ok := v.(map[string]any)
			if !ok {
				continue
			}
			props, ok := cast["properties"]
			if !ok {
				continue
			}
			cast, ok = props.(map[string]any)
			if !ok {
				continue
			}
			spc, ok := cast["spec"]
			if !ok {
				continue
			}
			cast, ok = spc.(map[string]any)
			if !ok {
				continue
			}
			if ref, ok := cast["$ref"]; ok {
				if cr, ok := ref.(string); ok && len(cr) > 5 && cr[len(cr)-5:] == "/spec" {
					return nil // spec is referenced by another object's `spec`, this isn't a CRD
				}
			}
		}
		// This seems to be CRD-shaped, handle it like a CRD
		kind := make(map[string]any)
		props := make(map[string]any)
		root := make(map[string]any)
		kind["properties"] = props
		kind["type"] = "object"
		for k, v := range v.raw {
			// If the field starts with #, it's a definition, lift it out of the object
			if len(k) > 1 && k[0] == '#' {
				root[k] = v
				continue
			}
			props[k] = v
		}
		v.raw = map[string]any{
			ParsedCRDSchemaKindName: kind,
		}
		maps.Copy(v.raw, root)
	}
	return nil
}

// AsOpenAPI3SchemasMap returns the schema as a map[string]any version of an openAPI components.schemas section
func (v *VersionSchema) AsOpenAPI3SchemasMap() map[string]any {
	return v.raw
}

// KubeOpenAPIReferenceReplacerFunc is used to prefix references in a schema, so that they won't conflict
// with other references in the set of all schemas for a version. It will update a reference key to be
// <pkgPrefix>.<kind><ref>
func KubeOpenAPIReferenceReplacerFunc(pkgPrefix string, gvk schema.GroupVersionKind) func(string) string {
	return func(k string) string {
		ucK := strings.ToUpper(k)
		if len(k) > 1 {
			ucK = strings.ToUpper(k[:1]) + k[1:]
		}
		return fmt.Sprintf("%s.%s%s", pkgPrefix, gvk.Kind, ucK)
	}
}

// SecureValuesOpenAPISchema describes an optional map of inline secure values.
// Only manifest-declared keys are allowed unless a "*" entry enables arbitrary keys.
func SecureValuesOpenAPISchema(values []ManifestVersionKindSecureValue) spec.Schema {
	return secureValuesOpenAPISchema(values, func() spec.Schema {
		return sdkresource.InlineSecureValue{}.OpenAPIDefinition().Schema
	})
}

// SecureValuesOpenAPISchemaWithReference describes secure values using a shared value schema.
// The caller must include the referenced definition in the OpenAPI document.
func SecureValuesOpenAPISchemaWithReference(values []ManifestVersionKindSecureValue, ref spec.Ref) spec.Schema {
	return secureValuesOpenAPISchema(values, func() spec.Schema {
		return spec.Schema{Ref: ref}
	})
}

func secureValuesOpenAPISchema(values []ManifestVersionKindSecureValue, newValueSchema func() spec.Schema) spec.Schema {
	additional := &spec.SchemaOrBool{Allows: false}
	properties := make(map[string]spec.Schema, len(values))
	for _, value := range values {
		valueSchema := newValueSchema()
		if value.Description != "" && valueSchema.Ref.String() != "" {
			valueSchema = spec.Schema{AllOf: []spec.Schema{valueSchema}}
		}
		valueSchema.Description = value.Description
		if value.Key == "*" {
			additional = &spec.SchemaOrBool{Allows: true, Schema: &valueSchema}
			continue
		}
		properties[value.Key] = valueSchema
	}
	return spec.Schema{
		Type: []string{"object"}, Properties: properties,
		AdditionalProperties: additional}
}
