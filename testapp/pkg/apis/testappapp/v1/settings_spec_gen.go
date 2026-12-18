// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

// +k8s:openapi-gen=true
type SettingsSpec struct {
	// The service the plugin connects to. These fields live directly in spec.
	Endpoint string `json:"endpoint"`
	Retries  *int64 `json:"retries,omitempty"`
}

// NewSettingsSpec creates a new SettingsSpec object.
func NewSettingsSpec() *SettingsSpec {
	return &SettingsSpec{}
}

// OpenAPIModelName returns the OpenAPI model name for SettingsSpec.
func (SettingsSpec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.SettingsSpec"
}
