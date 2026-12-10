package plugin

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/experimental/grafanaclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/apiclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

const (
	grafanaAudience = "grafana"
)

// APIClientOptions configures token exchange for a plugin's API client.
// The zero value uses the audiences derived from the manifest.
type APIClientOptions struct {
	// AdditionalTokenAudiences are added to the audiences derived from the manifest.
	// Empty additions and duplicates are ignored. The Cloud Access Policy (CAP) must allow all
	// requested audiences. These values are unused with bearer authentication.
	AdditionalTokenAudiences []string
}

// NewAPIClient returns the client a plugin uses to call Grafana's API server (its /apis), built
// from the environment Grafana starts the plugin with. Build resource clients on it with
// BuildClientGenerator. Run builds one for the App and passes it as app.Config.ClientGenerator.
//
// It reads:
// - GF_API_ACCESS_ROUTER_URL
// - GF_API_ACCESS_CA_FILE (optional)
// - GF_API_ACCESS_INSECURE_TLS (optional)
//
// It uses token exchange (see experimental/grafanaclient) when these are set:
// - GF_API_ACCESS_CAP_TOKEN
// - GF_API_ACCESS_TOKEN_EXCHANGE_URL
//
// Every token has the manifest's audiences (see TokenExchangeAudiences). API calls use the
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
func NewAPIClient(manifestData app.ManifestData, options APIClientOptions) (apiclient.APIClient, error) {
	routerURL := getEnv(auth.EnvVarAPIAccessRouterURL)
	if routerURL == "" {
		return nil, errors.New("no url provided: set " + auth.EnvVarAPIAccessRouterURL)
	}

	bearerToken := getEnv(auth.EnvVarAPIAccessBearerToken) //nolint:staticcheck // the deprecated name is still read
	if bearerToken != "" {
		logging.DefaultLogger.Warn(auth.EnvVarAPIAccessBearerToken + " is deprecated: set " + auth.EnvVarAPIAccessTokenExchangeURL + " and " + auth.EnvVarAPIAccessCAPToken + " instead") //nolint:staticcheck // the deprecated name is still read
	}

	// Check if token exchange is configured.
	tokenExchangeURL := getEnv(auth.EnvVarAPIAccessTokenExchangeURL)
	capToken := getEnv(auth.EnvVarAPIAccessCAPToken)
	if tokenExchangeURL != "" || capToken != "" {
		client, err := grafanaclient.New(
			grafanaclient.WithBaseURL(routerURL),
			grafanaclient.WithAudiences(TokenExchangeAudiences(manifestData, options.AdditionalTokenAudiences...)...),
			// Keep the historical scope of background calls. Concrete namespaces still take
			// precedence, and the identity of any caller is checked.
			grafanaclient.WithAllNamespaces(),
		)
		if err != nil {
			return nil, err
		}
		return client, nil
	}

	// Fall back to auth without token exchange: a bearer token.
	if bearerToken != "" {
		transport, err := newBearerTransport(bearerToken, getEnv(auth.EnvVarAPIAccessCAFile), getEnv(auth.EnvVarAPIAccessInsecureTLS) == "true")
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

	return nil, errors.New("no credentials provided: set " + auth.EnvVarAPIAccessTokenExchangeURL + "+" + auth.EnvVarAPIAccessCAPToken + " or " + auth.EnvVarAPIAccessBearerToken) //nolint:staticcheck // the deprecated name is still read
}

// BuildClientGenerator returns a ClientGenerator whose clients send their requests with apiClient,
// such as the one from NewAPIClient.
func BuildClientGenerator(apiClient apiclient.APIClient) resource.ClientGenerator {
	return apiclient.NewClientRegistry(apiClient, apiclient.DefaultClientConfig())
}

// TokenExchangeAudiences returns the manifest's API-group audiences followed by
// additional audiences, with duplicates removed. Empty additions are ignored;
// manifest groups retain their existing behavior, including empty values.
// The returned slice is independent of the inputs. Custom transports can use this
// helper to share NewAPIClient's audience selection.
func TokenExchangeAudiences(manifestData app.ManifestData, additionalAudiences ...string) []string {
	seen := map[string]bool{manifestData.Group: true}
	audiences := []string{manifestData.Group}

	// Always include grafana as an audience.
	seen[grafanaAudience] = true
	audiences = append(audiences, grafanaAudience)

	if manifestData.ExtraPermissions != nil {
		// Delegated access kinds need their groups as audiences too, for tokens on behalf of a caller.
		for _, kinds := range [][]app.KindPermission{manifestData.ExtraPermissions.AccessKinds, manifestData.ExtraPermissions.DelegatedAccessKinds} {
			for _, accessKind := range kinds {
				if !seen[accessKind.Group] {
					seen[accessKind.Group] = true
					audiences = append(audiences, accessKind.Group)
				}
			}
		}
	}
	for _, audience := range additionalAudiences {
		if audience == "" || seen[audience] {
			continue
		}
		seen[audience] = true
		audiences = append(audiences, audience)
	}
	return audiences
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
