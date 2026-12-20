package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
)

// trackedBody records whether it was closed.
type trackedBody struct {
	io.Reader
	closed bool
}

func (b *trackedBody) Close() error {
	b.closed = true
	return nil
}

func TestTransports(t *testing.T) {
	var got http.Header
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		hits++
		got = r.Header.Clone()
	}))
	t.Cleanup(server.Close)

	caller := &callerInfo{accessToken: "access", namespace: "stacks-1"}
	newRequest := func(t *testing.T, ctx context.Context) *http.Request {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
		require.NoError(t, err)
		return req
	}

	t.Run("acts on behalf of the caller, in both headers, and replaces what was sent", func(t *testing.T) {
		fake := &fakeExchanger{}
		client := &http.Client{Transport: newTokenTransport(nil, &tokenExchanger{client: fake}, TransportConfig{Audiences: []string{"k6-cloud.grafana.app"}})}
		req := newRequest(t, requestContext(caller, "stacks-1"))
		req.Header.Set("X-Grafana-Id", "id-token")
		req.Header["x-access-token"] = []string{"old"} // not canonical
		req.Header.Set("Authorization", "Bearer old")
		req.Header.Set("X-Other", "kept")

		resp, err := client.Do(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())

		require.Equal(t, "exchanged", got.Get(AccessTokenHeader))
		require.Equal(t, "Bearer exchanged", got.Get("Authorization"))
		require.Empty(t, got.Get("X-Grafana-Id"))
		require.Equal(t, "kept", got.Get("X-Other"))
		require.Equal(t, 1, countHeader(got, AccessTokenHeader), "one token, whichever way it was spelled")
		require.Equal(t, authn.TokenExchangeRequest{Namespace: "stacks-1", Audiences: []string{"k6-cloud.grafana.app"}, SubjectToken: "access"}, fake.requests[0])

		// A RoundTripper must not change the request it is given.
		require.Equal(t, "id-token", req.Header.Get("X-Grafana-Id"))
		require.Equal(t, "Bearer old", req.Header.Get("Authorization"))
	})

	t.Run("no usable caller sends nothing and closes the body", func(t *testing.T) {
		hits = 0
		for name, ctx := range map[string]context.Context{
			"no caller":         requestContext(nil, "stacks-1"),
			"no namespace":      requestContext(&callerInfo{accessToken: "access", namespace: "*"}, ""),
			"another namespace": requestContext(caller, "stacks-2"),
		} {
			body := &trackedBody{Reader: strings.NewReader("payload")}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, body)
			require.NoError(t, err)

			resp, err := newTokenTransport(nil, &tokenExchanger{client: &fakeExchanger{}}, TransportConfig{Audiences: []string{"grafana"}, RequireCaller: true}).RoundTrip(req) //nolint:bodyclose // it fails
			require.Error(t, err, name)
			require.Nil(t, resp, name)
			require.True(t, body.closed, name)
		}
		require.Zero(t, hits)
	})

	t.Run("a request without a header map is supported", func(t *testing.T) {
		fake := &fakeExchanger{}
		req := newRequest(t, requestContext(caller, "stacks-1"))
		req.Header = nil
		resp, err := newTokenTransport(nil, &tokenExchanger{client: fake}, TransportConfig{Audiences: []string{"grafana"}}).RoundTrip(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		require.Equal(t, "Bearer exchanged", got.Get("Authorization"))
		require.Nil(t, req.Header, "the original request is unchanged")
	})
}

