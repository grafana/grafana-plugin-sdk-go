package grafanaclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/grafana/authlib/authn"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
)

// TestClient runs the whole chain with real code and fake servers: a signed
// token arrives with a request, the SDK checks it, and a handler reads a team
// with a client made once, when the plugin started.
func TestClient(t *testing.T) {
	te := newEnvironment(t, ok)

	// When the plugin starts.
	client, err := New()
	require.NoError(t, err)

	t.Run("a handler acts for the request's caller", func(t *testing.T) {
		te.reset()
		ctx := te.request(t, "Bearer "+te.callerToken)

		// What a handler does: pass on the request's context.
		var team struct{ Name string }
		status, err := get(ctx, client, "/apis/iam.grafana.app/v0alpha1/namespaces/stacks-1/teams/team-a?limit=5", &team)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, "team-a", team.Name)

		require.Equal(t, []authn.TokenExchangeRequest{{Namespace: "stacks-1", Audiences: []string{"iam.grafana.app"}, SubjectToken: te.callerToken}}, te.exchanges, "the URL's API group is the audience")
		r := te.only(t)
		require.Equal(t, "Bearer for-caller", r.Header.Get("Authorization"), "the API server sees the caller")
		require.Equal(t, "for-caller", r.Header.Get(auth.AccessTokenHeader))
		require.Equal(t, "/apis/iam.grafana.app/v0alpha1/namespaces/stacks-1/teams/team-a", r.URL.Path)
		require.Equal(t, "limit=5", r.URL.RawQuery)
	})

	t.Run("the plugin's own work acts as the plugin", func(t *testing.T) {
		te.reset()

		// Such as a background job, with no request.
		_, err := get(auth.WithAllNamespaces(context.Background()), client, "/apis/iam.grafana.app/v0alpha1/namespaces/stacks-1/teams/team-a", new(map[string]any))
		require.NoError(t, err)

		require.Equal(t, []authn.TokenExchangeRequest{{Namespace: "*", Audiences: []string{"iam.grafana.app"}}}, te.exchanges)
		require.Equal(t, "Bearer for-plugin", te.only(t).Header.Get("Authorization"))
	})

	t.Run("an SDK request with no caller acts as the plugin in its namespace", func(t *testing.T) {
		te.reset()
		ctx := te.request(t, "")

		_, err := get(ctx, client, "/apis/iam.grafana.app/v0alpha1/namespaces/stacks-1/teams/team-a", new(map[string]any))
		require.NoError(t, err)
		require.Equal(t, []authn.TokenExchangeRequest{{Namespace: "stacks-1", Audiences: []string{"iam.grafana.app"}}}, te.exchanges)
		require.Equal(t, "Bearer for-plugin", te.only(t).Header.Get("Authorization"))
	})

	t.Run("with RequireCaller, nothing acts as the plugin", func(t *testing.T) {
		te.reset()
		client, err := New(WithRequireCaller())
		require.NoError(t, err)

		_, err = get(auth.WithAllNamespaces(context.Background()), client, "/apis/g/v1/things", new(map[string]any))
		require.ErrorIs(t, err, auth.ErrNoCaller)
		_, err = get(te.request(t, ""), client, "/apis/g/v1/things", new(map[string]any))
		require.ErrorIs(t, err, auth.ErrNoCaller)
		require.Empty(t, te.exchanges)
		require.Empty(t, te.requests)
	})

	t.Run("v3 integration scopes a wildcard caller before calling its handler", func(t *testing.T) {
		te.reset()
		incoming := metadata.NewIncomingContext(context.Background(), metadata.Pairs(auth.AccessTokenMetadataKey, te.wildcardCallerToken))
		ctx, err := auth.NewRequestAuthenticator(te.settings).AuthenticateMetadata(incoming)
		require.NoError(t, err)
		_, err = get(ctx, client, "/api/user", new(map[string]any))
		require.ErrorIs(t, err, auth.ErrNamespace)
		require.Empty(t, te.exchanges)
		require.Empty(t, te.requests)

		// The v3 integration reads this namespace from the incoming request.
		ctx, err = auth.WithRequestNamespace(ctx, "stacks-1")
		require.NoError(t, err)
		_, err = get(ctx, client, "/api/user", new(map[string]any))
		require.NoError(t, err)
		require.Equal(t, []authn.TokenExchangeRequest{{Namespace: "stacks-1", Audiences: []string{"grafana"}, SubjectToken: te.wildcardCallerToken}}, te.exchanges)
		require.Equal(t, "Bearer for-caller", te.only(t).Header.Get("Authorization"))
	})

	t.Run("cancellation stops background requests", func(t *testing.T) {
		te.reset()
		ctx, cancel := context.WithCancel(auth.WithAllNamespaces(context.Background()))
		cancel()
		_, err := get(ctx, client, "/api/user", new(map[string]any))
		require.ErrorIs(t, err, context.Canceled)
		require.Empty(t, te.exchanges)
		require.Empty(t, te.requests)
	})
}

