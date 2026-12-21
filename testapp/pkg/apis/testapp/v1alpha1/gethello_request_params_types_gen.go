// Code generated - EDITING IS FUTILE. DO NOT EDIT.

package v1alpha1

import (
	"fmt"
	"net/url"
	"unicode/utf8"
)

type GetHelloRequestParams struct {
	Name *string `json:"name,omitempty"`
}

// NewGetHelloRequestParams creates a new GetHelloRequestParams object.
func NewGetHelloRequestParams() *GetHelloRequestParams {
	return &GetHelloRequestParams{}
}

func (p GetHelloRequestParams) queryValues() (url.Values, error) {
	values := url.Values{}
	if p.Name != nil {
		if (*p.Name) != "" {
			if !utf8.ValidString((*p.Name)) {
				return nil, fmt.Errorf("query parameter %q: invalid UTF-8", "name")
			}
			values.Add("name", (*p.Name))
		}
	}
	return values, nil
}
