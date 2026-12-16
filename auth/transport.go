package auth

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
)

// TransportConfig configures NewTransportWrapper.
type TransportConfig struct {
	// Audiences identifies the APIs this transport calls, for every request.
	// Empty entries are ignored. With none, each request's audience comes from
	// its URL: the API group in /apis/<group>/..., or "grafana" for any other
	// path, such as /api/... or /bootdata.
	Audiences []string

	// RequireCaller makes calls with no caller fail, instead of using the
	// plugin's own identity. Calls made with AsApp fail too. By default, calls without a caller act as the
	// plugin, including SDK requests for background work. A supplied caller
	// token that cannot be used, or a failed exchange, never falls back to the
	// plugin's identity. Pass the incoming request's context to preserve its
	// caller and namespace.
	RequireCaller bool

	// Exchanger exchanges tokens in place of the token exchange configured in
	// the environment, for a host that runs the app in its own process and
	// signs its tokens itself. Its requests carry no credentials: the host
	// knows which app it exchanges for. It is called for every request, so it
	// should cache tokens, as authn.TokenExchangeClient does.
	Exchanger authn.TokenExchanger
}

// NewTransportWrapper adds Grafana authentication to an existing HTTP transport.
// Use it for integrations such as rest.Config.WrapTransport. For ordinary HTTP
// calls to Grafana, use grafanaclient.
//
// Create the wrapper once and pass the incoming context to outgoing requests.
// Requests use the caller's identity when present, otherwise the plugin's.
// AsApp makes a request use the plugin's identity even with a caller.
// Plugin calls require WithRequestNamespace unless WithAllNamespaces explicitly
// allows requesting every namespace permitted by the plugin's credentials.
// Grafana supplies the credentials through the environment; missing or incomplete
// credentials return an error. Transports made by one wrapper share a cache.
// A nil base uses http.DefaultTransport.
//
// The transport authenticates every request it receives. Restrict the client
// to the intended API server and do not follow redirects to other hosts.
func NewTransportWrapper(cfg TransportConfig) (func(base http.RoundTripper) http.RoundTripper, error) {
	audiences := make([]string, 0, len(cfg.Audiences))
	for _, audience := range cfg.Audiences {
		if audience != "" {
			audiences = append(audiences, audience)
		}
	}
	cfg.Audiences = audiences
	exchanger := &tokenExchanger{client: cfg.Exchanger}
	if cfg.Exchanger == nil {
		var err error
		if exchanger, err = newExchangerFromEnv(); err != nil {
			return nil, err
		}
	}
	return func(base http.RoundTripper) http.RoundTripper {
		return newTokenTransport(base, exchanger, cfg)
	}, nil
}

func newTokenTransport(base http.RoundTripper, exchanger *tokenExchanger, cfg TransportConfig) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &tokenTransport{
		base:          base,
		exchanger:     exchanger,
		audiences:     append([]string(nil), cfg.Audiences...),
		requireCaller: cfg.RequireCaller,
	}
}

type tokenTransport struct {
	base          http.RoundTripper
	exchanger     *tokenExchanger
	audiences     []string
	requireCaller bool
}

func (t *tokenTransport) token(req *http.Request) (string, error) {
	ctx := req.Context()
	audiences := t.audiences
	if len(audiences) == 0 {
		audiences = []string{audienceFor(req.URL)}
	}
	if asApp(ctx) {
		if t.requireCaller {
			return "", fmt.Errorf("%w: the client requires a caller, and the call is made with AsApp", ErrNoCaller)
		}
		return t.exchanger.pluginToken(ctx, audiences...)
	}
	if !t.requireCaller && !hasCallerToken(ctx) {
		if caller, ok := types.AuthInfoFrom(ctx); !ok || caller == nil {
			return t.exchanger.pluginToken(ctx, audiences...)
		}
	}
	return t.exchanger.token(ctx, audiences...)
}

// defaultAudience is the audience for Grafana's own APIs, outside /apis/<group>.
const defaultAudience = "grafana"

// audienceFor returns the API group of a URL such as /apis/<group>/<version>/...,
// or "grafana" for any other path. The first api or apis segment decides, so a
// sub-path before it, such as /grafana/apis/<group>, is allowed, and a later
// "apis" in an /api/... path is not mistaken for a group.
func audienceFor(u *url.URL) string {
	if u == nil {
		return defaultAudience
	}
	// The escaped path keeps an encoded "/" inside its segment, where it
	// fails the group check below.
	segments := strings.Split(u.EscapedPath(), "/")
	for i, segment := range segments {
		switch segment {
		case "api":
			return defaultAudience
		case "apis":
			if i+1 < len(segments) && isGroup(segments[i+1]) {
				return segments[i+1]
			}
			return defaultAudience
		}
	}
	return defaultAudience
}

// isGroup reports whether s can be a Kubernetes API group: a DNS subdomain of
// lowercase letters, digits, "-" and ".".
func isGroup(s string) bool {
	if s == "" || len(s) > 253 || s[0] == '.' || s[0] == '-' || s[len(s)-1] == '.' || s[len(s)-1] == '-' {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

func (t *tokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := t.token(req)
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	req = req.Clone(req.Context())
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	for name := range req.Header {
		if strings.EqualFold(name, "X-Grafana-Id") || strings.EqualFold(name, AccessTokenHeader) || strings.EqualFold(name, "Authorization") {
			delete(req.Header, name)
		}
	}
	req.Header.Set(AccessTokenHeader, token)
	req.Header.Set("Authorization", "Bearer "+token)
	return t.base.RoundTrip(req)
}