func TestAudiences(t *testing.T) {
	te := newEnvironment(t, ok)
	contexts := map[string]context.Context{
		"caller":         te.request(t, "Bearer "+te.callerToken),
		"background":     auth.WithAllNamespaces(context.Background()),
		"SDK background": te.request(t, ""),
	}
	// The URL's audience, for each path, when no audiences are set.
	fromURL := map[string][]string{
		"/apis/iam.grafana.app/v0alpha1/namespaces/stacks-1/teams": {"iam.grafana.app"},
		"/apis/folder.grafana.app/v1/namespaces/stacks-1/folders":  {"folder.grafana.app"},
		"/apis":     {"grafana"},
		"/api/user": {"grafana"},
		"/bootdata": {"grafana"},
	}
	fixed := func(audiences ...string) map[string][]string {
		want := map[string][]string{}
		for path := range fromURL {
			want[path] = audiences
		}
		return want
	}
	for name, tc := range map[string]struct {
		opts []Option
		want map[string][]string
	}{
		"default":       {want: fromURL},
		"empty":         {opts: []Option{WithAudiences()}, want: fromURL},
		"all empty":     {opts: []Option{WithAudiences("", "")}, want: fromURL},
		"custom":        {opts: []Option{WithAudiences("iam.grafana.app")}, want: fixed("iam.grafana.app")},
		"multiple":      {opts: []Option{WithAudiences("iam.grafana.app", "grafana")}, want: fixed("iam.grafana.app", "grafana")},
		"empty ignored": {opts: []Option{WithAudiences("", "iam.grafana.app")}, want: fixed("iam.grafana.app")},
		"last wins":     {opts: []Option{WithAudiences("iam.grafana.app"), WithAudiences("folder.grafana.app")}, want: fixed("folder.grafana.app")},
	} {
		t.Run(name, func(t *testing.T) {
			for name, ctx := range contexts {
				t.Run(name, func(t *testing.T) {
					for path, want := range tc.want {
						// A new client for each path, so no token is cached.
						client, err := New(tc.opts...)
						require.NoError(t, err)
						te.reset()
						_, err = get(ctx, client, path, new(map[string]any))
						require.NoError(t, err)
						require.Len(t, te.exchanges, 1, path)
						require.Equal(t, want, te.exchanges[0].Audiences, path)
					}
				})
			}
		})
	}
}

func TestConcurrentIdentities(t *testing.T) {
	// Valid signed responses exercise the exchange client's cache as well as
	// identity selection. Each request must retain its own identity on the wire.
	te := newEnvironment(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+r.URL.Query().Get("expected") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		ok(w, r)
	})
	te.tokens[""] = te.pluginToken
	te.tokens[te.callerToken] = te.callerToken
	te.tokens[te.otherCallerToken] = te.otherCallerToken
	client, err := New()
	require.NoError(t, err)
	callers := []struct {
		ctx   context.Context
		token string
	}{
		{te.request(t, "Bearer "+te.callerToken), te.callerToken},
		{te.request(t, "Bearer "+te.otherCallerToken), te.otherCallerToken},
		{te.request(t, ""), te.pluginToken},
		{auth.WithAllNamespaces(context.Background()), te.pluginToken},
	}
	for _, caller := range callers {
		status, err := get(caller.ctx, client, "/api/user?expected="+caller.token, new(map[string]any))
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, status)
	}
	for range 2 { // Concurrent batches reuse cached credentials.
		results := make(chan error, len(callers)*5)
		for range 5 {
			for _, caller := range callers {
				go func() {
					status, err := get(caller.ctx, client, "/api/user?expected="+caller.token, new(map[string]any))
					if err == nil && status != http.StatusOK {
						err = fmt.Errorf("wrong identity: status %d", status)
					}
					results <- err
				}()
			}
		}
		for range cap(results) {
			require.NoError(t, <-results)
		}
	}
	// Both SDK requests and background work cache their credentials. There are
	// four distinct exchanges: two callers, plus the plugin in two namespaces.
	te.mu.Lock()
	defer te.mu.Unlock()
	require.Len(t, te.exchanges, len(callers))
}

