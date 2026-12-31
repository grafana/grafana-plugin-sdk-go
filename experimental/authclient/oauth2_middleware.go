package authclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
	"golang.org/x/oauth2/jwt"

	"github.com/grafana/grafana-plugin-sdk-go/backend/httpclient"
)

// OAuth2MiddlewareName is the middleware name used by NewOAuth2Middleware.
const OAuth2MiddlewareName = "oauth2"

// errNoRedirect stops the token HTTP client from following redirects. After a failed
// header-style attempt the client credentials would otherwise be re-sent in the request
// body to the redirect target, which can leak the secret to an unexpected host.
var errNoRedirect = errors.New("authclient: refusing to follow redirect on oauth2 token request")

// NewOAuth2Middleware returns an httpclient.Middleware that fetches an OAuth2 access token
// and attaches it as an Authorization: Bearer header to each outgoing request. It is the
// middleware counterpart of New with AuthMethodOAuth2: where New builds a dedicated
// *http.Client whose token request is sent through the whole client (and therefore through
// any custom-header or forced-method middleware), this middleware sends the token request
// through next only.
//
// Install it as the LAST (innermost) middleware so that next is the base transport (TLS and
// secure socks proxy). That keeps the caller's custom headers, basic-auth credentials and
// any request rewriting off the token endpoint, while still honoring the TLS/proxy
// configuration. See httpclient.Options.ConfigureMiddleware for installing a middleware
// after the default chain.
//
// Token caching, expiry-based refresh and single-flight (concurrent requests share one
// in-flight token request) are provided by x/oauth2's reuse token source. Each token
// request is bounded by the client timeout (opts.Timeouts.Timeout) so that one slow token
// endpoint cannot hold requests past their deadline, and redirects on the token request are
// refused so the client secret is not re-sent to a redirect target.
func NewOAuth2Middleware(options OAuth2Options) httpclient.Middleware {
	return httpclient.NamedMiddlewareFunc(OAuth2MiddlewareName, func(opts httpclient.Options, next http.RoundTripper) http.RoundTripper {
		var timeout time.Duration
		if opts.Timeouts != nil {
			timeout = opts.Timeouts.Timeout
		}

		tokenClient := &http.Client{
			Transport: next,
			Timeout:   timeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return errNoRedirect
			},
		}
		ctx := context.WithValue(context.Background(), oauth2.HTTPClient, tokenClient)

		source, err := oauth2TokenSource(ctx, options)
		if err != nil {
			return errorRoundTripper{err: err}
		}

		return &oauth2.Transport{Base: next, Source: source}
	})
}

// oauth2TokenSource builds a cached token source for the configured OAuth2 grant. The
// returned source is safe for concurrent use and refreshes the token when it expires.
func oauth2TokenSource(ctx context.Context, options OAuth2Options) (oauth2.TokenSource, error) {
	switch options.OAuth2Type {
	case OAuth2TypeClientCredentials:
		cfg := &clientcredentials.Config{
			ClientID:       options.ClientID,
			ClientSecret:   options.ClientSecret,
			TokenURL:       options.TokenURL,
			Scopes:         sanitizeOAuth2Scopes(options),
			EndpointParams: sanitizeOAuth2EndpointParams(options),
			AuthStyle:      options.AuthStyle,
		}
		return cfg.TokenSource(ctx), nil
	case OAuth2TypeJWT:
		cfg := &jwt.Config{
			Email:        options.Email,
			Subject:      options.Subject,
			PrivateKey:   options.PrivateKey,
			PrivateKeyID: options.PrivateKeyID,
			TokenURL:     options.TokenURL,
			Scopes:       sanitizeOAuth2Scopes(options),
		}
		return cfg.TokenSource(ctx), nil
	default:
		return nil, fmt.Errorf("invalid/empty oauth2 type (%s)", options.OAuth2Type)
	}
}

// errorRoundTripper fails every request with the same error. It lets NewOAuth2Middleware
// surface a configuration error at request time, since a middleware cannot return one.
type errorRoundTripper struct {
	err error
}

func (rt errorRoundTripper) RoundTrip(_ *http.Request) (*http.Response, error) {
	return nil, rt.err
}
