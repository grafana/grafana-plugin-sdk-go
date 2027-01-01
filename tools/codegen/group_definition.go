package codegen

import (
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"

	"cuelang.org/go/cue"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// GroupDefinition holds the parsed API group used by code generators.
type GroupDefinition struct {
	PluginID string                           `json:"-"`
	Hooks    map[string]sdkmanifest.KindHooks `json:"-"`
	// VersionRewrites are manifest-only aliases; no code is generated for them.
	VersionRewrites  map[string]string                       `json:"-"`
	Capabilities     map[string]sdkmanifest.KindCapabilities `json:"-"`
	Group            string                                  `json:"group"`
	FullGroup        string                                  `json:"fullGroup"`
	PreferredVersion string                                  `json:"preferredVersion"`
	Versions         map[string]*Version                     `json:"versions"`
}

// SortedVersions returns the concrete versions in lexical order for deterministic generation.
func (m *GroupDefinition) SortedVersions() []*Version {
	return slices.SortedFunc(maps.Values(m.Versions), func(a, b *Version) int {
		return strings.Compare(a.Name, b.Name)
	})
}

// VersionCodegenProperties configures one group/version client and resource defaults.
type VersionCodegenProperties struct {
	GoServer *bool                   `json:"goServer,omitempty"`
	RTK      *bool                   `json:"rtk,omitempty"`
	TS       KindCodegenTSProperties `json:"ts"`
	Go       KindCodegenGoProperties `json:"go"`
}

// Version holds the kinds and routes for one concrete API version.
type Version struct {
	Name    string                   `json:"name"`
	Served  bool                     `json:"served"`
	Codegen VersionCodegenProperties `json:"codegen"`

	// ImportOpenAPIFile is an optional OpenAPI document path relative to the CUE source directory.
	ImportOpenAPIFile string `json:"importOpenAPIFile,omitempty"`

	// GoRestful identifies the local package that declares services for this version.
	GoRestful string `json:"goRestful,omitempty"`

	// GoTypes is the local package that declares the kinds without a CUE schema, or true for the
	// version's generated package. The parser replaces true with the package.
	GoTypes any `json:"goTypes,omitempty"`

	// InlineOpenAPI supplies version-relative paths and components in CUE.
	InlineOpenAPI map[string]any `json:"openapi,omitempty"`

	Kinds  []VersionedKind     `json:"kinds"`
	Routes VersionCustomRoutes `json:"routes,omitempty"`

	// GoPackage is the package GoTypes names, when a kind or a route takes a type from it.
	GoPackage *GoPackage `json:"-"`

	// ImportedRoutes contribute to the manifest only.
	ImportedRoutes ScopedRoutes `json:"-"`
}

type VersionCustomRoutes struct {
	Namespaced map[string]map[string]CustomRoute `json:"namespaced"`
	Cluster    map[string]map[string]CustomRoute `json:"cluster"`
}

type KindNamingStrategy struct {
	Mode  string          `json:"mode"`
	Owner *KindOwnerNames `json:"owner,omitempty"`
}

// KindOwnerNames is the naming strategy of a kind whose objects are named for their owner.
type KindOwnerNames struct {
	Owners        []resource.Owner `json:"owners"`
	AllowOrgAdmin bool             `json:"allowOrgAdmin"`
}

type VersionedKind struct {
	// Kind is the unique-within-the-group name of the kind
	Kind string `json:"kind"`
	// Resource is the lowercase API resource name where the kinds are served.
	Resource string `json:"resource"`
	// MachineName is the machine version of the Kind, which follows the regex: /^[a-z]+[a-z0-9]*$/
	MachineName   string                         `json:"machineName"`
	ClusterScoped *sdkmanifest.ClusterScopedKind `json:"clusterScoped,omitempty"`
	FolderScoped  bool                           `json:"folderScoped"`

	// Codegen contains code-generation directives for the codegen pipeline
	Codegen                  KindCodegenProperties     `json:"codegen"`
	Served                   bool                      `json:"served"`
	SelectableFields         []string                  `json:"selectableFields"`
	AdditionalPrinterColumns []AdditionalPrinterColumn `json:"additionalPrinterColumns,omitempty"`
	SearchFields             []SearchField             `json:"searchFields,omitempty"`
	FixedNames               []string                  `json:"fixedNames,omitempty"`
	NamingStrategy           *KindNamingStrategy       `json:"namingStrategy,omitempty"`
	Embed                    *KindEmbed                `json:"embed,omitempty"`
	// Schema is the CUE schema for the version
	// This should eventually be changed to JSONSchema/OpenAPI(/AST?)
	Schema cue.Value `json:"schema"` // TODO: this should eventually be OpenAPI/JSONSchema (ast or bytes?)
	// Go is set when Schema comes from a Go type instead of CUE.
	Go           *GoType                           `json:"-"`
	Query        *KindQueryData                    `json:"query,omitempty"`
	Health       *KindHealthCheck                  `json:"health,omitempty"`
	SecureValues []sdkmanifest.SecureValue         `json:"secure,omitempty"`
	Routes       map[string]map[string]CustomRoute `json:"routes,omitempty"`
}

// KindQueryData configures the datasource query endpoint.
type KindQueryData struct {
	QueryTypes []KindQueryType            `json:"queryTypes,omitempty"`
	Examples   []sdkmanifest.QueryExample `json:"examples,omitempty"`
}

// KindQueryType keeps the model in CUE until OpenAPI generation.
type KindQueryType struct {
	Name           string                           `json:"name"`
	Description    string                           `json:"description,omitempty"`
	Discriminators []sdkmanifest.QueryDiscriminator `json:"discriminators,omitempty"`
	Schema         cue.Value                        `json:"schema"`
}

// KindHealthCheck configures a kind's diagnostics endpoint and details schema.
type KindHealthCheck struct {
	Details cue.Value `json:"details"`
}

// VersionedKinds yields each version and kind in generation order.
func VersionedKinds(group *GroupDefinition) iter.Seq2[*Version, VersionedKind] {
	return func(yield func(*Version, VersionedKind) bool) {
		for _, version := range group.SortedVersions() {
			for _, kind := range version.Kinds {
				if !yield(version, kind) {
					return
				}
			}
		}
	}
}

// PreferredVersionKinds yields the kinds of the preferred version, if present.
func PreferredVersionKinds(group *GroupDefinition) iter.Seq2[*Version, VersionedKind] {
	return func(yield func(*Version, VersionedKind) bool) {
		version := group.Versions[group.PreferredVersion]
		if version == nil {
			return
		}
		for _, kind := range version.Kinds {
			if !yield(version, kind) {
				return
			}
		}
	}
}

// EachRoute visits every custom route of the manifest, on the kinds and on the versions, in a fixed
// order, and keeps the changes the visit makes to the route.
func (m *GroupDefinition) EachRoute(visit func(version, scope, path, method string, route *CustomRoute) error) error {
	return m.eachRouteMap(func(version, scope string, routes map[string]map[string]CustomRoute) error {
		for _, path := range slices.Sorted(maps.Keys(routes)) {
			for _, method := range slices.Sorted(maps.Keys(routes[path])) {
				route := routes[path][method]
				if err := visit(version, scope, path, strings.ToUpper(method), &route); err != nil {
					return err
				}
				routes[path][method] = route
			}
		}
		return nil
	})
}

// AllRoutes yields the custom routes of the version and of its kinds, in no fixed order.
func (v *Version) AllRoutes() iter.Seq[CustomRoute] {
	return func(yield func(CustomRoute) bool) {
		scopes := []map[string]map[string]CustomRoute{v.Routes.Namespaced, v.Routes.Cluster}
		for _, kind := range v.Kinds {
			scopes = append(scopes, kind.Routes)
		}
		for _, routes := range scopes {
			for _, methods := range routes {
				for _, route := range methods {
					if !yield(route) {
						return
					}
				}
			}
		}
	}
}

// ResolveAnyMethodRoutes makes each route declared with the method "*" the GET route of its path,
// marked AnyMethod: it answers every method, and is published as GET. A path that also declares
// GET is an error.
func (m *GroupDefinition) ResolveAnyMethodRoutes() error {
	return m.eachRouteMap(func(version, scope string, routes map[string]map[string]CustomRoute) error {
		for _, path := range slices.Sorted(maps.Keys(routes)) {
			route, ok := routes[path]["*"]
			if !ok {
				continue
			}
			for method := range routes[path] {
				if strings.EqualFold(method, "GET") {
					return fmt.Errorf("custom route %s of %s in version %s declares both * and GET: * is served as GET", path, scope, version)
				}
			}
			route.AnyMethod = true
			delete(routes[path], "*")
			routes[path]["GET"] = route
		}
		return nil
	})
}

// eachRouteMap visits the custom routes of each kind and of each version, by path and method, in
// a fixed order.
func (m *GroupDefinition) eachRouteMap(each func(version, scope string, routes map[string]map[string]CustomRoute) error) error {
	for _, name := range slices.Sorted(maps.Keys(m.Versions)) {
		version := m.Versions[name]
		for i := range version.Kinds {
			if err := each(name, "kind "+version.Kinds[i].Kind, version.Kinds[i].Routes); err != nil {
				return err
			}
		}

		if err := each(name, "the version (namespaced)", version.Routes.Namespaced); err != nil {
			return err
		}
		if err := each(name, "the version (cluster)", version.Routes.Cluster); err != nil {
			return err
		}
	}
	return nil
}

// ResolveRouteIDs checks that operation IDs are present and unique within each version.
func (m *GroupDefinition) ResolveRouteIDs() error {
	seen := map[string]string{} // by version and identifier
	return m.EachRoute(func(version, scope, path, method string, route *CustomRoute) error {
		at := fmt.Sprintf("%s %s of %s in version %s", method, path, scope, version)
		id := route.OperationID
		if id == "" {
			return fmt.Errorf("custom route %s must declare an operationId", at)
		}
		if other, ok := seen[version+"/"+id]; ok {
			return fmt.Errorf("operationId %q is declared by both %s and %s, and must be unique in a version", id, other, at)
		}
		seen[version+"/"+id] = at
		return nil
	})
}

// ValidateRouteParams checks the parameters every custom route declares.
func (m *GroupDefinition) ValidateRouteParams() error {
	return m.EachRoute(func(version, scope, path, method string, route *CustomRoute) error {
		if err := ValidateRouteParams(path, route.Request); err != nil {
			return fmt.Errorf("custom route %s %s of %s in version %s: %w", method, path, scope, version, err)
		}
		return nil
	})
}

// ValidateRouteResponseKinds checks the kind that a custom route returns, if it declares one with
// ResponseKind: it has to be a kind of the same version, and the route cannot also declare a response.
func (m *GroupDefinition) ValidateRouteResponseKinds() error {
	return m.EachRoute(func(version, scope, path, method string, route *CustomRoute) error {
		if route.ResponseKind == "" {
			return nil
		}
		at := fmt.Sprintf("custom route %s %s of %s in version %s", method, path, scope, version)
		if route.Response.Exists() && route.Response.IncompleteKind() != cue.TopKind {
			return fmt.Errorf("%s declares a response and a responseKind: it declares one or the other", at)
		}
		if !slices.ContainsFunc(m.Versions[version].Kinds, func(k VersionedKind) bool { return k.Kind == route.ResponseKind }) {
			return fmt.Errorf("%s has responseKind %q, which is not a kind of the version", at, route.ResponseKind)
		}
		return nil
	})
}
