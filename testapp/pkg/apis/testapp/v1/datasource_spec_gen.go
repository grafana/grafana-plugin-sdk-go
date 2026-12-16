// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

// +k8s:openapi-gen=true
type DataSourceSpec struct {
	Title    string                   `json:"title"`
	Url      string                   `json:"url"`
	JsonData DataSourceV1SpecJsonData `json:"jsonData"`
}

// NewDataSourceSpec creates a new DataSourceSpec object.
func NewDataSourceSpec() *DataSourceSpec {
	return &DataSourceSpec{
		JsonData: *NewDataSourceV1SpecJsonData(),
	}
}

// OpenAPIModelName returns the OpenAPI model name for DataSourceSpec.
func (DataSourceSpec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testapp.v1.DataSourceSpec"
}

// +k8s:openapi-gen=true
type DataSourceV1SpecJsonData struct {
	Region *string `json:"region,omitempty"`
}

// NewDataSourceV1SpecJsonData creates a new DataSourceV1SpecJsonData object.
func NewDataSourceV1SpecJsonData() *DataSourceV1SpecJsonData {
	return &DataSourceV1SpecJsonData{}
}

// OpenAPIModelName returns the OpenAPI model name for DataSourceV1SpecJsonData.
func (DataSourceV1SpecJsonData) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testapp.v1.DataSourceV1SpecJsonData"
}
