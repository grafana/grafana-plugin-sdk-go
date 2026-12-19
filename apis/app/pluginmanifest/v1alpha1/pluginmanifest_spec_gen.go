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
type Spec struct {
	// ID identifies the plugin and its settings API group.
	Id      string  `json:"id"`
	Name    *string `json:"name,omitempty"`
	Version *string `json:"version,omitempty"`
	// APIs declares the plugin ID group, its .datasource.grafana.app group, and groups ending in .ext.grafana.app.
	Apis []API `json:"apis"`
	// Server declares that this plugin serves handlers over gRPC.
	Server bool `json:"server"`
	// Named background tasks available for target selection.
	Runnable []Runnable `json:"runnable,omitempty"`
	// Temporary legacy IAM grants; this representation may be replaced.
	Permissions []V1alpha1SpecPermissions `json:"permissions,omitempty"`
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
type V1alpha1SpecPermissions struct {
	Action string `json:"action"`
	Scope  string `json:"scope"`
}

// NewV1alpha1SpecPermissions creates a new V1alpha1SpecPermissions object.
func NewV1alpha1SpecPermissions() *V1alpha1SpecPermissions {
	return &V1alpha1SpecPermissions{}
}

// OpenAPIModelName returns the OpenAPI model name for V1alpha1SpecPermissions.
func (V1alpha1SpecPermissions) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.app.pluginmanifest.v1alpha1.V1alpha1SpecPermissions"
}
