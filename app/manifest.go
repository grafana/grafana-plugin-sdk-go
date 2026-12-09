package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/hashicorp/go-multierror"
	"gopkg.in/yaml.v3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/kube-openapi/pkg/common"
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

const parsedCRDSchemaKindName = "__KIND__"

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
	// replace parsedCRDSchemaKindName with the kindName
	if _, ok := vs.raw[parsedCRDSchemaKindName]; ok {
		vs.raw[kindName] = vs.raw[parsedCRDSchemaKindName]
		delete(vs.raw, parsedCRDSchemaKindName)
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
			parsedCRDSchemaKindName: map[string]any{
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
			parsedCRDSchemaKindName: kind,
		}
		maps.Copy(v.raw, root)
	}
	return nil
}

// AsOpenAPI3SchemasMap returns the schema as a map[string]any version of an openAPI components.schemas section
func (v *VersionSchema) AsOpenAPI3SchemasMap() map[string]any {
	return v.raw
}

// AsCRDMap returns the schema as a map[string]any where each key is a top-level resource (ex. 'spec', 'status')
// if the kindObjectName provided doesn't exist in the underlying raw openAPI schemas,
// or the schema's references cannot be resolved into a single object, an error will be returned.
func (v *VersionSchema) AsCRDMap(kindObjectName string) (map[string]any, error) {
	sch, err := v.AsCRDOpenAPI3(kindObjectName)
	if err != nil {
		return nil, err
	}
	dest := make(map[string]any)
	b, err := json.Marshal(sch.Properties)
	if err != nil {
		return nil, fmt.Errorf("error marshaling CRD OpenAPI Schema: %w", err)
	}
	err = json.Unmarshal(b, &dest)
	if err != nil {
		return nil, fmt.Errorf("error unmarshaling CRD OpenAPI bytes to map[string]any: %w", err)
	}
	return dest, nil
}

// AsOpenAPI3 returns an openapi3.Components instance which contains the schema elements
func (v *VersionSchema) AsOpenAPI3() (*openapi3.Components, error) {
	full := map[string]any{
		"openapi": "3.0.0",
		"components": map[string]any{
			"schemas": v.AsOpenAPI3SchemasMap(),
		},
	}
	yml, err := yaml.Marshal(full)
	if err != nil {
		return nil, err
	}
	loader := openapi3.NewLoader()
	oT, err := loader.LoadFromData(yml)
	if err != nil {
		return nil, err
	}
	return oT.Components, nil
}

