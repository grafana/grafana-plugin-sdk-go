// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

// The details schema
type SettingsHealthCheckDetails struct {
	Application string                               `json:"application"`
	Features    SettingsV1HealthCheckDetailsFeatures `json:"features"`
}

// NewSettingsHealthCheckDetails creates a new SettingsHealthCheckDetails object.
func NewSettingsHealthCheckDetails() *SettingsHealthCheckDetails {
	return &SettingsHealthCheckDetails{
		Features: *NewSettingsV1HealthCheckDetailsFeatures(),
	}
}

// OpenAPIModelName returns the OpenAPI model name for SettingsHealthCheckDetails.
func (SettingsHealthCheckDetails) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.SettingsHealthCheckDetails"
}

type SettingsV1HealthCheckDetailsFeatures struct {
	RulerApiEnabled bool `json:"rulerApiEnabled"`
}

// NewSettingsV1HealthCheckDetailsFeatures creates a new SettingsV1HealthCheckDetailsFeatures object.
func NewSettingsV1HealthCheckDetailsFeatures() *SettingsV1HealthCheckDetailsFeatures {
	return &SettingsV1HealthCheckDetailsFeatures{}
}

// OpenAPIModelName returns the OpenAPI model name for SettingsV1HealthCheckDetailsFeatures.
func (SettingsV1HealthCheckDetailsFeatures) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.SettingsV1HealthCheckDetailsFeatures"
}
