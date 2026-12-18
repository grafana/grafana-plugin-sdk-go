// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// +k8s:openapi-gen=true
type WidgetSpec struct {
	Title string `json:"title"`
	// size is in centimeters.
	Size int64 `json:"size"`
}

// NewWidgetSpec creates a new WidgetSpec object.
func NewWidgetSpec() *WidgetSpec {
	return &WidgetSpec{}
}

// OpenAPIModelName returns the OpenAPI model name for WidgetSpec.
func (WidgetSpec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1alpha1.WidgetSpec"
}
