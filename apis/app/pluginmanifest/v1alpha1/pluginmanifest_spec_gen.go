// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// Each group is an independently versioned GroupDefinition document.
// +k8s:openapi-gen=true
type API struct {
	ApiVersion string                 `json:"apiVersion"`
	Kind       string                 `json:"kind"`
	Metadata   map[string]interface{} `json:"metadata,omitempty"`
	Spec       map[string]interface{} `json:"spec"`
	Status     map[string]interface{} `json:"status,omitempty"`
}

// NewAPI creates a new API object.
func NewAPI() *API {
	return &API{
		Kind: "GroupDefinition",
		Spec: map[string]interface{}{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for API.
func (API) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.API"
}

// +k8s:openapi-gen=true
type Runnable struct {
	// The runnables target identifier
	Target string `json:"target"`
	// Explain what the target does (if non obvious from the target name)
	// TODO, this could have permissions declared that are different than the server required permissions
	Description *string `json:"description,omitempty"`
}

// NewRunnable creates a new Runnable object.
func NewRunnable() *Runnable {
	return &Runnable{}
}

// OpenAPIModelName returns the OpenAPI model name for Runnable.
func (Runnable) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Runnable"
}

// +k8s:openapi-gen=true
type Roles struct {
	Declare  map[string]Role        `json:"declare,omitempty"`
	Bindings *V1alpha1RolesBindings `json:"bindings,omitempty"`
}

// NewRoles creates a new Roles object.
func NewRoles() *Roles {
	return &Roles{}
}

// OpenAPIModelName returns the OpenAPI model name for Roles.
func (Roles) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Roles"
}

// +k8s:openapi-gen=true
type Role struct {
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Kinds       []RoleKind `json:"kinds,omitempty"`
}

// NewRole creates a new Role object.
func NewRole() *Role {
	return &Role{}
}

// OpenAPIModelName returns the OpenAPI model name for Role.
func (Role) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Role"
}

// Generation resolves optional groups in source CUE. Output groups are explicit.
// These grants apply across all versions; version is not part of access policy.
// +k8s:openapi-gen=true
type RoleKind struct {
	Group         string   `json:"group"`
	Kind          string   `json:"kind"`
	Verbs         []string `json:"verbs,omitempty"`
	PermissionSet *string  `json:"permissionSet,omitempty"`
}

// NewRoleKind creates a new RoleKind object.
func NewRoleKind() *RoleKind {
	return &RoleKind{}
}

// OpenAPIModelName returns the OpenAPI model name for RoleKind.
func (RoleKind) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.RoleKind"
}

// +k8s:openapi-gen=true
type Access struct {
	// Granted to the plugin itself and delegated on caller tokens.
	Kinds []KindPermission `json:"kinds,omitempty"`
	// Delegated on caller tokens only.
	Delegated []KindPermission `json:"delegated,omitempty"`
	// Temporary legacy IAM action/scope grants.
	Permissions []Permission `json:"permissions,omitempty"`
}

// NewAccess creates a new Access object.
func NewAccess() *Access {
	return &Access{}
}

// OpenAPIModelName returns the OpenAPI model name for Access.
func (Access) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Access"
}

// +k8s:openapi-gen=true
type KindPermission struct {
	Group    string   `json:"group"`
	Resource string   `json:"resource"`
	Actions  []string `json:"actions,omitempty"`
}

// NewKindPermission creates a new KindPermission object.
func NewKindPermission() *KindPermission {
	return &KindPermission{}
}

// OpenAPIModelName returns the OpenAPI model name for KindPermission.
func (KindPermission) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.KindPermission"
}

// +k8s:openapi-gen=true
type Permission struct {
	Action string `json:"action"`
	Scope  string `json:"scope"`
}

// NewPermission creates a new Permission object.
func NewPermission() *Permission {
	return &Permission{}
}

// OpenAPIModelName returns the OpenAPI model name for Permission.
func (Permission) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Permission"
}

// +k8s:openapi-gen=true
type Spec struct {
	// ID identifies the plugin and its settings API group.
	Id          string  `json:"id"`
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Version     *string `json:"version,omitempty"`
	// APIs declares the plugin ID group, its .datasource.grafana.app group, and groups ending in .ext.grafana.app.
	Apis []API `json:"apis"`
	// Server declares that this plugin serves handlers over gRPC.
	Server bool `json:"server"`
	// Named background tasks available for target selection.
	Runnable []Runnable `json:"runnable,omitempty"`
	// Roles and requested permissions apply across every API version.
	Roles  *Roles  `json:"roles,omitempty"`
	Access *Access `json:"access,omitempty"`
}

// NewSpec creates a new Spec object.
func NewSpec() *Spec {
	return &Spec{
		Apis: []API{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for Spec.
func (Spec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.Spec"
}

// +k8s:openapi-gen=true
type V1alpha1RolesBindings struct {
	Viewer []string `json:"viewer,omitempty"`
	Editor []string `json:"editor,omitempty"`
	// TODO: Consider additional binding groups when host support is defined.
	Admin []string `json:"admin,omitempty"`
}

// NewV1alpha1RolesBindings creates a new V1alpha1RolesBindings object.
func NewV1alpha1RolesBindings() *V1alpha1RolesBindings {
	return &V1alpha1RolesBindings{}
}

// OpenAPIModelName returns the OpenAPI model name for V1alpha1RolesBindings.
func (V1alpha1RolesBindings) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.V1alpha1RolesBindings"
}
