package v1alpha2

import sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"

// Permissions are the permissions an app needs on kinds it does not own.
type Permissions struct {
	// AccessKinds are granted to the app's own identity, and delegated on tokens
	// issued on behalf of a caller.
	AccessKinds []sdkmanifest.KindPermission `json:"accessKinds,omitempty" yaml:"accessKinds,omitempty"`
	// DelegatedAccessKinds are delegated on tokens issued on behalf of a caller only,
	// where they narrow what the caller may do. They are never granted to the app's own identity.
	DelegatedAccessKinds []sdkmanifest.KindPermission `json:"delegatedAccessKinds,omitempty" yaml:"delegatedAccessKinds,omitempty"`
}

// ManifestRole describes a role used by the temporary AppManifest compatibility format.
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
