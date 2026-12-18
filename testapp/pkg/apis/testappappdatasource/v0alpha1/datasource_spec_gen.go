// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v0alpha1

// +k8s:openapi-gen=true
type DataSourceSpec struct {
	Title    string                         `json:"title"`
	Url      string                         `json:"url"`
	JsonData DataSourceV0alpha1SpecJsonData `json:"jsonData"`
}

// NewDataSourceSpec creates a new DataSourceSpec object.
func NewDataSourceSpec() *DataSourceSpec {
	return &DataSourceSpec{
		JsonData: *NewDataSourceV0alpha1SpecJsonData(),
	}
}

// OpenAPIModelName returns the OpenAPI model name for DataSourceSpec.
func (DataSourceSpec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappappdatasource.v0alpha1.DataSourceSpec"
}

// +k8s:openapi-gen=true
type DataSourceV0alpha1SpecJsonData struct {
	Region *string `json:"region,omitempty"`
}

// NewDataSourceV0alpha1SpecJsonData creates a new DataSourceV0alpha1SpecJsonData object.
func NewDataSourceV0alpha1SpecJsonData() *DataSourceV0alpha1SpecJsonData {
	return &DataSourceV0alpha1SpecJsonData{}
}

// OpenAPIModelName returns the OpenAPI model name for DataSourceV0alpha1SpecJsonData.
func (DataSourceV0alpha1SpecJsonData) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappappdatasource.v0alpha1.DataSourceV0alpha1SpecJsonData"
}