// AsCRDOpenAPI3 returns an openapi3.Schema instances for a CRD for the kind.
// References in the schema will be resolved and embedded, and recursive references
// will be converted into empty objects with `x-kubernetes-preserve-unknown-fields: true`.
// The root object for the CRD in the version components is specified by kindObjectName.
// If kindObjectName does not exist in the list of schemas, an error will be returned.
func (v *VersionSchema) AsCRDOpenAPI3(kindObjectName string) (*openapi3.Schema, error) {
	components, err := v.AsOpenAPI3()
	if err != nil {
		return nil, err
	}
	if _, ok := components.Schemas[kindObjectName]; !ok {
		// Unfixed CRD schema parsed, the only way to get here is from parsing CRD schema directly with UnmarshalJSON
		if _, ok := components.Schemas[parsedCRDSchemaKindName]; !ok {
			return GetCRDOpenAPISchema(components, parsedCRDSchemaKindName)
		}
	}
	return GetCRDOpenAPISchema(components, kindObjectName)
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

// AsKubeOpenAPI converts the schema into a map of reference string to common.OpenAPIDefinition objects, suitable for use with kubernetes API server code.
// It uses the provided schema.GroupVersionKind and pkgPrefix for naming of the kind and for reference naming. The map output will look something like:
//
//	"<pkgPrefix>.<kind>": {...},
//	"<pkgPrefix>.<kind>List": {...},
//	"<pkgPrefix>.<kind>Spec": {...}, // ...etc. for all other resources
//
// If you wish to exclude a field from your kind's object, ensure that the field name begins with a `#`, which will be treated as a definition.
// Definitions are included in the returned map as types, but are not included as fields (alongside "spec","status", etc.) in the kind object.
// When secureValues are provided, a secure object property is added with an optional InlineSecureValue property for each key.
//
// Open maps declared with additionalProperties: true, {}, or {"type":"object"}
// also get x-kubernetes-preserve-unknown-fields, and keep their additionalProperties.
// Constrained value schemas are retained.
//
// It will error if the underlying schema cannot be parsed as valid openAPI.
//
//nolint:funlen
func (v *VersionSchema) AsKubeOpenAPI(gvk schema.GroupVersionKind, ref common.ReferenceCallback, pkgPrefix string, secureValues ...ManifestVersionKindSecureValue) (map[string]common.OpenAPIDefinition, error) {
	// Convert the kin-openapi to kube-openapi
	oapi, err := v.AsOpenAPI3()
	if err != nil {
		return nil, fmt.Errorf("error converting OpenAPI Schema: %w", err)
	}
	// Check if we have underlying CRD data that hasn't been appropriately labeled
	if crd, ok := oapi.Schemas[parsedCRDSchemaKindName]; ok {
		// If so, assume that the CRD data is the kind we're looking for
		oapi.Schemas[gvk.Kind] = crd
		delete(oapi.Schemas, parsedCRDSchemaKindName)
	}
	result := make(map[string]common.OpenAPIDefinition)

	// Get the kind object, strip out the metadata field if present, and format it correctly for k8s
	// The key for the kind could be the Kind, "<anystring>.<Kind>", or `parsedCRDSchemaKindName` ("__KIND__") (in edge cases)
	var kindSchema *openapi3.SchemaRef
	kindSchemaKey := ""
	for k := range oapi.Schemas {
		if strings.EqualFold(k, gvk.Kind) || k == parsedCRDSchemaKindName {
			kindSchema = oapi.Schemas[k]
			kindSchemaKey = k
			break
		}
	}
	// Prefer the unqualified kind over shared definitions with the same suffix.
	if kindSchema == nil {
		for k := range oapi.Schemas {
			parts := strings.Split(k, ".")
			if len(parts) > 1 && strings.EqualFold(parts[len(parts)-1], gvk.Kind) {
				kindSchema = oapi.Schemas[k]
				kindSchemaKey = k
				break
			}
		}
	}
	if kindSchema == nil {
		return nil, fmt.Errorf("unable to locate openAPI definition for kind %s", gvk.Kind)
	}
	if len(kindSchema.Value.AllOf) > 0 || len(kindSchema.Value.AnyOf) > 0 || len(kindSchema.Value.OneOf) > 0 || kindSchema.Value.Not != nil {
		return nil, fmt.Errorf("anyOf, allOf, oneOf, and not are unsupported for the kind's root schema (kind %s)", gvk.Kind)
	}
	// Prefix all the refs the same way
	// Name the schema as <pkgPrefix>.<Kind><schema>
	// This ensures no conflicts when merging with other OpenAPI defs later
	refKey := KubeOpenAPIReferenceReplacerFunc(pkgPrefix, gvk)

	// Construct the new kind based on this entry
	kindProp := spec.Schema{
		Description: "Kind is a string value representing the REST resource this object represents. Servers may infer this from the endpoint the client submits requests to. Cannot be updated. In CamelCase. More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#types-kinds",
		Type:        []string{"string"},
		Format:      "",
	}
	apiVersionProp := spec.Schema{
		Description: "APIVersion defines the versioned schema of this representation of an object. Servers should convert recognized schemas to the latest internal value, and may reject unrecognized values. More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#resources",
		Type:        []string{"string"},
		Format:      "",
	}

	// kind must always be present, partially declare it here so we can add subresources and dependencies as we iterate through them
	kind := common.OpenAPIDefinition{
		Schema: spec.Schema{
			SchemaProps: spec.SchemaProps{
				Type: []string{"object"},
				Properties: map[string]spec.Schema{
					"kind":       kindProp,
					"apiVersion": apiVersionProp,
					"metadata": {
						SchemaProps: spec.SchemaProps{
							Default: map[string]any{},
							Ref:     ref(metav1.ObjectMeta{}.OpenAPIModelName()),
						},
					},
				},
				Required: []string{"kind", "apiVersion", "metadata"},
			},
		},
		Dependencies: make([]string, 0),
	}
	kind.Dependencies = append(kind.Dependencies, metav1.ObjectMeta{}.OpenAPIModelName())
	// Add the non-metadata properties
	for k, v := range kindSchema.Value.Properties {
		if k == "metadata" || k == "apiVersion" || k == "kind" {
			continue
		}
		sch, deps := oapi3SchemaToKubeSchema(v, ref, gvk, refKey)
		kind.Schema.Properties[k] = sch
		kind.Dependencies = append(kind.Dependencies, deps...)
		if k == "spec" {
			kind.Schema.Required = append(kind.Schema.Required, k)
		}
	}

	if len(secureValues) > 0 {
		kind.Schema.Properties["secure"] = SecureValuesOpenAPISchema(secureValues)
	}

	// For each schema, create an entry in the result
	for k, s := range oapi.Schemas {
		if k == kindSchemaKey {
			continue
		}
		key := refKey(k)
		sch, deps := oapi3SchemaToKubeSchema(s, ref, gvk, refKey)
		// sort dependencies for consistent output
		slices.Sort(deps)
		result[key] = common.OpenAPIDefinition{
			Schema:       sch,
			Dependencies: deps,
		}
	}
	// sort dependencies for consistent output
	slices.Sort(kind.Dependencies)

	// add the kind object to our result map
	result[fmt.Sprintf("%s.%s", pkgPrefix, gvk.Kind)] = kind
	// add the kind list object to our result map (static object type based on the kind object)
	result[fmt.Sprintf("%s.%sList", pkgPrefix, gvk.Kind)] = common.OpenAPIDefinition{
		Schema: spec.Schema{
			SchemaProps: spec.SchemaProps{
				Type: []string{"object"},
				Properties: map[string]spec.Schema{
					"kind":       kindProp,
					"apiVersion": apiVersionProp,
					"metadata": {
						SchemaProps: spec.SchemaProps{
							Default: map[string]any{},
							Ref:     ref(metav1.ListMeta{}.OpenAPIModelName()),
						},
					},
					"items": {
						SchemaProps: spec.SchemaProps{
							Type: []string{"array"},
							Items: &spec.SchemaOrArray{
								Schema: &spec.Schema{
									Default: map[string]any{},
									Ref:     ref(fmt.Sprintf("%s.%s", pkgPrefix, gvk.Kind)),
								},
							},
						},
					},
				},
				Required: []string{"metadata", "items"},
			},
		},
		Dependencies: []string{
			metav1.ListMeta{}.OpenAPIModelName(), fmt.Sprintf("%s.%s", pkgPrefix, gvk.Kind)},
	}

	return result, nil
}

// oapi3SchemaToKubeSchema converts a SchemaRef into a spec.Schema and its dependencies.
// It requires a ReferenceCallback for creating any references, and uses the gvk to rename references as "<group>/<version>.<reference>"
//
//nolint:funlen,unparam
func oapi3SchemaToKubeSchema(sch *openapi3.SchemaRef, ref common.ReferenceCallback, gvk schema.GroupVersionKind, refReplacer func(string) string) (resSchema spec.Schema, dependencies []string) {
	if sch.Ref != "" {
		// Reformat the ref to use the path derived from the GVK
		schRef := refReplacer(strings.TrimPrefix(sch.Ref, "#/components/schemas/"))
		return spec.Schema{
			Ref: ref(schRef),
		}, []string{schRef}
	}
	if sch.Value == nil {
		// Not valid
		return spec.Schema{}, []string{}
	}
	dependencies = make([]string, 0)
	resSchema = spec.Schema{
		Type:        sch.Value.Type.Slice(),
		Format:      sch.Value.Format,
		Description: sch.Value.Description,
		Default:     sch.Value.Default,
		Minimum:     sch.Value.Min,
		Maximum:     sch.Value.Max,
		MultipleOf:  sch.Value.MultipleOf,
		Pattern:     sch.Value.Pattern,
		UniqueItems: sch.Value.UniqueItems,
		Required:    sch.Value.Required,
		Enum:        sch.Value.Enum,
		Title:       sch.Value.Title,
		Nullable:    sch.Value.Nullable,
	}
	applySchemaLimits(&resSchema, sch.Value)
	// AdditionalProperties
	if sch.Value.AdditionalProperties.Has != nil {
		resSchema.AdditionalProperties = &spec.SchemaOrBool{
			Allows: *sch.Value.AdditionalProperties.Has,
		}
	}
	if sch.Value.AdditionalProperties.Schema != nil {
		s, deps := oapi3SchemaToKubeSchema(sch.Value.AdditionalProperties.Schema, ref, gvk, refReplacer)
		resSchema.AdditionalProperties = &spec.SchemaOrBool{
			Allows: true,
			Schema: &s,
		}
		dependencies = updateDependencies(dependencies, deps)
	}
	// Publish open objects with the same extension as AsCRDMap, and keep
	// additionalProperties alongside it: the extension is what keeps unknown
	// fields when pruning, while consumers that read the OpenAPI document, such as
	// client generators, only look at additionalProperties. Inspect the input so
	// that rewriting an inner map does not make its parent look empty.
	if isOpenAdditionalProperties(sch.Value.AdditionalProperties) {
		resSchema.AddExtension(extKubernetesPreserveUnknownFields, true)
	}
	// Explicit preservation does not replace a schema for known map values.
	if preserve, ok := sch.Value.Extensions[extKubernetesPreserveUnknownFields].(bool); ok && preserve {
		resSchema.AddExtension(extKubernetesPreserveUnknownFields, true)
	}

	// AllOf, AnyOf, OneOf, Not
	if sch.Value.AllOf != nil {
		resSchema.AllOf = make([]spec.Schema, 0)
		for _, v := range sch.Value.AllOf {
			s, deps := oapi3SchemaToKubeSchema(v, ref, gvk, refReplacer)
			resSchema.AllOf = append(resSchema.AllOf, s)
			dependencies = updateDependencies(dependencies, deps)
		}
	}
	if sch.Value.AnyOf != nil {
		resSchema.AnyOf = make([]spec.Schema, 0)
		for _, v := range sch.Value.AnyOf {
			s, deps := oapi3SchemaToKubeSchema(v, ref, gvk, refReplacer)
			resSchema.AnyOf = append(resSchema.AnyOf, s)
			dependencies = updateDependencies(dependencies, deps)
		}
	}
	if sch.Value.OneOf != nil {
		resSchema.OneOf = make([]spec.Schema, 0)
		for _, v := range sch.Value.OneOf {
			s, deps := oapi3SchemaToKubeSchema(v, ref, gvk, refReplacer)
			resSchema.OneOf = append(resSchema.OneOf, s)
			dependencies = updateDependencies(dependencies, deps)
		}
	}
	if sch.Value.Not != nil {
		s, deps := oapi3SchemaToKubeSchema(sch.Value.Not, ref, gvk, refReplacer)
		resSchema.Not = &s
		dependencies = updateDependencies(dependencies, deps)
	}

	// Items
	if sch.Value.Items != nil {
		s, deps := oapi3SchemaToKubeSchema(sch.Value.Items, ref, gvk, refReplacer)
		resSchema.Items = &spec.SchemaOrArray{
			Schema: &s,
		}
		dependencies = updateDependencies(dependencies, deps)
	}

	// Properties (recursive evaluation)
	if len(sch.Value.Properties) > 0 {
		resSchema.Properties = make(map[string]spec.Schema)
		for k, v := range sch.Value.Properties {
			s, deps := oapi3SchemaToKubeSchema(v, ref, gvk, refReplacer)
			resSchema.Properties[k] = s
			dependencies = updateDependencies(dependencies, deps)
		}
	}
	// Set to nil if empty
	if len(dependencies) == 0 {
		dependencies = nil
	}
	return resSchema, dependencies
}

// applySchemaLimits copies the min/max length, item, and property limits from an openapi3 schema to a kube schema,
// converting between the differing integer types.
func applySchemaLimits(dst *spec.Schema, src *openapi3.Schema) {
	if src.MinLength != 0 {
		ml := convertUint64(src.MinLength)
		dst.MinLength = &ml
	}
	if src.MaxLength != nil {
		ml := convertUint64(*src.MaxLength)
		dst.MaxLength = &ml
	}
	if src.MinItems != 0 {
		mi := convertUint64(src.MinItems)
		dst.MinItems = &mi
	}
	if src.MaxItems != nil {
		mi := convertUint64(*src.MaxItems)
		dst.MaxItems = &mi
	}
	if src.MinProps != 0 {
		mp := convertUint64(src.MinProps)
		dst.MinProperties = &mp
	}
	if src.MaxProps != nil {
		mp := convertUint64(*src.MaxProps)
		dst.MaxProperties = &mp
	}
}

// isOpenAdditionalProperties recognizes true, {}, and {"type":"object"}.
// Schemas with constraints, defaults, or other metadata must be retained.
func isOpenAdditionalProperties(ap openapi3.AdditionalProperties) bool {
	if ap.Schema == nil {
		return ap.Has != nil && *ap.Has
	}
	if ap.Schema.Ref != "" || ap.Schema.Value == nil {
		return false
	}
	sub := ap.Schema.Value
	if len(sub.Type.Slice()) > 0 && !sub.Type.Is(openapi3.TypeObject) {
		return false
	}
	// Only the optional object type may be set. Check a copy so the input
	// schema remains unchanged.
	remainder := *sub
	remainder.Type = nil
	return reflect.ValueOf(remainder).IsZero()
}

// updateDependencies adds each entry in toAdd to the dependencies slice if absent, and returns the updated slice
func updateDependencies(dependencies []string, toAdd []string) []string {
	for _, dep := range toAdd {
		if !slices.Contains(dependencies, dep) {
			dependencies = append(dependencies, dep)
		}
	}
	return dependencies
}

func convertUint64(i uint64) int64 {
	if i > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(i)
}

const extKubernetesPreserveUnknownFields = "x-kubernetes-preserve-unknown-fields"

// GetCRDOpenAPISchema takes a Components object and a schema name, resolves all $ref references
// and handles recursive references by converting them to objects with x-kubernetes-preserve-unknown-fields set to true.
// It returns the resolved schema and any error encountered.
func GetCRDOpenAPISchema(components *openapi3.Components, schemaName string) (*openapi3.Schema, error) {
	if components == nil || components.Schemas == nil {
		return nil, errors.New("invalid components or schemas")
	}

	sch := components.Schemas[schemaName]
	if sch == nil {
		return nil, fmt.Errorf("schema %s not found", schemaName)
	}
	// remove the 'metadata','kind', and 'apiVersion' properties
	if sch.Value != nil {
		delete(sch.Value.Properties, "metadata")
		delete(sch.Value.Properties, "kind")
		delete(sch.Value.Properties, "apiVersion")
	}

	visited := make(map[string]bool)
	resolved, err := resolveSchema(sch, components, visited)
	if err != nil {
		return nil, err
	}
	// Kubernetes does not permit named properties alongside a typed map.
	// Wildcard secure maps retain their value schema; named-key documentation
	// remains in the manifest and served OpenAPI.
	if secure := resolved.Properties["secure"]; secure != nil && secure.Value != nil && secure.Value.AdditionalProperties.Schema != nil {
		secure.Value.Properties = nil
	}
	return resolved, nil
}

// resolveSchema does three things:
//  1. Resolves any references to be embedded in the schema itself
//  2. Any resolutions that lead to recursion, it replaces with an empty object with `x-kubernetes-preserve-additionl-properties: true`
//  3. Converts `allOf` and `anyOf` into CRD [structural schemas](https://kubernetes.io/blog/2019/06/20/crd-structural-schema/),
//     where the root schema contains all fields in `allOf` and `anyOf`, and `allOf` and `anyOf` are used in `required` discrimintation instead,
//     so as to pass CRD validation logic [seen here](https://github.com/kubernetes/apiextensions-apiserver/blob/master/pkg/apiserver/schema/validation.go#L309)
//
//nolint:gocognit,funlen,gocritic,gocyclo
func resolveSchema(sch *openapi3.SchemaRef, components *openapi3.Components, visitedBefore map[string]bool) (*openapi3.Schema, error) {
	if sch == nil {
		return nil, nil
	}
	// copy visisted so referencing something in multiple places doesn't look like a cycle,
	// it's only a cycle if we visit it multiple times while recursing down
	visited := make(map[string]bool)
	maps.Copy(visited, visitedBefore)

	// If this is a reference, resolve it
	if sch.Ref != "" {
		refName := getRefName(sch.Ref)

		// Check if we've seen this reference before
		if visited[refName] {
			// We've found a cycle, return object with x-kubernetes-preserve-unknown-fields
			return &openapi3.Schema{
				Type:       &openapi3.Types{openapi3.TypeObject},
				Extensions: map[string]any{extKubernetesPreserveUnknownFields: true},
			}, nil
		}

		// Mark this reference as visited
		visited[refName] = true

		// Get the referenced schema
		refSchema := components.Schemas[refName]
		if refSchema == nil {
			return nil, fmt.Errorf("referenced schema %s not found", refName)
		}

		// Create a new visited map for this branch to avoid false positives in parallel branches
		branchVisited := make(map[string]bool)
		maps.Copy(branchVisited, visited)

		// Resolve the referenced schema
		resolved, err := resolveSchema(refSchema, components, branchVisited)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve reference %s: %w", refName, err)
		}

		return resolved, nil
	}

	// Create a new schema to avoid modifying the original
	result := &openapi3.Schema{
		Type:                 sch.Value.Type,
		Format:               sch.Value.Format,
		Description:          sch.Value.Description,
		Default:              sch.Value.Default,
		Example:              sch.Value.Example,
		ExclusiveMin:         sch.Value.ExclusiveMin,
		ExclusiveMax:         sch.Value.ExclusiveMax,
		Min:                  sch.Value.Min,
		Max:                  sch.Value.Max,
		MultipleOf:           sch.Value.MultipleOf,
		MinLength:            sch.Value.MinLength,
		MaxLength:            sch.Value.MaxLength,
		Pattern:              sch.Value.Pattern,
		MinItems:             sch.Value.MinItems,
		MaxItems:             sch.Value.MaxItems,
		UniqueItems:          sch.Value.UniqueItems,
		MinProps:             sch.Value.MinProps,
		MaxProps:             sch.Value.MaxProps,
		Required:             sch.Value.Required,
		Enum:                 sch.Value.Enum,
		Title:                sch.Value.Title,
		AdditionalProperties: sch.Value.AdditionalProperties,
		Nullable:             sch.Value.Nullable,
		ReadOnly:             sch.Value.ReadOnly,
		WriteOnly:            sch.Value.WriteOnly,
		AllOf:                make([]*openapi3.SchemaRef, 0),
		OneOf:                make([]*openapi3.SchemaRef, 0),
		AnyOf:                make([]*openapi3.SchemaRef, 0),
	}

	// Fix additionalProperties being an empty object for what kubernetes CRD's expect (using the `x-kubernetes-preserve-unknown-fields` extension)
	if result.AdditionalProperties.Has != nil || result.AdditionalProperties.Schema != nil {
		if result.AdditionalProperties.Schema != nil {
			resolved, err := resolveSchema(result.AdditionalProperties.Schema, components, visited)
			if err != nil {
				return nil, err
			}
			result.AdditionalProperties.Schema = openapi3.NewSchemaRef("", resolved)

			// if the schema exists, there are no properties in it, and it's either an object or empty type ("additionalProperties":{"type":"object"} or "additionalProperties":{}),
			// set kubernetes' x-kubernetes-preserve-unknown-fields to true and remove the additionalProperties section
			if len(result.AdditionalProperties.Schema.Value.Properties) == 0 && (result.AdditionalProperties.Schema.Value.Type.Is(openapi3.TypeObject) || result.AdditionalProperties.Schema.Value.Type == nil) {
				result.AdditionalProperties.Has = nil
				result.AdditionalProperties.Schema = nil
				if result.Extensions == nil {
					result.Extensions = make(map[string]any)
				}
				result.Extensions[extKubernetesPreserveUnknownFields] = true
			}
		} else if *result.AdditionalProperties.Has {
			// If AdditionalProperties.Schema is nil, then remove AdditionalProperties and set x-kubernetes-preserve-unknown-fields to true
			result.AdditionalProperties.Has = nil
			result.AdditionalProperties.Schema = nil
			if result.Extensions == nil {
				result.Extensions = make(map[string]any)
			}
			result.Extensions[extKubernetesPreserveUnknownFields] = true
		} else {
			result.AdditionalProperties.Has = nil
		}
	}

	// additionalProperties: false alongside properties is not allowed in CRDs
	if result.AdditionalProperties.Has != nil && !*result.AdditionalProperties.Has && len(result.Properties) > 0 {
		result.AdditionalProperties.Has = nil
	}

	// Resolve properties for objects
	if sch.Value.Properties != nil {
		result.Properties = make(map[string]*openapi3.SchemaRef)
		for name, prop := range sch.Value.Properties {
			resolved, err := resolveSchema(prop, components, visited)
			if err != nil {
				return nil, fmt.Errorf("failed to resolve property %s: %w", name, err)
			}
			result.Properties[name] = openapi3.NewSchemaRef("", resolved)
		}
	}

	// Resolve items for arrays
	if sch.Value.Items != nil {
		resolved, err := resolveSchema(sch.Value.Items, components, visited)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve array items: %w", err)
		}
		result.Items = openapi3.NewSchemaRef("", resolved)
	}

	// AllOf, OneOf, and AnyOf need to resolve the schema into a structural one, based on requirements in
	// https://kubernetes.io/blog/2019/06/20/crd-structural-schema/, to pass apiextensions validations
	// https://github.com/kubernetes/apiextensions-apiserver/blob/master/pkg/apiserver/schema/validation.go#L309

	// Preserve negated validation rules, such as description requiring create
	// on an inline secure value.
	if sch.Value.Not != nil {
		resolved, err := resolveSchema(sch.Value.Not, components, visited)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve not schema: %w", err)
		}
		result.Not = openapi3.NewSchemaRef("", resolved)
	}

	// Resolve AllOf schemas
	for _, s := range sch.Value.AllOf {
		resolved, err := resolveSchema(s, components, visited)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve allOf schema: %w", err)
		}

		// Add the required fields to AllOf, rather than the whole schema.
		// An entry with no required fields would only add an empty object to the CRD, so skip it.
		if len(resolved.Required) > 0 {
			result.AllOf = append(result.AllOf, openapi3.NewSchemaRef("", &openapi3.Schema{
				Required: resolved.Required,
			}))
		}
		resolved.Required = nil

		// Keep nested validation rules when lifting the structural fields out
		// of an allOf member, including a referenced shared value schema.
		if len(resolved.AllOf) > 0 || len(resolved.OneOf) > 0 || len(resolved.AnyOf) > 0 || resolved.Not != nil {
			result.AllOf = append(result.AllOf, openapi3.NewSchemaRef("", &openapi3.Schema{
				AllOf: resolved.AllOf,
				OneOf: resolved.OneOf,
				AnyOf: resolved.AnyOf,
				Not:   resolved.Not,
			}))
		}

		// merge schema into existing schema, sans "required" section
		err = mergeSchemas(result, resolved)
		if err != nil {
			return nil, fmt.Errorf("failed to merge anyOf schemas: %w", err)
		}
	}

	// Resolve OneOf schemas
	if len(sch.Value.OneOf) > 0 {
		allRequired := make([]string, 0)
		for _, s := range sch.Value.OneOf {
			allRequired = append(allRequired, s.Value.Required...)
		}

		// CRD structural schemas do not allow per-branch type constraints in oneOf.
		// If there are no required fields to discriminate branches, we cannot rewrite oneOf
		// into structural required/not-required rules. Fall back to schemaless JSON for this field.
		if len(allRequired) == 0 {
			// Clear oneOf/type to avoid non-structural validation failures, preserving compatibility.
			result.OneOf = nil
			result.Type = nil
			if result.Extensions == nil {
				result.Extensions = make(map[string]any)
			}
			result.Extensions[extKubernetesPreserveUnknownFields] = true
			return result, nil
		}

		for _, s := range sch.Value.OneOf {
			resolved, err := resolveSchema(s, components, visited)
			if err != nil {
				return nil, fmt.Errorf("failed to resolve oneOf schema: %w", err)
			}

			// Add the required fields to OneOf, rather than the whole schema
			notReq := make([]*openapi3.SchemaRef, 0)
			for _, v := range allRequired {
				if _, has := resolved.Properties[v]; !has && !slices.Contains(resolved.Required, v) {
					notReq = append(notReq, openapi3.NewSchemaRef("", &openapi3.Schema{
						Required: []string{v},
					}))
				}
			}
			oneOf := openapi3.Schema{
				Required: resolved.Required,
			}
			if len(notReq) > 0 {
				oneOf.Not = openapi3.NewSchemaRef("", &openapi3.Schema{
					AnyOf: notReq,
				})
			}

			result.OneOf = append(result.OneOf, openapi3.NewSchemaRef("", &oneOf))
			resolved.Required = nil

			// merge schema into existing schema, sans "required" section
			err = mergeSchemas(result, resolved)
			if err != nil {
				return nil, fmt.Errorf("failed to merge anyOf schemas: %w", err)
			}
		}
	}

	// Resolve AnyOf schemas
	for _, s := range sch.Value.AnyOf {
		resolved, err := resolveSchema(s, components, visited)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve anyOf schema: %w", err)
		}

		// Add the required fields to AnyOf, rather than the whole schema.
		// An entry with no required fields would only add an empty object to the CRD, so skip it.
		if len(resolved.Required) > 0 {
			result.AnyOf = append(result.AnyOf, openapi3.NewSchemaRef("", &openapi3.Schema{
				Required: resolved.Required,
			}))
		}
		resolved.Required = nil

		// merge schema into existing schema, sans "required" section
		err = mergeSchemas(result, resolved)
		if err != nil {
			return nil, fmt.Errorf("failed to merge anyOf schemas: %w", err)
		}
	}

	return result, nil
}

