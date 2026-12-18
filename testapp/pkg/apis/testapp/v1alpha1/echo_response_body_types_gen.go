// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// +k8s:openapi-gen=true
type EchoBody struct {
	Message string `json:"message"`
	Length  int64  `json:"length"`
}

// NewEchoBody creates a new EchoBody object.
func NewEchoBody() *EchoBody {
	return &EchoBody{}
}

// OpenAPIModelName returns the OpenAPI model name for EchoBody.
func (EchoBody) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testapp.v1alpha1.EchoBody"
}
