// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v0alpha1

// The details schema
type DataSourceHealthCheckDetails struct {
	Application string                                       `json:"application"`
	Features    DataSourceV0alpha1HealthCheckDetailsFeatures `json:"features"`
}

// NewDataSourceHealthCheckDetails creates a new DataSourceHealthCheckDetails object.
func NewDataSourceHealthCheckDetails() *DataSourceHealthCheckDetails {
	return &DataSourceHealthCheckDetails{
		Features: *NewDataSourceV0alpha1HealthCheckDetailsFeatures(),
	}
}

// OpenAPIModelName returns the OpenAPI model name for DataSourceHealthCheckDetails.
func (DataSourceHealthCheckDetails) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappappdatasource.v0alpha1.DataSourceHealthCheckDetails"
}

type DataSourceV0alpha1HealthCheckDetailsFeatures struct {
	RulerApiEnabled bool `json:"rulerApiEnabled"`
}

// NewDataSourceV0alpha1HealthCheckDetailsFeatures creates a new DataSourceV0alpha1HealthCheckDetailsFeatures object.
func NewDataSourceV0alpha1HealthCheckDetailsFeatures() *DataSourceV0alpha1HealthCheckDetailsFeatures {
	return &DataSourceV0alpha1HealthCheckDetailsFeatures{}
}

// OpenAPIModelName returns the OpenAPI model name for DataSourceV0alpha1HealthCheckDetailsFeatures.
func (DataSourceV0alpha1HealthCheckDetailsFeatures) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappappdatasource.v0alpha1.DataSourceV0alpha1HealthCheckDetailsFeatures"
}
