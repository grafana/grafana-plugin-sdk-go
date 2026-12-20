// Package grafanaclient calls Grafana's APIs on
// behalf of each request's caller, or as the plugin when there is no caller.
// It is experimental.
//
// Make one Client when the plugin starts, and pass each call the context of the
// request it is made for: the request's caller is who the API server sees.
// Background work without a caller uses the plugin's own identity. Grafana
// provides the connection settings when it starts the plugin:
//
//	client, err := grafanaclient.New()
//
// Each request's token is for the API it calls: the group of an
// /apis/<group>/... path, such as iam.grafana.app, or "grafana" for any other
// path. Use WithAudiences when an API expects a different audience:
//
//	client, err := grafanaclient.New(grafanaclient.WithAudiences("iam.grafana.app", "grafana"))
//
// Pass the incoming context to NewRequest in a handler, or the background
// task's context for work the plugin starts itself. The SDK handles authentication.
// A handler's calls act as its caller; wrap the context with auth.AsApp for
// work the app does on its own behalf, in the request's namespace.
// Background tasks must set auth.WithRequestNamespace, or explicitly opt into
// all namespaces permitted by the plugin's credentials with auth.WithAllNamespaces.
// Use /namespaces/{namespace}/ in API paths to insert the context's namespace.
//
// Available endpoints depend on the configured API server. In particular,
// legacy /api/* routes require a server that serves them; selecting the
// "grafana" audience does not make those routes available on an API router.
package grafanaclient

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
	"time"

	"github.com/grafana/authlib/authn"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
	processenv "github.com/grafana/grafana-plugin-sdk-go/v3/internal/env"
)

// ErrNoAPIServerURL means New has no base URL: env.APIAccessRouterURL
// is not set, and WithBaseURL was not used.
var ErrNoAPIServerURL = errors.New("no API server URL: set " + env.APIAccessRouterURL + ", or use WithBaseURL")

// Option configures New, overriding what the environment sets.
type Option func(*options)

type options struct {
	baseURL            string
	caFile             string
	insecureSkipVerify bool
	audiences          []string
	requireCaller      bool
	allNamespaces      bool
	exchanger          authn.TokenExchanger
	timeout            time.Duration
}

// envOptions are the options Grafana sets in the plugin's environment: the base
// URL from env.APIAccessRouterURL, the CA file from
// env.APIAccessCAFile, and skipping certificate checks if
// env.APIAccessInsecureTLS is "true", for local development.
func envOptions() options {
	return options{
		baseURL:            processenv.Get(env.APIAccessRouterURL),
		timeout:            30 * time.Second,
		caFile:             processenv.Get(env.APIAccessCAFile),
		insecureSkipVerify: processenv.Get(env.APIAccessInsecureTLS) == "true",
	}
}

// WithBaseURL sets the API server's root URL, without /apis, instead of
// env.APIAccessRouterURL. It may have a path, such as Grafana's sub-path.
func WithBaseURL(baseURL string) Option {
	return func(o *options) { o.baseURL = baseURL }
}

// WithAudiences sets the audiences of every request's token, for both caller
// and plugin requests, instead of taking each one from the request's URL.
// Empty entries are ignored, and with none the URL decides. When repeated,
// the last option wins.
func WithAudiences(audiences ...string) Option {
	audiences = append([]string(nil), audiences...)
	return func(o *options) { o.audiences = audiences }
}

// WithRequireCaller makes calls with no caller fail with auth.ErrNoCaller,
// instead of using the plugin's own identity. A call with a caller always acts
// for that caller; authentication failures return an error. Calls made with
// auth.AsApp fail too.
func WithRequireCaller() Option {
	return func(o *options) { o.requireCaller = true }
}

// WithAllNamespaces lets plugin calls whose context has no request namespace
// request every namespace permitted by the plugin's credentials, as if each
// context had auth.WithAllNamespaces. A concrete request namespace still takes
// precedence, and calls with a caller are unchanged.
func WithAllNamespaces() Option {
	return func(o *options) { o.allNamespaces = true }
}