func TestTransportWrapper(t *testing.T) {
	var got http.Header
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		hits++
		got = r.Header.Clone()
	}))
	t.Cleanup(server.Close)

	// The exchange service the wrapper's own client is built for.
	var exchanges []authn.TokenExchangeRequest
	authAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authn.TokenExchangeRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		exchanges = append(exchanges, request)
		_, _ = w.Write([]byte(`{"data":{"token":"from-env"}}`))
	}))
	t.Cleanup(authAPI.Close)
	setCredentials := func(t *testing.T) {
		t.Helper()
		t.Setenv(env.APIAccessCAPToken, "cap-token")
		t.Setenv(env.APIAccessTokenExchangeURL, authAPI.URL)
	}

	do := func(t *testing.T, wrap func(http.RoundTripper) http.RoundTripper, ctx context.Context) (*trackedBody, error) {
		t.Helper()
		body := &trackedBody{Reader: strings.NewReader("payload")}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, body)
		require.NoError(t, err)
		resp, err := wrap(nil).RoundTrip(req)
		if err == nil {
			require.NoError(t, resp.Body.Close())
		}
		return body, err
	}
	caller := callerInfo{accessToken: "access", namespace: "stacks-1"}

	t.Run("outside a request, with no caller, it can act as the plugin", func(t *testing.T) {
		setCredentials(t)
		exchanges, hits = nil, 0
		wrap, err := NewTransportWrapper(TransportConfig{Audiences: []string{"example.grafana.app", ""}})
		require.NoError(t, err)

		_, err = do(t, wrap, WithAllNamespaces(context.Background()))
		require.NoError(t, err)
		require.Equal(t, "Bearer from-env", got.Get("Authorization"))
		require.Equal(t, []authn.TokenExchangeRequest{{Namespace: "*", Audiences: []string{"example.grafana.app"}}}, exchanges, "the CAP alone, with no subject")
	})

	t.Run("outside a request, a caller is still acted for", func(t *testing.T) {
		setCredentials(t)
		exchanges, hits = nil, 0
		wrap, err := NewTransportWrapper(TransportConfig{Audiences: []string{"grafana"}})
		require.NoError(t, err)

		_, err = do(t, wrap, types.WithAuthInfo(context.Background(), caller))
		require.NoError(t, err)
		require.Equal(t, []authn.TokenExchangeRequest{{Namespace: "stacks-1", Audiences: []string{"grafana"}, SubjectToken: "access"}}, exchanges)
	})

	t.Run("an SDK request without a caller acts as the plugin", func(t *testing.T) {
		setCredentials(t)
		exchanges, hits = nil, 0
		wrap, err := NewTransportWrapper(TransportConfig{Audiences: []string{"grafana"}})
		require.NoError(t, err)
		ctx, err := NewRequestAuthenticator(Settings{}).AuthenticateHeader(context.Background(), "stacks-1", "")
		require.NoError(t, err)
		_, err = do(t, wrap, ctx)
		require.NoError(t, err)
		require.Equal(t, []authn.TokenExchangeRequest{{Namespace: "stacks-1", Audiences: []string{"grafana"}}}, exchanges)
	})

	t.Run("v3 development requests without a caller act as the plugin", func(t *testing.T) {
		setCredentials(t)
		exchanges, hits = nil, 0
		wrap, err := NewTransportWrapper(TransportConfig{Audiences: []string{"grafana"}})
		require.NoError(t, err)
		ctx, err := NewRequestAuthenticator(Settings{InsecureSkipAuthentication: true}).AuthenticateMetadata(metadata.NewIncomingContext(context.Background(), metadata.MD{}))
		require.NoError(t, err)
		ctx, err = WithRequestNamespace(ctx, "stacks-1")
		require.NoError(t, err)
		_, err = do(t, wrap, ctx)
		require.NoError(t, err)
		require.Equal(t, []authn.TokenExchangeRequest{{Namespace: "stacks-1", Audiences: []string{"grafana"}}}, exchanges)
	})

	t.Run("AsApp acts as the plugin in the request's namespace", func(t *testing.T) {
		setCredentials(t)
		exchanges, hits = nil, 0
		wrap, err := NewTransportWrapper(TransportConfig{Audiences: []string{"grafana"}})
		require.NoError(t, err)

		// The namespace the SDK read from the request.
		_, err = do(t, wrap, AsApp(requestContext(&caller, "stacks-1")))
		require.NoError(t, err)
		// Else the caller's.
		_, err = do(t, wrap, AsApp(types.WithAuthInfo(context.Background(), caller)))
		require.NoError(t, err)
		require.Equal(t, []authn.TokenExchangeRequest{
			{Namespace: "stacks-1", Audiences: []string{"grafana"}},
			{Namespace: "stacks-1", Audiences: []string{"grafana"}},
		}, exchanges, "the CAP alone, with no subject")

		ctx := AsApp(requestContext(&caller, "stacks-1"))
		got, ok := types.AuthInfoFrom(ctx)
		require.True(t, ok)
		require.Equal(t, caller, got, "the handler still sees its caller")
	})

	t.Run("AsApp needs a namespace", func(t *testing.T) {
		setCredentials(t)
		exchanges, hits = nil, 0
		wrap, err := NewTransportWrapper(TransportConfig{Audiences: []string{"grafana"}})
		require.NoError(t, err)

		everywhere := callerInfo{accessToken: "access", namespace: "*"}
		body, err := do(t, wrap, AsApp(types.WithAuthInfo(context.Background(), everywhere)))
		require.ErrorIs(t, err, ErrNamespace)
		require.True(t, body.closed)
		require.Empty(t, exchanges)
		require.Zero(t, hits)
	})

	t.Run("AsApp is rejected when a caller is required", func(t *testing.T) {
		setCredentials(t)
		exchanges, hits = nil, 0
		wrap, err := NewTransportWrapper(TransportConfig{Audiences: []string{"grafana"}, RequireCaller: true})
		require.NoError(t, err)

		_, err = do(t, wrap, AsApp(requestContext(&caller, "stacks-1")))
		require.ErrorIs(t, err, ErrNoCaller)
		require.Empty(t, exchanges)
		require.Zero(t, hits)
	})

	t.Run("an unusable caller never falls back to the plugin", func(t *testing.T) {
		setCredentials(t)
		exchanges, hits = nil, 0
		asPlugin, err := NewTransportWrapper(TransportConfig{Audiences: []string{"grafana"}})
		require.NoError(t, err)
		asCaller, err := NewTransportWrapper(TransportConfig{Audiences: []string{"grafana"}, RequireCaller: true})
		require.NoError(t, err)
		// What the SDK makes of a plugin protocol v2 call with no token.
		unauthenticated, err := NewRequestAuthenticator(Settings{}).AuthenticateHeader(context.Background(), "stacks-1", "")
		require.NoError(t, err)
		ignoredToken, err := NewRequestAuthenticator(Settings{}).AuthenticateHeader(context.Background(), "stacks-1", "Bearer supplied-but-unverified")
		require.NoError(t, err)

		for name, tc := range map[string]struct {
			wrap func(http.RoundTripper) http.RoundTripper
			ctx  context.Context
		}{
			"an SDK request, caller required": {asCaller, unauthenticated},
			"a supplied but ignored token":    {asPlugin, ignoredToken},
			"no caller, required":             {asCaller, context.Background()},
			"a caller with no usable token":   {asPlugin, types.WithAuthInfo(context.Background(), callerInfo{namespace: "stacks-1"})},
			"a caller in another namespace":   {asPlugin, requestContext(&caller, "stacks-2")},
		} {
			body, err := do(t, tc.wrap, tc.ctx)
			require.Error(t, err, name)
			require.True(t, body.closed, name)
		}
		require.Zero(t, hits)
		require.Empty(t, exchanges)
	})

	t.Run("a failed caller exchange never retries as the plugin", func(t *testing.T) {
		setCredentials(t)
		exchanges, hits = nil, 0
		cause := errors.New("exchange denied")
		fake := &fakeExchanger{err: cause}
		wrap := func(base http.RoundTripper) http.RoundTripper {
			return newTokenTransport(base, &tokenExchanger{client: fake}, TransportConfig{Audiences: []string{"grafana"}})
		}
		body, err := do(t, wrap, requestContext(&caller, "stacks-1"))
		require.ErrorIs(t, err, cause)
		require.True(t, body.closed)
		require.Equal(t, []authn.TokenExchangeRequest{{Namespace: "stacks-1", Audiences: []string{"grafana"}, SubjectToken: "access"}}, fake.requests)
		require.Empty(t, exchanges)
		require.Zero(t, hits)
	})

	t.Run("missing credentials fail at construction", func(t *testing.T) {
		t.Setenv(env.APIAccessCAPToken, "")
		t.Setenv(env.APIAccessTokenExchangeURL, "")
		_, err := NewTransportWrapper(TransportConfig{Audiences: []string{"grafana"}})
		require.ErrorIs(t, err, ErrNoCredentials)
	})

	t.Run("without audiences, each request's URL selects its audience", func(t *testing.T) {
		setCredentials(t)
		for name, audiences := range map[string][]string{"none": nil, "only empty": {""}} {
			wrap, err := NewTransportWrapper(TransportConfig{Audiences: audiences})
			require.NoError(t, err, name)
			for path, want := range map[string]string{
				"/apis/iam.grafana.app/v0alpha1/namespaces/stacks-1/teams": "iam.grafana.app",
				"/api/user": "grafana",
			} {
				exchanges = nil
				for _, ctx := range []context.Context{requestContext(&caller, "stacks-1"), WithAllNamespaces(context.Background())} {
					req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
					require.NoError(t, err)
					resp, err := wrap(nil).RoundTrip(req)
					require.NoError(t, err)
					require.NoError(t, resp.Body.Close())
				}
				require.Len(t, exchanges, 2, path)
				require.Equal(t, []string{want}, exchanges[0].Audiences, "the caller, %s", path)
				require.Equal(t, []string{want}, exchanges[1].Audiences, "the plugin, %s", path)
			}
		}
	})

	t.Run("invalid configuration", func(t *testing.T) {
		setCredentials(t)
		t.Setenv(env.APIAccessTokenExchangeURL, "")
		_, err := NewTransportWrapper(TransportConfig{Audiences: []string{"grafana"}})
		require.ErrorContains(t, err, "is set but")
	})
}