// mergeSchemas is a naive merge of two schemas, and does not ensure schema validity post-merge
func mergeSchemas(mergeInto, toMerge *openapi3.Schema) error {
	if mergeInto.Type == nil {
		mergeInto.Type = toMerge.Type
	} else {
		for _, typ := range toMerge.Type.Slice() {
			if len(*mergeInto.Type) == 0 || !mergeInto.Type.Permits(typ) {
				newTypes := append(*mergeInto.Type, typ)
				mergeInto.Type = &newTypes
			}
		}
	}

	if len(toMerge.Extensions) > 0 && mergeInto.Extensions == nil {
		mergeInto.Extensions = make(map[string]any)
	}
	for key, val := range toMerge.Extensions {
		if present, ok := mergeInto.Extensions[key]; ok && present != val {
			return fmt.Errorf("extension mismatch for key %s with value %s (existing value %s)", key, val, present)
		}
		mergeInto.Extensions[key] = val
	}

	if toMerge.AdditionalProperties.Has != nil || toMerge.AdditionalProperties.Schema != nil {
		if mergeInto.AdditionalProperties.Schema == nil {
			mergeInto.AdditionalProperties.Schema = toMerge.AdditionalProperties.Schema
		} else if toMerge.AdditionalProperties.Schema != nil {
			err := mergeSchemas(mergeInto.AdditionalProperties.Schema.Value, toMerge.AdditionalProperties.Schema.Value)
			if err != nil {
				return fmt.Errorf("failed to merge additionalProperties schema: %w", err)
			}
		}
		if mergeInto.AdditionalProperties.Has == nil {
			mergeInto.AdditionalProperties.Has = toMerge.AdditionalProperties.Has
		} else if toMerge.AdditionalProperties.Has != nil {
			if !*mergeInto.AdditionalProperties.Has && *toMerge.AdditionalProperties.Has {
				mergeInto.AdditionalProperties.Has = toMerge.AdditionalProperties.Has
			}
		}
	}

	if len(toMerge.Properties) > 0 && mergeInto.Properties == nil {
		mergeInto.Properties = make(map[string]*openapi3.SchemaRef)
	}
	for key := range toMerge.Properties {
		val := toMerge.Properties[key]
		present, exists := mergeInto.Properties[key]
		if !exists {
			mergeInto.Properties[key] = val
			continue
		}

		// If equal types, attempt a merge
		if slices.Equal(*present.Value.Type, *val.Value.Type) {
			err := mergeSchemas(present.Value, val.Value)
			if err != nil {
				return fmt.Errorf("failed to merge properties key %s: %w", key, err)
			}
			mergeInto.Properties[key] = present
			continue
		}

		// Otherwise, error (though this can probably be merged in some cases?)
		return fmt.Errorf("property %s already defined", key)
	}

	if toMerge.Items != nil {
		if mergeInto.Items != nil {
			err := mergeSchemas(mergeInto.Items.Value, toMerge.Items.Value)
			if err != nil {
				return fmt.Errorf("failed to merge items: %w", err)
			}
		} else {
			mergeInto.Items = toMerge.Items
		}
	}

	mergeValidationFields(mergeInto, toMerge)

	return nil
}