// WithTokenExchanger exchanges each request's token with exchanger, instead
// of the credentials in the environment, which are then not read. It is for a
// host that runs the app in its own process, such as Grafana with its core
// apps, and signs the app's tokens itself. Callers and namespaces are handled
// as with the environment's exchange. exchanger is called for every request,
// so it should cache tokens. Use WithBaseURL for the host's API server: the
// CA and TLS settings still come from the environment.
func WithTokenExchanger(exchanger authn.TokenExchanger) Option {
	return func(o *options) { o.exchanger = exchanger }
}

// WithTimeout sets the total HTTP request timeout, including reading the response.
// The default is 30 seconds. Zero disables the timeout; negative values are invalid.
func WithTimeout(timeout time.Duration) Option {
	return func(o *options) { o.timeout = timeout }
}

// Client makes authenticated requests to Grafana. It is safe for concurrent use.
type Client struct {
	base          *url.URL
	http          *http.Client
	transport     *http.Transport
	allNamespaces bool
}

// New returns a client for the API server in env.APIAccessRouterURL,
// with the CA and TLS settings Grafana sets in the plugin's environment, and
// opts applied in order. Each call acts on behalf of the caller of the request
// its context belongs to, or as the plugin when there is no caller. New validates
// the connection settings and requires outgoing API credentials.
// Token exchange takes precedence. When no exchange is configured, the deprecated
// GF_API_ACCESS_BEARER_TOKEN is supported as a static plugin credential; it does
// not delegate callers and cannot be combined with WithRequireCaller.
func New(opts ...Option) (*Client, error) {
	o := envOptions()
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	if o.timeout < 0 {
		return nil, errors.New("HTTP timeout must not be negative")
	}
	if o.baseURL == "" {
		return nil, ErrNoAPIServerURL
	}
	base, err := url.Parse(o.baseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, errors.New("invalid base URL: an absolute http or https URL is required")
	}
	if base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
		return nil, errors.New("invalid base URL: credentials, query parameters and fragments are not supported")
	}
	if base.Path != "" && path.Clean(base.Path) != strings.TrimRight(base.Path, "/") && base.Path != "/" {
		return nil, errors.New("invalid base URL: the path must not contain dot segments or repeated slashes")
	}
	// The base URL is the root that paths such as /apis/... are under, so one
	// ending in /apis would make every call /apis/apis/...
	if strings.HasSuffix(strings.TrimRight(base.Path, "/"), "/apis") {
		return nil, errors.New("invalid base URL: the API server's root URL is required, without /apis")
	}
	wrap, err := authenticationTransport(o)
	if err != nil {
		return nil, err
	}
	transport, err := newAPIServerTransport(o.caFile, o.insecureSkipVerify)
	if err != nil {
		return nil, err
	}
	return &Client{
		base:          base,
		transport:     transport,
		allNamespaces: o.allNamespaces,
		http: &http.Client{
			Transport: wrap(transport),
			Timeout:   o.timeout,
			// Return redirects, so the token isn't sent on to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// CloseIdleConnections closes idle connections owned by this client. Active
// requests continue, and the client may be used again. Call this when releasing
// a managed instance or shutting down a plugin that owns the client.
func (c *Client) CloseIdleConnections() {
	if c.transport != nil {
		c.transport.CloseIdleConnections()
	}
}

// NewRequest returns a request to path under the base URL, such as
// /apis/iam.grafana.app/v0alpha1/namespaces/{namespace}/teams, for the
// caller of the request ctx belongs to. path must start with "/", and may have a
// query; ".." cannot leave the base URL. Send it with Do.
// A {namespace} path segment immediately after namespaces is replaced with the
// concrete namespace from ctx, or returns auth.ErrNamespace if none is available.
// Literal namespaces are sent as supplied; prefer the placeholder for tenant calls.
func (c *Client) NewRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	// Encode literal braces before parsing so they do not invalidate RawPath
	// and discard other escapes, such as an encoded slash in a resource name.
	pathPart, query, hasQuery := strings.Cut(path, "?")
	path = strings.NewReplacer("{", "%7B", "}", "%7D").Replace(pathPart)
	if hasQuery {
		path += "?" + query
	}
	target, err := c.resolve(path)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	segments := strings.Split(req.URL.EscapedPath(), "/")
	for i := 1; i < len(segments); i++ {
		segment, _ := url.PathUnescape(segments[i])
		previous, _ := url.PathUnescape(segments[i-1])
		if previous != "namespaces" || segment != "{namespace}" {
			continue
		}
		namespace, err := auth.RequestNamespace(ctx)
		if err != nil {
			return nil, err
		}
		switch namespace {
		case "*":
			return nil, fmt.Errorf("%w: namespace must be a concrete namespace, not '*'", auth.ErrNamespace)
		case ".", "..":
			return nil, fmt.Errorf("%w: namespace may not contain path traversal", auth.ErrNamespace)
		}
		// A namespace occupies one path segment, including after URL decoding.
		if strings.ContainsAny(namespace, "/\\") {
			return nil, fmt.Errorf("%w: namespace must be a single path segment", auth.ErrNamespace)
		}
		segments[i] = url.PathEscape(namespace)
	}
	req.URL.RawPath = strings.Join(segments, "/")
	req.URL.Path, err = url.PathUnescape(req.URL.RawPath)
	if err != nil {
		return nil, err
	}
	return req, nil
}

// Do sends req as the caller in its context, or as the plugin when there is no
// caller. The status and body are yours; close the body. Requests must stay
// under the configured base URL. Redirects are returned without following them.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	if req == nil {
		return nil, errors.New("nil request")
	}
	if !c.underBase(req.URL) || (req.Host != "" && req.Host != c.base.Host) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, fmt.Errorf("only requests under %s with a matching Host are served", c.base.Redacted())
	}
	if c.allNamespaces {
		req = req.WithContext(auth.WithAllNamespaces(req.Context()))
	}
	return c.http.Do(req)
}