func TestNewErrors(t *testing.T) {
	newEnvironment(t, ok)

	for _, bad := range []string{
		"router.example", "ftp://router.example", "http://",
		"https://router.example/apis", "https://router.example/apis/", "https://router.example/grafana/apis",
		"https://user:password@router.example", "https://router.example?token=secret", "https://router.example?",
		"https://router.example/#fragment", "https://router.example/grafana/../other", "https://router.example/grafana//other",
	} {
		_, err := New(WithBaseURL(bad))
		require.ErrorContains(t, err, "invalid base URL", bad)
	}

	t.Setenv(env.APIAccessRouterURL, "")
	t.Setenv("API_ACCESS_ROUTER_URL", "")
	_, err := New()
	require.ErrorIs(t, err, ErrNoAPIServerURL)

	t.Setenv(env.APIAccessTokenExchangeURL, "")
	_, err = New(WithBaseURL("https://router.example"))
	require.ErrorContains(t, err, "is set but", "credentials that are only partly set")

	t.Setenv(env.APIAccessCAPToken, "")
	t.Setenv("API_ACCESS_CAP_TOKEN", "")
	t.Setenv("API_ACCESS_TOKEN_EXCHANGE_URL", "")
	_, err = New(WithBaseURL("https://router.example"))
	require.ErrorIs(t, err, auth.ErrNoCredentials, "missing credentials fail at construction")
}

func TestEnvironmentDefaults(t *testing.T) {
	t.Setenv(env.APIAccessRouterURL, "https://router.example/grafana")
	t.Setenv(env.APIAccessCAFile, "/example/ca.pem")
	t.Setenv(env.APIAccessInsecureTLS, "true")
	require.Equal(t, options{baseURL: "https://router.example/grafana", caFile: "/example/ca.pem", insecureSkipVerify: true, timeout: 30 * time.Second}, envOptions())

	t.Setenv(env.APIAccessRouterURL, "")
	t.Setenv("API_ACCESS_ROUTER_URL", "https://legacy.example")
	t.Setenv(env.APIAccessCAFile, "")
	t.Setenv(env.APIAccessInsecureTLS, "")
	require.Equal(t, options{baseURL: "https://legacy.example", timeout: 30 * time.Second}, envOptions(), "the legacy names are read too")
}

func TestSubPathRoot(t *testing.T) {
	te := newEnvironment(t, ok)
	t.Setenv(env.APIAccessRouterURL, te.api.URL+"/grafana/")
	client, err := New()
	require.NoError(t, err)

	_, err = get(te.request(t, "Bearer "+te.callerToken), client, "/apis/g/v1/things", new(map[string]any))
	require.NoError(t, err)
	require.Equal(t, "/grafana/apis/g/v1/things", te.only(t).URL.Path, "the root's path is kept")
}

