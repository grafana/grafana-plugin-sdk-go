// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

type GetHelloResponse struct {
	Message   string `json:"message"`
	Namespace string `json:"namespace"`
	// user is the caller's identity, from the access token.
	User string `json:"user"`
}

// NewGetHelloResponse creates a new GetHelloResponse object.
func NewGetHelloResponse() *GetHelloResponse {
	return &GetHelloResponse{}
}
