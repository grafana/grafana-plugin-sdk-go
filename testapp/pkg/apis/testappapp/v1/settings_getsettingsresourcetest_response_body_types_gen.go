// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1

// +k8s:openapi-gen=true
type GetSettingsResourceTestBody struct {
	Url string `json:"url"`
}

// NewGetSettingsResourceTestBody creates a new GetSettingsResourceTestBody object.
func NewGetSettingsResourceTestBody() *GetSettingsResourceTestBody {
	return &GetSettingsResourceTestBody{}
}

// OpenAPIModelName returns the OpenAPI model name for GetSettingsResourceTestBody.
func (GetSettingsResourceTestBody) OpenAPIModelName() string {
	return "com.github.grafana.grafana-plugin-sdk-go.v3.testapp.pkg.apis.testappapp.v1.GetSettingsResourceTestBody"
}
