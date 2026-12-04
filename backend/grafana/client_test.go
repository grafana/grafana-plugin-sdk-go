package grafana

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/backend/auth"
)

type fakeExchanger struct{ requests []authn.TokenExchangeRequest }

func (f *fakeExchanger) Exchange(_ context.Context, r authn.TokenExchangeRequest) (*authn.TokenExchangeResponse, error) {
	f.requests = append(f.requests, r)
	return &authn.TokenExchangeResponse{Token: "exchanged"}, nil
}

type caller struct {
	types.AuthInfo
	namespace string
}

func (c caller) GetAccessToken() string { return "access" }
func (c caller) GetNamespace() string   { return c.namespace }

func requestContext(e *fakeExchanger, c *caller) context.Context {
	ctx := context.Background()
	if e != nil {
		ctx = auth.WithTokenExchanger(ctx, e)
	}
	if c != nil {
		ctx = types.WithAuthInfo(ctx, *c)
	}
	return ctx
}

type server struct {
	*httptest.Server
	requests []*http.Request
}

func newServer(t *testing.T, handler http.HandlerFunc) *server {
	t.Helper()
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests = append(s.requests, r)
		handler(w, r)
	}))
	t.Cleanup(s.Close)
	t.Setenv(auth.EnvVarAPIAccessRouterURL, s.URL)
	return s
}

// get builds and sends a GET, as a plugin would, decodes a 200 JSON body and returns the status.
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

func TestGetJSON(t *testing.T) {
	s := newServer(t, ok)
	fake := &fakeExchanger{}
	ctx := requestContext(fake, &caller{namespace: "stacks-1"})

	client, err := ClientFor(ctx)
	require.NoError(t, err)
	var out struct{ Name string }
	_, err = get(ctx, client, "/apis/iam.grafana.app/v0alpha1/namespaces/{namespace}/teams?limit=5", &out)
	require.NoError(t, err)

	require.Equal(t, "team-a", out.Name)
	r := s.requests[0]
	require.Equal(t, "/apis/iam.grafana.app/v0alpha1/namespaces/stacks-1/teams", r.URL.Path)
	require.Equal(t, "limit=5", r.URL.RawQuery)
	require.Equal(t, "Bearer exchanged", r.Header.Get("Authorization"))
	require.Equal(t, "exchanged", r.Header.Get(auth.AccessTokenHeader))
	require.Equal(t, authn.TokenExchangeRequest{Namespace: "stacks-1", Audiences: []string{"grafana"}, SubjectToken: "access"}, fake.requests[0])
}

func TestAudiences(t *testing.T) {
	newServer(t, ok)
	for name, tt := range map[string]struct {
		opts []Option
		want []string
	}{
		"default":         {want: []string{"grafana"}},
		"given":           {opts: []Option{WithAudiences("folder.grafana.app", "grafana")}, want: []string{"folder.grafana.app", "grafana"}},
		"empty ignored":   {opts: []Option{WithAudiences("", "iam.grafana.app")}, want: []string{"iam.grafana.app"}},
		"none is default": {opts: []Option{WithAudiences()}, want: []string{"grafana"}},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeExchanger{}
			ctx := requestContext(fake, &caller{namespace: "stacks-1"})
			client, err := ClientFor(ctx, tt.opts...)
			require.NoError(t, err)
			_, err = get(ctx, client, "/apis/g/v1/things", new(map[string]any))
			require.NoError(t, err)
			require.Equal(t, tt.want, fake.requests[0].Audiences)
		})
	}
}

func TestClientForErrors(t *testing.T) {
	newServer(t, ok)
	exchanger := &fakeExchanger{}

	_, err := ClientFor(requestContext(nil, &caller{namespace: "stacks-1"}))
	require.ErrorIs(t, err, auth.ErrNoCredentials)
	_, err = ClientFor(requestContext(exchanger, nil))
	require.ErrorIs(t, err, auth.ErrNoCaller)
	_, err = ClientFor(requestContext(exchanger, &caller{namespace: "*"}))
	require.ErrorIs(t, err, auth.ErrNamespace)

	ctx := requestContext(exchanger, &caller{namespace: "stacks-1"})
	t.Setenv(auth.EnvVarAPIAccessRouterURL, "")
	t.Setenv("API_ACCESS_ROUTER_URL", "")
	_, err = ClientFor(ctx)
	require.ErrorIs(t, err, ErrNoAPIServerURL)
	for _, bad := range []string{"router.example", "ftp://router.example", "http://"} {
		t.Setenv(auth.EnvVarAPIAccessRouterURL, bad)
		_, err = ClientFor(ctx)
		require.ErrorContains(t, err, auth.EnvVarAPIAccessRouterURL, bad)
	}
}