// mergeValidationFields copies validation and documentation fields from toMerge into mergeInto,
// but only those which mergeInto doesn't already set itself.
// Without this, constraints such as `enum` are lost when one schema is merged into another,
// for example when a field is expressed as an allOf with a single $ref, which is a common way
// of attaching a default value to a referenced type.
func mergeValidationFields(mergeInto, toMerge *openapi3.Schema) {
	if len(mergeInto.Enum) == 0 {
		mergeInto.Enum = toMerge.Enum
	}
	if mergeInto.Default == nil {
		mergeInto.Default = toMerge.Default
	}
	if mergeInto.Description == "" {
		mergeInto.Description = toMerge.Description
	}
	if mergeInto.Title == "" {
		mergeInto.Title = toMerge.Title
	}
	if mergeInto.Format == "" {
		mergeInto.Format = toMerge.Format
	}
	if mergeInto.Pattern == "" {
		mergeInto.Pattern = toMerge.Pattern
	}
	if mergeInto.Example == nil {
		mergeInto.Example = toMerge.Example
	}
	if mergeInto.Min == nil {
		mergeInto.Min = toMerge.Min
		mergeInto.ExclusiveMin = toMerge.ExclusiveMin
	}
	if mergeInto.Max == nil {
		mergeInto.Max = toMerge.Max
		mergeInto.ExclusiveMax = toMerge.ExclusiveMax
	}
	if mergeInto.MultipleOf == nil {
		mergeInto.MultipleOf = toMerge.MultipleOf
	}
	if mergeInto.MinLength == 0 {
		mergeInto.MinLength = toMerge.MinLength
	}
	if mergeInto.MaxLength == nil {
		mergeInto.MaxLength = toMerge.MaxLength
	}
	if mergeInto.MinItems == 0 {
		mergeInto.MinItems = toMerge.MinItems
	}
	if mergeInto.MaxItems == nil {
		mergeInto.MaxItems = toMerge.MaxItems
	}
	if !mergeInto.UniqueItems {
		mergeInto.UniqueItems = toMerge.UniqueItems
	}
	if mergeInto.MinProps == 0 {
		mergeInto.MinProps = toMerge.MinProps
	}
	if mergeInto.MaxProps == nil {
		mergeInto.MaxProps = toMerge.MaxProps
	}
	if !mergeInto.Nullable {
		mergeInto.Nullable = toMerge.Nullable
	}
}

// getRefName extracts the schema name from a $ref string
func getRefName(ref string) string {
	parts := strings.Split(ref, "/")
	return parts[len(parts)-1]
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
