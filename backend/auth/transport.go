package auth

import (
	"net/http"
	"strings"
)

// NewTransport sends each request with a token for audiences that acts on
// behalf of the caller of the request's context, in both AccessTokenHeader and
// "Authorization: Bearer". X-Grafana-Id is removed. A request with no usable
// caller fails. A nil base is http.DefaultTransport.
//
// It sends the token wherever the request goes, so use it only for the services
// audiences names, and don't follow redirects to other hosts.
func NewTransport(base http.RoundTripper, audiences ...string) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &tokenTransport{base: base, audiences: append([]string(nil), audiences...)}
}

type tokenTransport struct {
	base      http.RoundTripper
	audiences []string
}

func (t *tokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := TokenFor(req.Context(), t.audiences...)
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	req = req.Clone(req.Context())
	for name := range req.Header {
		if strings.EqualFold(name, "X-Grafana-Id") || strings.EqualFold(name, AccessTokenHeader) || strings.EqualFold(name, "Authorization") {
			delete(req.Header, name)
		}
	}
	req.Header.Set(AccessTokenHeader, token)
	req.Header.Set("Authorization", "Bearer "+token)
	return t.base.RoundTrip(req)
}
