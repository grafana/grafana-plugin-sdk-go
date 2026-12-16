// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

// +k8s:openapi-gen=true
type GetSettingsResourceConfigBody struct {
	Url string `json:"url"`
}

// NewGetSettingsResourceConfigBody creates a new GetSettingsResourceConfigBody object.
func NewGetSettingsResourceConfigBody() *GetSettingsResourceConfigBody {
	return &GetSettingsResourceConfigBody{}
}

// OpenAPIModelName returns the OpenAPI model name for GetSettingsResourceConfigBody.
func (GetSettingsResourceConfigBody) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v4.testapp.pkg.apis.testapp.v1.GetSettingsResourceConfigBody"
}