func TestPaths(t *testing.T) {
	s := newServer(t, ok)
	ctx := requestContext(&fakeExchanger{}, &caller{namespace: "stacks-1"})
	client, err := ClientFor(ctx)
	require.NoError(t, err)

	for _, path := range []string{
		"/api/users/1/teams",
		"/apis",
		"apis/iam.grafana.app",
		"/apis/../api/teams/search",
		"/apis/x/../../api/teams/search",
		"http://evil.example/apis/x",
		"//evil.example/apis/x",
	} {
		_, err := client.NewRequest(ctx, http.MethodGet, path, nil)
		require.Error(t, err, path)
	}

	t.Run("Do refuses a request for anywhere else", func(t *testing.T) {
		for _, target := range []string{"http://evil.example/apis/x", s.URL + "/api/teams/search", s.URL + "/other"} {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
			require.NoError(t, err)
			_, err = client.Do(req) //nolint:bodyclose // refused
			require.Error(t, err, target)
		}
		require.Empty(t, s.requests, "nothing was sent")
	})
}

func TestResponses(t *testing.T) {
	t.Run("the status is the plugin's to read", func(t *testing.T) {
		newServer(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
		ctx := requestContext(&fakeExchanger{}, &caller{namespace: "stacks-1"})
		client, err := ClientFor(ctx)
		require.NoError(t, err)

		status, err := get(ctx, client, "/apis/g/v1/things", new(map[string]any))
		require.NoError(t, err)
		require.Equal(t, http.StatusForbidden, status)
	})

	t.Run("a redirect is not followed", func(t *testing.T) {
		elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("the redirect target was called, and would have been sent the token")
		}))
		t.Cleanup(elsewhere.Close)
		newServer(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL+"/apis/x", http.StatusFound)
		})
		ctx := requestContext(&fakeExchanger{}, &caller{namespace: "stacks-1"})
		client, err := ClientFor(ctx)
		require.NoError(t, err)

		status, err := get(ctx, client, "/apis/g/v1/things", new(map[string]any))
		require.NoError(t, err)
		require.Equal(t, http.StatusFound, status)
	})

	t.Run("calls with another context act for that context's caller, or fail", func(t *testing.T) {
		s := newServer(t, ok)
		client, err := ClientFor(requestContext(&fakeExchanger{}, &caller{namespace: "stacks-1"}))
		require.NoError(t, err)

		_, err = get(context.Background(), client, "/apis/g/v1/things", new(map[string]any))
		require.ErrorIs(t, err, auth.ErrNoCredentials)
		require.Empty(t, s.requests)
	})
}

func TestPostWithBody(t *testing.T) {
	var gotBody string
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusCreated)
	})
	ctx := requestContext(&fakeExchanger{}, &caller{namespace: "stacks-1"})
	client, err := ClientFor(ctx)
	require.NoError(t, err)

	req, err := client.NewRequest(ctx, http.MethodPost, "/apis/g/v1/namespaces/{namespace}/things", strings.NewReader(`{"a":1}`))
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	require.Equal(t, http.StatusCreated, resp.StatusCode)
	require.Equal(t, `{"a":1}`, gotBody)
	require.Equal(t, http.MethodPost, s.requests[0].Method)
}

func TestAPIServerTransport(t *testing.T) {
	t.Setenv(auth.EnvVarAPIAccessCAFile, "")
	t.Setenv(auth.EnvVarAPIAccessInsecureTLS, "")
	tlsOf := func(t *testing.T) *tls.Config {
		t.Helper()
		rt, err := newAPIServerTransport()
		require.NoError(t, err)
		return rt.(*http.Transport).TLSClientConfig
	}

	require.False(t, tlsOf(t).InsecureSkipVerify, "verified by default")

	t.Setenv(auth.EnvVarAPIAccessInsecureTLS, "true")
	require.True(t, tlsOf(t).InsecureSkipVerify)
	t.Setenv(auth.EnvVarAPIAccessInsecureTLS, "")

	t.Run("a CA file", func(t *testing.T) {
		tlsServer := httptest.NewTLSServer(http.HandlerFunc(ok))
		t.Cleanup(tlsServer.Close)
		caFile := filepath.Join(t.TempDir(), "ca.crt")
		require.NoError(t, os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsServer.Certificate().Raw}), 0o600))
		t.Setenv(auth.EnvVarAPIAccessCAFile, caFile)

		rt, err := newAPIServerTransport()
		require.NoError(t, err)
		resp, err := (&http.Client{Transport: rt}).Get(tlsServer.URL) //nolint:noctx // a test
		require.NoError(t, err, "the server's certificate is trusted through the CA file")
		require.NoError(t, resp.Body.Close())
	})

	t.Run("a bad CA file", func(t *testing.T) {
		t.Setenv(auth.EnvVarAPIAccessCAFile, "/no/such/ca.crt")
		_, err := newAPIServerTransport()
		require.ErrorContains(t, err, auth.EnvVarAPIAccessCAFile)

		empty := filepath.Join(t.TempDir(), "empty.crt")
		require.NoError(t, os.WriteFile(empty, []byte("not a certificate"), 0o600))
		t.Setenv(auth.EnvVarAPIAccessCAFile, empty)
		_, err = newAPIServerTransport()
		require.ErrorContains(t, err, "no certificates")
	})
}
