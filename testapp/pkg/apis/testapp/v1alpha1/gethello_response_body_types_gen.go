// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

// +k8s:openapi-gen=true
type GetHelloBody struct {
	Message   string `json:"message"`
	Namespace string `json:"namespace"`
	// user is the caller's identity, from the access token.
	User string `json:"user"`
}

// NewGetHelloBody creates a new GetHelloBody object.
func NewGetHelloBody() *GetHelloBody {
	return &GetHelloBody{}
}

// OpenAPIModelName returns the OpenAPI model name for GetHelloBody.
func (GetHelloBody) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testapp.v1alpha1.GetHelloBody"
}