// underBase reports whether u is the base URL or below it: the same scheme and
// host, and the base's path or one under it.
func (c *Client) underBase(u *url.URL) bool {
	if u == nil || u.Scheme != c.base.Scheme || u.Host != c.base.Host || u.Opaque != "" || u.User != nil {
		return false
	}
	basePath := strings.TrimRight(c.base.Path, "/")
	if u.Path != basePath && !strings.HasPrefix(u.Path, basePath+"/") {
		return false
	}
	// Check the decoded, cleaned path too: a server or proxy can normalize
	// dot segments and escaped separators before routing the request.
	cleaned := path.Clean("/" + u.Path)
	return cleaned == basePath || strings.HasPrefix(cleaned, basePath+"/")
}

func (c *Client) resolve(requestPath string) (string, error) {
	// "//host/..." would name another host.
	if !strings.HasPrefix(requestPath, "/") || strings.HasPrefix(requestPath, "//") {
		return "", fmt.Errorf("path %q: a path starting with a single / is required", requestPath)
	}
	rel, err := url.Parse(requestPath)
	if err != nil || rel.Scheme != "" || rel.Host != "" {
		return "", fmt.Errorf("path %q: not a path under the base URL", requestPath)
	}
	// Cleaning a rooted path resolves "..", and never above "/", so the joined
	// path stays under the base's. Keep a trailing slash, which some APIs need.
	cleaned := path.Clean(rel.EscapedPath())
	if strings.HasSuffix(rel.EscapedPath(), "/") && cleaned != "/" {
		cleaned += "/"
	}
	target := *c.base
	target.RawPath = strings.TrimRight(c.base.EscapedPath(), "/") + cleaned
	target.Path, err = url.PathUnescape(target.RawPath)
	if err != nil || !c.underBase(&target) {
		return "", fmt.Errorf("path %q: not a path under the base URL", requestPath)
	}
	target.RawQuery, target.ForceQuery = rel.RawQuery, rel.ForceQuery
	return target.String(), nil
}

// maxIdleConnsPerHost is how many idle connections to the API server are kept
// for reuse, as http.Transport's MaxIdleConns already allows.
const maxIdleConnsPerHost = 100

func newAPIServerTransport(caFile string, insecureSkipVerify bool) (*http.Transport, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Every call goes to the one API server. The default keeps two idle
	// connections per host, so concurrent calls would each open a new one.
	transport.MaxIdleConnsPerHost = maxIdleConnsPerHost
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pem, err := os.ReadFile(caFile) //nolint:gosec // set by the deployment
		if err != nil {
			return nil, fmt.Errorf("read CA file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("CA file %s has no certificates", caFile)
		}
		tlsConfig.RootCAs = pool
	}
	tlsConfig.InsecureSkipVerify = insecureSkipVerify //nolint:gosec // for local development
	transport.TLSClientConfig = tlsConfig
	return transport, nil
}
