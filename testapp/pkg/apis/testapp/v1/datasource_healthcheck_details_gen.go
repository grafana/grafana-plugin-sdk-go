// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

// The details schema
type DataSourceHealthCheckDetails struct {
	Application string                                 `json:"application"`
	Features    DataSourceV1HealthCheckDetailsFeatures `json:"features"`
}

// NewDataSourceHealthCheckDetails creates a new DataSourceHealthCheckDetails object.
func NewDataSourceHealthCheckDetails() *DataSourceHealthCheckDetails {
	return &DataSourceHealthCheckDetails{
		Features: *NewDataSourceV1HealthCheckDetailsFeatures(),
	}
}

// OpenAPIModelName returns the OpenAPI model name for DataSourceHealthCheckDetails.
func (DataSourceHealthCheckDetails) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v4.testapp.pkg.apis.testapp.v1.DataSourceHealthCheckDetails"
}

type DataSourceV1HealthCheckDetailsFeatures struct {
	RulerApiEnabled bool `json:"rulerApiEnabled"`
}

// NewDataSourceV1HealthCheckDetailsFeatures creates a new DataSourceV1HealthCheckDetailsFeatures object.
func NewDataSourceV1HealthCheckDetailsFeatures() *DataSourceV1HealthCheckDetailsFeatures {
	return &DataSourceV1HealthCheckDetailsFeatures{}
}

// OpenAPIModelName returns the OpenAPI model name for DataSourceV1HealthCheckDetailsFeatures.
func (DataSourceV1HealthCheckDetailsFeatures) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v4.testapp.pkg.apis.testapp.v1.DataSourceV1HealthCheckDetailsFeatures"
}
