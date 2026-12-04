// Package grafana calls Grafana's APIs on behalf of the caller of a plugin request.
package grafana

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/backend/auth"
)

// ErrNoAPIServerURL means auth.EnvVarAPIAccessRouterURL is not set.
var ErrNoAPIServerURL = errors.New("no API server URL: set " + auth.EnvVarAPIAccessRouterURL)

const (
	defaultAudience = "grafana"
	apisPrefix      = "/apis/"
	placeholder     = "{namespace}"
)

// Client calls the /apis/... APIs of the API server in
// auth.EnvVarAPIAccessRouterURL, on behalf of the caller of the request it was
// made for. The legacy /api/... endpoints are not served there.
type Client struct {
	base      *url.URL
	http      *http.Client
	namespace string
}

type config struct{ audiences []string }

// Option configures a Client.
type Option func(*config)

// WithAudiences sets the audiences of the client's tokens, "grafana" by default.
// The plugin's CAP must allow them.
func WithAudiences(audiences ...string) Option {
	return func(c *config) { c.audiences = audiences }
}

// ClientFor returns a client for the request ctx belongs to. It fails if the
// request has no caller or namespace, or the plugin has no token exchange
// credentials or API server configured. Use the request's ctx for the calls.
func ClientFor(ctx context.Context, opts ...Option) (*Client, error) {
	namespace, err := auth.Check(ctx)
	if err != nil {
		return nil, err
	}
	raw := auth.GetEnv(auth.EnvVarAPIAccessRouterURL)
	if raw == "" {
		return nil, ErrNoAPIServerURL
	}
	base, err := url.Parse(raw)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, fmt.Errorf("invalid %s: an absolute http or https URL is required", auth.EnvVarAPIAccessRouterURL)
	}
	transport, err := apiServerTransport()
	if err != nil {
		return nil, err
	}
	cfg := config{}
	for _, opt := range opts {
		opt(&cfg)
	}
	audiences := []string{}
	for _, audience := range cfg.audiences {
		if audience != "" {
			audiences = append(audiences, audience)
		}
	}
	if len(audiences) == 0 {
		audiences = []string{defaultAudience}
	}
	return &Client{
		base:      base,
		namespace: namespace,
		http: &http.Client{
			Transport: auth.NewTransport(transport, audiences...),
			Timeout:   30 * time.Second,
			// Return redirects, so the token isn't sent on to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// NewRequest returns a request to path, which must start with /apis/ and may
// contain "{namespace}", the request's namespace. Send it with Do.
func (c *Client) NewRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	target, err := c.resolve(path)
	if err != nil {
		return nil, err
	}
	return http.NewRequestWithContext(ctx, method, target, body)
}

// Do sends req with a token for the caller of the request req's context belongs
// to. The status and body are yours; close the body. It refuses a request for
// anywhere but the API server's /apis/, so the token can't be sent elsewhere.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != c.base.Scheme || req.URL.Host != c.base.Host || !strings.HasPrefix(req.URL.Path, strings.TrimRight(c.base.Path, "/")+apisPrefix) {
		return nil, fmt.Errorf("request to %s: only %s%s on the API server is served", req.URL.Redacted(), c.base.Host, apisPrefix)
	}
	return c.http.Do(req)
}

func (c *Client) resolve(requestPath string) (string, error) {
	if !strings.HasPrefix(requestPath, apisPrefix) {
		return "", fmt.Errorf("path %q: only paths under /apis/ are served, not the legacy /api/ endpoints", requestPath)
	}
	requestPath = strings.ReplaceAll(requestPath, placeholder, url.PathEscape(c.namespace))
	rel, err := url.Parse(requestPath)
	if err != nil || rel.Scheme != "" || rel.Host != "" {
		return "", fmt.Errorf("path %q: not a path on the API server", requestPath)
	}
	// Cleaning resolves "..", which must not leave /apis/.
	basePath := strings.TrimRight(c.base.Path, "/")
	joined := basePath + path.Clean(rel.Path)
	if !strings.HasPrefix(joined, basePath+apisPrefix) {
		return "", fmt.Errorf("path %q: it must stay under /apis/", requestPath)
	}
	target := *c.base
	target.Path, target.RawPath, target.RawQuery = joined, "", rel.RawQuery
	return target.String(), nil
}

// apiServerTransport is shared, as the CA and TLS settings don't change.
var apiServerTransport = sync.OnceValues(newAPIServerTransport)

func newAPIServerTransport() (http.RoundTripper, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile := auth.GetEnv(auth.EnvVarAPIAccessCAFile); caFile != "" {
		pem, err := os.ReadFile(caFile) //nolint:gosec // set by the deployment
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", auth.EnvVarAPIAccessCAFile, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s has no certificates", auth.EnvVarAPIAccessCAFile)
		}
		tlsConfig.RootCAs = pool
	}
	tlsConfig.InsecureSkipVerify = auth.GetEnv(auth.EnvVarAPIAccessInsecureTLS) == "true" //nolint:gosec // for local development
	transport.TLSClientConfig = tlsConfig
	return transport, nil
}
