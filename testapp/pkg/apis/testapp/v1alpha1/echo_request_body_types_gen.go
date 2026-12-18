// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

type EchoRequestBody struct {
	Message string `json:"message"`
}

// NewEchoRequestBody creates a new EchoRequestBody object.
func NewEchoRequestBody() *EchoRequestBody {
	return &EchoRequestBody{}
}

// OpenAPIModelName returns the OpenAPI model name for EchoRequestBody.
func (EchoRequestBody) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testapp.v1alpha1.EchoRequestBody"
}