func TestAudienceFor(t *testing.T) {
	for raw, want := range map[string]string{
		"https://router.example/apis/iam.grafana.app/v0alpha1/teams":        "iam.grafana.app",
		"https://router.example/apis/iam.grafana.app":                       "iam.grafana.app",
		"https://router.example/grafana/apis/folder.grafana.app/v1/folders": "folder.grafana.app",
		"https://router.example/apis/abcd/v1/xxx?watch=true":                "abcd",
		"https://router.example/apis":                                       "grafana",
		"https://router.example/apis/":                                      "grafana",
		"https://router.example/api/user":                                   "grafana",
		"https://router.example/api/dashboards/uid/apis/other.grafana.app":  "grafana",
		"https://router.example/bootdata":                                   "grafana",
		"https://router.example/":                                           "grafana",
		"https://router.example":                                            "grafana",
		"https://router.example/apis/Upper.Case/v1":                         "grafana",
		"https://router.example/apis/a%2Fb/v1":                              "grafana",
		"https://router.example/apis/.dot/v1":                               "grafana",
		"https://router.example/apis/dash-/v1":                              "grafana",
		"https://router.example/xapis/iam.grafana.app/v1":                   "grafana",
	} {
		u, err := url.Parse(raw)
		require.NoError(t, err)
		require.Equal(t, want, audienceFor(u), raw)
	}
	require.Equal(t, "grafana", audienceFor(nil))
}