func TestPaths(t *testing.T) {
	te := newEnvironment(t, ok)
	// A base with a path, as for Grafana served under a sub-path.
	client, err := New(WithBaseURL(te.api.URL + "/grafana"))
	require.NoError(t, err)
	ctx := te.request(t, "Bearer "+te.callerToken)

	for path, want := range map[string]string{
		"/apis/iam.grafana.app/v0alpha1/teams?limit=5": "/grafana/apis/iam.grafana.app/v0alpha1/teams?limit=5",
		"/api/users/1/teams":                           "/grafana/api/users/1/teams",
		"/bootdata":                                    "/grafana/bootdata",
		"/api/dashboards/":                             "/grafana/api/dashboards/",
		"/":                                            "/grafana/",
		"/../../api/user":                              "/grafana/api/user",
		"/api/x/../../../bootdata":                     "/grafana/bootdata",
		"/api/things/a%2Fb?filter=a%2Fb":               "/grafana/api/things/a%2Fb?filter=a%2Fb",
		"/api/things/a%252Fb":                          "/grafana/api/things/a%252Fb",
		"/api/things/a%3Fb%23c":                        "/grafana/api/things/a%3Fb%23c",
	} {
		req, err := client.NewRequest(ctx, http.MethodGet, path, nil)
		require.NoError(t, err, path)
		require.Equal(t, te.api.URL+want, req.URL.String(), path)
	}

	for _, path := range []string{
		"",
		"api/user",
		"http://evil.example/api/user",
		"//evil.example/api/user",
		"/%2e%2e/api/user",
		"/..%2fapi/user",
	} {
		_, err := client.NewRequest(ctx, http.MethodGet, path, nil)
		require.Error(t, err, path)
	}

	t.Run("anything under the base URL can be called", func(t *testing.T) {
		te.reset()
		_, err := get(ctx, client, "/api/user", new(map[string]any))
		require.NoError(t, err)
		r := te.only(t)
		require.Equal(t, "/grafana/api/user", r.URL.Path)
		require.Equal(t, "Bearer for-caller", r.Header.Get("Authorization"))
	})

	t.Run("Do refuses a request for anywhere else", func(t *testing.T) {
		te.reset()
		for _, target := range []string{
			"http://evil.example/grafana/api/user",
			strings.Replace(te.api.URL, "http://", "https://", 1) + "/grafana/api/user",
			te.api.URL + "/api/user",
			te.api.URL + "/grafanax/api/user",
			te.api.URL + "/grafana/../api/user",
			te.api.URL + "/grafana/%2e%2e/api/user",
			te.api.URL + "/grafana/..%2fapi/user",
			te.api.URL + "/other/../grafana/api/user",
		} {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
			require.NoError(t, err)
			_, err = client.Do(req) //nolint:bodyclose // refused
			require.Error(t, err, target)
		}
		req, err := client.NewRequest(ctx, http.MethodGet, "/api/user", nil)
		require.NoError(t, err)
		req.Host = "another-tenant.example"
		_, err = client.Do(req) //nolint:bodyclose // refused
		require.Error(t, err, "a Host override must not route credentials to another virtual host")
		require.Empty(t, te.exchanges, "no token was asked for")
		require.Empty(t, te.requests, "and nothing was sent")
	})
}

func TestNamespacePlaceholder(t *testing.T) {
	te := newEnvironment(t, ok)
	client, err := New(WithBaseURL(te.api.URL + "/grafana"))
	require.NoError(t, err)
	ctx := te.request(t, "Bearer "+te.callerToken)

	_, err = get(ctx, client, "/apis/iam.grafana.app/v0alpha1/namespaces/{namespace}/teams/a%2Fb?filter={namespace}", new(map[string]any))
	require.NoError(t, err)
	require.Equal(t, "/grafana/apis/iam.grafana.app/v0alpha1/namespaces/stacks-1/teams/a%2Fb?filter={namespace}", te.only(t).RequestURI)
	require.Equal(t, "stacks-1", te.exchanges[0].Namespace, "URL and token use the same namespace")

	for name, ctx := range map[string]context.Context{
		"missing namespace":                          context.Background(),
		"all namespaces is not a concrete namespace": auth.WithAllNamespaces(context.Background()),
	} {
		t.Run(name, func(t *testing.T) {
			te.reset()
			_, err := get(ctx, client, "/apis/g/v1/namespaces/{namespace}/things", new(map[string]any))
			require.ErrorIs(t, err, auth.ErrNamespace)
			require.Empty(t, te.exchanges)
			require.Empty(t, te.requests)
		})
	}

	for _, namespace := range []string{".", "..", "stacks-1/other", `stacks-1\2`} {
		ctx, err := auth.WithRequestNamespace(context.Background(), namespace)
		require.NoError(t, err)
		_, err = client.NewRequest(ctx, http.MethodGet, "/apis/g/v1/namespaces/{namespace}/things", nil)
		require.ErrorIs(t, err, auth.ErrNamespace, namespace)
	}

	// Only the namespace slot is substituted; resource names and query values
	// are supplied by the caller and may contain literal braces.
	req, err := client.NewRequest(ctx, http.MethodGet, "/apis/g/v1/namespaces/%7Bnamespace%7D/things/{namespace}?ns={namespace}", nil)
	require.NoError(t, err)
	require.Equal(t, "/grafana/apis/g/v1/namespaces/stacks-1/things/%7Bnamespace%7D", req.URL.EscapedPath())
	require.Equal(t, "ns={namespace}", req.URL.RawQuery)
}

func TestBackgroundNamespaceRequired(t *testing.T) {
	te := newEnvironment(t, ok)
	client, err := New()
	require.NoError(t, err)
	_, err = get(context.Background(), client, "/apis/g/v1/things", new(map[string]any))
	require.ErrorIs(t, err, auth.ErrNamespace)
	require.Empty(t, te.exchanges)
	require.Empty(t, te.requests)
}

