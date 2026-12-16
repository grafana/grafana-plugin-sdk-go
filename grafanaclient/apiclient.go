package grafanaclient

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/apiclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

// NewAPIClient returns the client a plugin uses to call Grafana's API server (its /apis), built
// from the environment Grafana starts the plugin with. Build resource clients on it with
// apiclient.NewClientRegistry. Pass the client to handlers that need API access.
//
// It reads:
// - GF_API_ACCESS_ROUTER_URL
// - GF_API_ACCESS_CA_FILE (optional)
// - GF_API_ACCESS_INSECURE_TLS (optional)
//
// It uses token exchange (see grafanaclient) when these are set:
// - GF_API_ACCESS_CAP_TOKEN
// - GF_API_ACCESS_TOKEN_EXCHANGE_URL
//
// Audiences override the audience inferred from each request path. Use
// app.TokenExchangeAudiences to derive them from a manifest. API calls use the
// incoming context's caller when present, or the plugin's identity for work without a caller.
// Pass the handler's context to preserve its identity and namespace; the SDK manages
// authentication internally. Verified v3 handlers receive the concrete request namespace when
// available. Calls with neither a caller nor a request namespace request all namespaces allowed
// by the plugin's CAP credentials. An explicit request namespace takes precedence.
// Authentication failures never fall back to the plugin's identity.
//
// Otherwise it falls back to a static bearer token:
// - GF_API_ACCESS_BEARER_TOKEN (deprecated, logs a warning when set)
//
// The legacy names without the GF_ prefix are read when the new names are unset.
//
// The client sends plain HTTP requests: it does not use k8s.io/client-go, and has no watch.
func NewAPIClient(audiences ...string) (apiclient.APIClient, error) {
	routerURL := env.Get(env.APIAccessRouterURL)
	if routerURL == "" {
		return nil, errors.New("no url provided: set " + env.APIAccessRouterURL)
	}

	bearerToken := env.Get(env.APIAccessBearerToken) //nolint:staticcheck // the deprecated name is still read
	if bearerToken != "" {
		logging.DefaultLogger.Warn(env.APIAccessBearerToken + " is deprecated: set " + env.APIAccessTokenExchangeURL + " and " + env.APIAccessCAPToken + " instead") //nolint:staticcheck // the deprecated name is still read
	}

	// Check if token exchange is configured.
	tokenExchangeURL := env.Get(env.APIAccessTokenExchangeURL)
	capToken := env.Get(env.APIAccessCAPToken)
	if tokenExchangeURL != "" || capToken != "" {
		client, err := New(
			WithBaseURL(routerURL),
			WithAudiences(audiences...),
			// Keep the historical scope of background calls. Concrete namespaces still take
			// precedence, and the identity of any caller is checked.
			WithAllNamespaces(),
		)
		if err != nil {
			return nil, err
		}
		return client, nil
	}

	// Fall back to auth without token exchange: a bearer token.
	if bearerToken != "" {
		transport, err := newBearerTransport(bearerToken, env.Get(env.APIAccessCAFile), env.Get(env.APIAccessInsecureTLS) == "true")
		if err != nil {
			return nil, err
		}
		return apiclient.NewHTTPAPIClient(routerURL, &http.Client{
			Transport: transport,
			Timeout:   30 * time.Second,
			// Return redirects, so the token isn't sent on to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		})
	}

	return nil, errors.New("no credentials provided: set " + env.APIAccessTokenExchangeURL + "+" + env.APIAccessCAPToken + " or " + env.APIAccessBearerToken) //nolint:staticcheck // the deprecated name is still read
}

// newBearerTransport returns a transport that sends token as a bearer token, with the TLS settings
// from the environment.
func newBearerTransport(token, caFile string, insecureSkipVerify bool) (http.RoundTripper, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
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
	return bearerTransport{token: token, next: transport}, nil
}

type bearerTransport struct {
	token string
	next  http.RoundTripper
}

func (t bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for name := range req.Header {
		if strings.EqualFold(name, "Authorization") {
			delete(req.Header, name)
		}
	}
	req.Header.Set("Authorization", "Bearer "+t.token)
	return t.next.RoundTrip(req)
}