func TestNamespaceSelection(t *testing.T) {
	for name, tc := range map[string]struct {
		ctx           context.Context
		cfg           TransportConfig
		wantNamespace string
		wantSubject   string
		wantErr       error
	}{
		"missing scope":                            {ctx: context.Background(), wantErr: ErrNamespace},
		"plugin in one namespace":                  {ctx: requestContext(nil, "stacks-1"), wantNamespace: "stacks-1"},
		"explicit all namespaces":                  {ctx: WithAllNamespaces(context.Background()), wantNamespace: "*"},
		"concrete scope takes precedence":          {ctx: WithAllNamespaces(requestContext(nil, "stacks-1")), wantNamespace: "stacks-1"},
		"opt-in preserves caller":                  {ctx: WithAllNamespaces(requestContext(&callerInfo{accessToken: "access", namespace: "stacks-1"}, "")), wantNamespace: "stacks-1", wantSubject: "access"},
		"wildcard caller still needs scope":        {ctx: WithAllNamespaces(requestContext(&callerInfo{accessToken: "access", namespace: "*"}, "")), wantErr: ErrNamespace},
		"opt-in does not bypass RequireCaller":     {ctx: WithAllNamespaces(context.Background()), cfg: TransportConfig{RequireCaller: true}, wantErr: ErrNoCaller},
		"opt-in does not bypass unverified caller": {ctx: WithAllNamespaces(withCallerToken(context.Background())), wantErr: ErrNoCaller},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeExchanger{}
			transport := newTokenTransport(nil, &tokenExchanger{client: fake}, tc.cfg)
			req, err := http.NewRequestWithContext(tc.ctx, http.MethodPost, "http://router.example/apis/g/v1/things", &trackedBody{Reader: strings.NewReader("payload")})
			require.NoError(t, err)
			if tc.wantErr != nil {
				_, err = transport.RoundTrip(req) //nolint:bodyclose // refused before sending
				require.ErrorIs(t, err, tc.wantErr)
				require.Empty(t, fake.requests)
				require.True(t, req.Body.(*trackedBody).closed)
				return
			}
			_, err = transport.(*tokenTransport).token(req)
			require.NoError(t, err)
			require.Equal(t, []authn.TokenExchangeRequest{{Namespace: tc.wantNamespace, SubjectToken: tc.wantSubject, Audiences: []string{"g"}}}, fake.requests)
		})
	}
}

// countHeader counts the keys of h that spell name, in any case.
func countHeader(h http.Header, name string) int {
	count := 0
	for key := range h {
		if strings.EqualFold(key, name) {
			count++
		}
	}
	return count
}
