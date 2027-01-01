// Package v1alpha2 holds the documents of Grafana's discovery API, at /apis/discovery/v1alpha2:
// summaries of the API groups Grafana serves and of the plugins that serve them.
//
// Grafana writes them. They are not stored, and are written by hand rather than generated from CUE.
//
// GetOpenAPIDefinitions has their schemas, generated from the types and their comments by
// mage kinds. They refer to the manifest types' schemas, which v1alpha1.GetOpenAPIDefinitions
// has. Mark a field that can be missing with +optional: the generator does not read omitzero.
package v1alpha2

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1"
)

const (
	// APIGroup is the discovery API's group.
	APIGroup = "discovery"
	// APIVersion is the version of the discovery API this package describes.
	APIVersion = "v1alpha2"

	// GroupSummaryListKind is the kind of a GroupSummaryList.
	GroupSummaryListKind = "GroupSummaryList"
	// PluginSummaryListKind is the kind of a PluginSummaryList.
	PluginSummaryListKind = "PluginSummaryList"

	// GroupsPath lists the API groups. Below it, /{group} is a group's definition and
	// /{group}/{kind} is the definition of one of its kinds.
	GroupsPath = "/apis/" + APIGroup + "/" + APIVersion + "/groups"
	// PluginsPath lists the plugins that serve the groups.
	PluginsPath = "/apis/" + APIGroup + "/" + APIVersion + "/plugins"
)

// GroupVersion is the discovery API's group and version.
var GroupVersion = schema.GroupVersion{Group: APIGroup, Version: APIVersion}

// GroupSummaryList lists the API groups the caller may see.
type GroupSummaryList struct {
	metav1.TypeMeta `json:",inline"`
	Items           []GroupSummary `json:"items"`
}

// NewGroupSummaryList returns a list of items with its apiVersion and kind set.
func NewGroupSummaryList(items ...GroupSummary) *GroupSummaryList {
	return &GroupSummaryList{APIVersion: GroupVersion.String(), Kind: GroupSummaryListKind, Items: append([]GroupSummary{}, items...)}
}

// GroupSummary describes one API group, without its schemas and routes.
type GroupSummary struct {
	Group string `json:"group"`
	// Plugin is the ID of the plugin that serves the group.
	// It is empty when none does, or Grafana does not know it.
	Plugin           string         `json:"plugin"`
	Backend          BackendSummary `json:"backend"`
	PreferredVersion string         `json:"preferredVersion"`
	// Versions are the served versions, as /apis lists them.
	Versions []string `json:"versions"`
	// Routes is nil when the group has no custom routes, or they are not known.
	// +optional
	Routes *RouteSummary `json:"routes,omitzero"`
	// Kinds are the kinds in the served versions. It is nil when Grafana does not know them, such
	// as for some groups it forwards, and empty when the group has none.
	// +optional
	Kinds []KindSummary `json:"kinds,omitzero"`
}

// BackendSummary says what serves a group.
type BackendSummary struct {
	Handler BackendHandler `json:"handler"`
}

// BackendHandler says where requests to a group are processed. Expect values that are not listed
// here: later versions of Grafana can add some.
// +enum
type BackendHandler string

const (
	// BackendManaged is Grafana's API router alone, including core apps that run inside Grafana.
	BackendManaged BackendHandler = "managed"
	// BackendPlugin is the router, with some hooks or custom routes that need the plugin running.
	BackendPlugin BackendHandler = "plugin"
	// BackendProxy is another server, which the router forwards to.
	BackendProxy BackendHandler = "proxy"
	// BackendMixed is another server for some versions, and Grafana's embedded API server for the
	// rest.
	BackendMixed BackendHandler = "mixed"
	// BackendEmbedded is Grafana's embedded API server, in the same process. It is temporary, and
	// only in single-tenant Grafana.
	BackendEmbedded BackendHandler = "embedded"
)

// RouteSummary counts a group's custom routes, counting each method of a path. Versions can
// differ, so each count is the highest in any served version.
type RouteSummary struct {
	// Cluster counts the routes outside a namespace.
	// +optional
	Cluster int `json:"cluster,omitzero"`
	// Namespaced counts the routes in a namespace.
	// +optional
	Namespaced int `json:"namespaced,omitzero"`
	// Kind counts the routes below one object, for all kinds together.
	// +optional
	Kind int `json:"kind,omitzero"`
}

// KindSummary describes one kind of a group.
type KindSummary struct {
	Kind string `json:"kind"`
	// Resource is the kind's name in API paths.
	Resource string `json:"resource"`
	// +optional
	ClusterScoped bool `json:"clusterScoped,omitzero"`
	// Versions are the served versions that have the kind.
	Versions []string `json:"versions"`
	// Capabilities holds only what the kind declares, as in its definition. A missing one has its
	// default.
	// +optional
	Capabilities *v1alpha1.PluginManifestKindCapabilities `json:"capabilities,omitzero"`
	// Hooks is nil when the kind has no hooks.
	// +optional
	Hooks *HookSummary `json:"hooks,omitzero"`
}

// HookEnginePlugin is the hook engine that calls the plugin. Grafana runs the others itself.
const HookEnginePlugin = "plugin"

// HookSummary lists the engines that run each kind of hook, such as "cel", "risor" or
// HookEnginePlugin. Rules and versions can have different engines.
type HookSummary struct {
	// Mutation hooks change an object before it is stored.
	Mutation []string `json:"mutation,omitempty"`
	// Validation hooks check a request.
	Validation []string `json:"validation,omitempty"`
	// Conversion hooks convert an object between versions.
	Conversion []string `json:"conversion,omitempty"`
}

// PluginSummaryList lists the plugins that serve the groups the caller may see.
type PluginSummaryList struct {
	metav1.TypeMeta `json:",inline"`
	Items           []PluginSummary `json:"items"`
}

// NewPluginSummaryList returns a list of items with its apiVersion and kind set.
func NewPluginSummaryList(items ...PluginSummary) *PluginSummaryList {
	return &PluginSummaryList{APIVersion: GroupVersion.String(), Kind: PluginSummaryListKind, Items: append([]PluginSummary{}, items...)}
}

// PluginSummary describes one plugin: what is true of all its groups.
type PluginSummary struct {
	// ID is the plugin's ID, as in GroupSummary.Plugin.
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	// Version is empty when the plugin has none, such as an app that is part of Grafana.
	Version string `json:"version,omitempty"`
	// Runnables are the plugin's background tasks.
	Runnables []v1alpha1.PluginManifestRunnable `json:"runnables,omitempty"`
	// Access is what the plugin asks for, as in its manifest. What it is granted can differ. It is
	// empty when the plugin asks for nothing, and nil when Grafana does not know.
	// +optional
	Access *v1alpha1.PluginManifestAccess `json:"access,omitzero"`
	// Roles are the roles the plugin declares for users, as in its manifest. It is nil when the
	// plugin declares none, or Grafana does not know.
	// +optional
	Roles *v1alpha1.PluginManifestRoles `json:"roles,omitzero"`
	// Server reports whether the plugin has a server to call. A group needs it only when its
	// handler is BackendPlugin.
	// +optional
	Server bool `json:"server,omitzero"`
	// Groups are the plugin's API groups that the caller may see.
	Groups []string `json:"groups"`
}
