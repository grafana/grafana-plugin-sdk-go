// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

// +k8s:openapi-gen=true
type WidgetSpec struct {
	Title string         `json:"title"`
	Size  WidgetSpecSize `json:"size"`
	Tags  []string       `json:"tags,omitempty"`
}

// NewWidgetSpec creates a new WidgetSpec object.
func NewWidgetSpec() *WidgetSpec {
	return &WidgetSpec{}
}

// OpenAPIModelName returns the OpenAPI model name for WidgetSpec.
func (WidgetSpec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.WidgetSpec"
}

// +k8s:openapi-gen=true
type WidgetSpecSize string

const (
	WidgetSpecSizeSmall  WidgetSpecSize = "small"
	WidgetSpecSizeMedium WidgetSpecSize = "medium"
	WidgetSpecSizeLarge  WidgetSpecSize = "large"
)

// OpenAPIModelName returns the OpenAPI model name for WidgetSpecSize.
func (WidgetSpecSize) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.WidgetSpecSize"
}