func TestEscapedPathsOnWire(t *testing.T) {
	te := newEnvironment(t, ok)
	client, err := New(WithBaseURL(te.api.URL + "/grafana%20instance"))
	require.NoError(t, err)
	_, err = get(auth.WithAllNamespaces(context.Background()), client, "/api/things/a%2Fb?filter=a%2Fb", new(map[string]any))
	require.NoError(t, err)
	require.Equal(t, "/grafana%20instance/api/things/a%2Fb?filter=a%2Fb", te.only(t).RequestURI)
}

func TestMalformedRequests(t *testing.T) {
	newEnvironment(t, ok)
	client, err := New()
	require.NoError(t, err)
	for _, req := range []*http.Request{nil, {Header: make(http.Header)}} {
		_, err = client.Do(req) //nolint:bodyclose // refused
		require.Error(t, err)
	}
}

func TestResponses(t *testing.T) {
	t.Run("the status is the plugin's to read", func(t *testing.T) {
		te := newEnvironment(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
		client, err := New()
		require.NoError(t, err)

		status, err := get(te.request(t, "Bearer "+te.callerToken), client, "/apis/g/v1/things", new(map[string]any))
		require.NoError(t, err)
		require.Equal(t, http.StatusForbidden, status)
	})

	t.Run("a redirect is not followed", func(t *testing.T) {
		elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("the redirect target was called, and would have been sent the token")
		}))
		t.Cleanup(elsewhere.Close)
		te := newEnvironment(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL+"/apis/x", http.StatusFound)
		})
		client, err := New()
		require.NoError(t, err)

		status, err := get(te.request(t, "Bearer "+te.callerToken), client, "/apis/g/v1/things", new(map[string]any))
		require.NoError(t, err)
		require.Equal(t, http.StatusFound, status)
	})
}

func TestPostWithBody(t *testing.T) {
	var gotBody string
	te := newEnvironment(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusCreated)
	})
	client, err := New()
	require.NoError(t, err)
	ctx := te.request(t, "Bearer "+te.callerToken)

	req, err := client.NewRequest(ctx, http.MethodPost, "/apis/g/v1/namespaces/stacks-1/things", strings.NewReader(`{"a":1}`))
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	require.Equal(t, http.StatusCreated, resp.StatusCode)
	require.Equal(t, `{"a":1}`, gotBody)
	require.Equal(t, http.MethodPost, te.only(t).Method)
}

func TestAPIServerTransport(t *testing.T) {
	rt, err := newAPIServerTransport("", false)
	require.NoError(t, err)
	require.False(t, rt.TLSClientConfig.InsecureSkipVerify, "verified by default")
	require.Equal(t, maxIdleConnsPerHost, rt.MaxIdleConnsPerHost, "concurrent calls reuse connections")
	rt, err = newAPIServerTransport("", true)
	require.NoError(t, err)
	require.True(t, rt.TLSClientConfig.InsecureSkipVerify)

	t.Run("a CA file", func(t *testing.T) {
		tlsServer := httptest.NewTLSServer(http.HandlerFunc(ok))
		t.Cleanup(tlsServer.Close)
		caFile := filepath.Join(t.TempDir(), "ca.crt")
		require.NoError(t, os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsServer.Certificate().Raw}), 0o600))

		rt, err := newAPIServerTransport(caFile, false)
		require.NoError(t, err)
		resp, err := (&http.Client{Transport: rt}).Get(tlsServer.URL) //nolint:noctx // a test
		require.NoError(t, err, "the server's certificate is trusted through the CA file")
		require.NoError(t, resp.Body.Close())
	})

	t.Run("a bad CA file", func(t *testing.T) {
		_, err := newAPIServerTransport("/no/such/ca.crt", false)
		require.ErrorContains(t, err, "read CA file")

		empty := filepath.Join(t.TempDir(), "empty.crt")
		require.NoError(t, os.WriteFile(empty, []byte("not a certificate"), 0o600))
		_, err = newAPIServerTransport(empty, false)
		require.ErrorContains(t, err, "no certificates")
	})
}

