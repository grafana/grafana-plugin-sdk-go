// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// Each group is an independently versioned APIDefinition document.
// +k8s:openapi-gen=true
type PluginManifestAPI struct {
	ApiVersion string                 `json:"apiVersion"`
	Kind       string                 `json:"kind"`
	Metadata   map[string]interface{} `json:"metadata,omitempty"`
	Spec       map[string]interface{} `json:"spec"`
	Status     map[string]interface{} `json:"status,omitempty"`
}

// NewPluginManifestAPI creates a new PluginManifestAPI object.
func NewPluginManifestAPI() *PluginManifestAPI {
	return &PluginManifestAPI{
		Kind: "APIDefinition",
		Spec: map[string]interface{}{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestAPI.
func (PluginManifestAPI) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.PluginManifestAPI"
}

// +k8s:openapi-gen=true
type PluginManifestRunnable struct {
	// The runnables target identifier
	Target string `json:"target"`
	// Explain what the target does (if non obvious from the target name)
	// TODO, this could have permissions declared that are different than the server required permissions
	Description *string `json:"description,omitempty"`
}

// NewPluginManifestRunnable creates a new PluginManifestRunnable object.
func NewPluginManifestRunnable() *PluginManifestRunnable {
	return &PluginManifestRunnable{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestRunnable.
func (PluginManifestRunnable) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.PluginManifestRunnable"
}

// +k8s:openapi-gen=true
type PluginManifestSpec struct {
	// ID identifies the plugin and its settings API group.
	Id      string  `json:"id"`
	Name    *string `json:"name,omitempty"`
	Version *string `json:"version,omitempty"`
	// APIs declares the plugin ID group, its .datasource.grafana.app group, and groups ending in .ext.grafana.app.
	Apis []PluginManifestAPI `json:"apis"`
	// Server declares that this plugin serves handlers over gRPC.
	Server bool `json:"server"`
	// Named background tasks available for target selection.
	Runnable []PluginManifestRunnable `json:"runnable,omitempty"`
	// Temporary legacy IAM grants; this representation may be replaced.
	Permissions []PluginManifestV1alpha1SpecPermissions `json:"permissions,omitempty"`
}

// NewPluginManifestSpec creates a new PluginManifestSpec object.
func NewPluginManifestSpec() *PluginManifestSpec {
	return &PluginManifestSpec{
		Apis: []PluginManifestAPI{},
	}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestSpec.
func (PluginManifestSpec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.PluginManifestSpec"
}

// +k8s:openapi-gen=true
type PluginManifestV1alpha1SpecPermissions struct {
	Action string `json:"action"`
	Scope  string `json:"scope"`
}

// NewPluginManifestV1alpha1SpecPermissions creates a new PluginManifestV1alpha1SpecPermissions object.
func NewPluginManifestV1alpha1SpecPermissions() *PluginManifestV1alpha1SpecPermissions {
	return &PluginManifestV1alpha1SpecPermissions{}
}

// OpenAPIModelName returns the OpenAPI model name for PluginManifestV1alpha1SpecPermissions.
func (PluginManifestV1alpha1SpecPermissions) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.apis.plugins.pluginmanifest.v1alpha1.PluginManifestV1alpha1SpecPermissions"
}
