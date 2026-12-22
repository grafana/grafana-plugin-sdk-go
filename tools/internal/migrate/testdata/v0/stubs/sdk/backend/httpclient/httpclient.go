// Package httpclient is a stub of plugin SDK v0's httpclient package.
package httpclient

import "net/http"

// Options are an HTTP client's options.
type Options struct {
	Header http.Header
}

// New returns an HTTP client.
func New(opts ...Options) (*http.Client, error) { return http.DefaultClient, nil }
