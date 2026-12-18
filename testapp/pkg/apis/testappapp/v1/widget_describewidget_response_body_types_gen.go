// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

// +k8s:openapi-gen=true
type DescribeWidgetBody struct {
	Description string `json:"description"`
}

// NewDescribeWidgetBody creates a new DescribeWidgetBody object.
func NewDescribeWidgetBody() *DescribeWidgetBody {
	return &DescribeWidgetBody{}
}

// OpenAPIModelName returns the OpenAPI model name for DescribeWidgetBody.
func (DescribeWidgetBody) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.DescribeWidgetBody"
}
