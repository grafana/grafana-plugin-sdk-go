// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

type WidgetPresetSpec struct {
	Title string               `json:"title"`
	Size  WidgetPresetSpecSize `json:"size"`
}

// NewWidgetPresetSpec creates a new WidgetPresetSpec object.
func NewWidgetPresetSpec() *WidgetPresetSpec {
	return &WidgetPresetSpec{}
}

// OpenAPIModelName returns the OpenAPI model name for WidgetPresetSpec.
func (WidgetPresetSpec) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.WidgetPresetSpec"
}

type WidgetPresetSpecSize string

const (
	WidgetPresetSpecSizeSmall  WidgetPresetSpecSize = "small"
	WidgetPresetSpecSizeMedium WidgetPresetSpecSize = "medium"
	WidgetPresetSpecSizeLarge  WidgetPresetSpecSize = "large"
)

// OpenAPIModelName returns the OpenAPI model name for WidgetPresetSpecSize.
func (WidgetPresetSpecSize) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.WidgetPresetSpecSize"
}
