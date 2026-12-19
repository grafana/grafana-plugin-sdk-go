package resourceclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// APIClient sends HTTP requests to Grafana's Kubernetes-shaped APIs under /apis.
// The clients in this package build requests with NewRequest and send them with Do.
//
// In a plugin, use the client grafanaclient.New returns,
// which authenticates each request as the caller in its context, or as the plugin. NewHTTPAPIClient
// adapts any *http.Client, for tests and for servers that need no Grafana authentication.
//
// An implementation may route requests by path, for example to send each API group to its own server.
type APIClient interface {
	// NewRequest returns a request to path, below the API server's root URL. path starts with "/",
	// such as /apis/<group>/<version>/namespaces/<namespace>/<resource>, and may have a query.
	NewRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error)
	// Do sends a request made by NewRequest. The caller closes the response body.
	Do(req *http.Request) (*http.Response, error)
}

// NewHTTPAPIClient returns an APIClient for the API server at baseURL (its root URL, without /apis),
// which sends requests with client, or http.DefaultClient when client is nil. It adds no authentication
// of its own: configure that on client's transport.
func NewHTTPAPIClient(baseURL string, client *http.Client) (APIClient, error) {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}
	if (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, errors.New("invalid base URL: an absolute http or https URL is required")
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &httpAPIClient{base: base, client: client}, nil
}

type httpAPIClient struct {
	base   *url.URL
	client *http.Client
}

func (c *httpAPIClient) NewRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("path %q: a path starting with / is required", path)
	}
	rel, err := url.Parse(path)
	if err != nil || rel.Scheme != "" || rel.Host != "" {
		return nil, fmt.Errorf("path %q: not a path below the base URL", path)
	}
	target := *c.base
	target.RawPath = strings.TrimRight(c.base.EscapedPath(), "/") + rel.EscapedPath()
	target.Path, err = url.PathUnescape(target.RawPath)
	if err != nil {
		return nil, err
	}
	target.RawQuery = rel.RawQuery
	// Let net/http initialize body replay, content length, method and context without
	// serializing and parsing the URL we already built.
	req, err := http.NewRequestWithContext(ctx, method, "", body)
	if err != nil {
		return nil, err
	}
	// Match net/http's normalization of an explicitly empty port.
	target.Host = strings.TrimSuffix(target.Host, ":")
	req.URL = &target
	req.Host = target.Host
	return req, nil
}

func (c *httpAPIClient) Do(req *http.Request) (*http.Response, error) {
	return c.client.Do(req)
}
