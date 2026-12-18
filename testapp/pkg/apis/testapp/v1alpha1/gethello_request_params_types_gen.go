// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

type GetHelloRequestParams struct {
	Name *string `json:"name,omitempty"`
}

// NewGetHelloRequestParams creates a new GetHelloRequestParams object.
func NewGetHelloRequestParams() *GetHelloRequestParams {
	return &GetHelloRequestParams{}
}

// OpenAPIModelName returns the OpenAPI model name for GetHelloRequestParams.
func (GetHelloRequestParams) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testapp.v1alpha1.GetHelloRequestParams"
}