// get builds and sends a GET, as a plugin would, decodes a 200 JSON body and
// returns the status.
func get(ctx context.Context, c *Client, path string, out any) (int, error) {
	req, err := c.NewRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusOK {
		err = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode, err
}

func ok(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"name":"team-a"}`)) }

// environment is a plugin's environment, with fake token exchange and API
// servers that record what they are sent.
type environment struct {
	callerToken         string
	otherCallerToken    string
	wildcardCallerToken string
	pluginToken         string
	tokens              map[string]string
	settings            auth.Settings
	api                 *httptest.Server

	mu        sync.Mutex
	exchanges []authn.TokenExchangeRequest
	requests  []*http.Request
}

func newEnvironment(t *testing.T, handler http.HandlerFunc) *environment {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	jwks, err := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: string(jose.ES256), Use: "sig"}}})
	require.NoError(t, err)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}}, (&jose.SignerOptions{}).WithType(jose.ContentType(authn.TokenTypeAccess)))
	require.NoError(t, err)
	sign := func(subject, namespace string) string {
		token, err := jwt.Signed(signer).
			Claims(jwt.Claims{Subject: subject, Audience: jwt.Audience{"example-app"}, Expiry: jwt.NewNumericDate(time.Now().Add(time.Hour))}).
			Claims(authn.AccessTokenClaims{Namespace: namespace}).Serialize()
		require.NoError(t, err)
		return token
	}
	te := &environment{
		callerToken: sign("user:u1", "stacks-1"), otherCallerToken: sign("user:u2", "stacks-1"),
		pluginToken: sign("access-policy:plugin", "stacks-1"), wildcardCallerToken: sign("access-policy:grafana", "*"),
	}
	te.tokens = map[string]string{"": "for-plugin", te.callerToken: "for-caller", te.otherCallerToken: "for-other-caller", te.wildcardCallerToken: "for-caller"}

	exchange := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authn.TokenExchangeRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		te.mu.Lock()
		te.exchanges = append(te.exchanges, request)
		te.mu.Unlock()
		token := te.tokens[request.SubjectToken]
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"token": token}})
	}))
	t.Cleanup(exchange.Close)

	te.api = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		te.mu.Lock()
		te.requests = append(te.requests, r)
		te.mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(te.api.Close)

	t.Setenv(env.JWKS, string(jwks))
	t.Setenv(env.JWKSURL, "")
	t.Setenv(env.APIAccessCAPToken, "cap-token")
	t.Setenv(env.APIAccessTokenExchangeURL, exchange.URL)
	t.Setenv(env.APIAccessRouterURL, te.api.URL)

	// What plugin.Run does when the plugin starts.
	te.settings, err = auth.Settings{}.Resolve("example-app")
	require.NoError(t, err)
	return te
}

// request returns the context a handler gets for a call with header, once
// its access token is checked.
func (e *environment) request(t *testing.T, header string) context.Context {
	t.Helper()
	ctx, err := auth.NewRequestAuthenticator(e.settings).AuthenticateHeader(context.Background(), "stacks-1", header)
	require.NoError(t, err)
	return ctx
}

func (e *environment) reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.exchanges, e.requests = nil, nil
}

// only returns the one request the API server was sent.
func (e *environment) only(t *testing.T) *http.Request {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	require.Len(t, e.requests, 1)
	return e.requests[0]
}

func TestTimeoutAndIdleConnectionCleanup(t *testing.T) {
	setAPIAccessEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer server.Close()
	for _, timeout := range []time.Duration{-time.Second, 0, time.Minute} {
		client, err := New(WithBaseURL(server.URL), WithTokenExchanger(&hostExchanger{}), WithAllNamespaces(), WithTimeout(timeout))
		if timeout < 0 {
			require.ErrorContains(t, err, "timeout")
			continue
		}
		require.NoError(t, err)
		require.Equal(t, timeout, client.http.Timeout)
		for i := range 3 {
			reused := false
			ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { reused = info.Reused }})
			resp, err := getAPI(ctx, client, "/api/test")
			require.NoError(t, err)
			_, err = io.Copy(io.Discard, resp.Body)
			require.NoError(t, err)
			require.NoError(t, resp.Body.Close())
			require.Equal(t, i == 1, reused)
			if i == 1 {
				client.CloseIdleConnections()
			}
		}
		client.CloseIdleConnections()
	}
	client, err := New(WithBaseURL(server.URL), WithTokenExchanger(&hostExchanger{}))
	require.NoError(t, err)
	require.Equal(t, 30*time.Second, client.http.Timeout)
	client.CloseIdleConnections()
}
