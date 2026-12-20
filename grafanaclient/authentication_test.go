package grafanaclient

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/grafana/authlib/types"
	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
)

// getAPI sends a GET for path with client, in ctx.
func getAPI(ctx context.Context, client resourceclient.APIClient, path string) (*http.Response, error) {
	req, err := client.NewRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

// legacyAPIAccessEnvVars are the names the API access variables replace,
// which the plugin SDK still reads when the new names are unset.
var legacyAPIAccessEnvVars = map[string]string{ //nolint:gosec // variable names, not credentials
	env.APIAccessRouterURL:        "API_ACCESS_ROUTER_URL",
	env.APIAccessCAFile:           "API_ACCESS_CA_FILE",
	env.APIAccessInsecureTLS:      "API_ACCESS_INSECURE_TLS",
	env.APIAccessCAPToken:         "API_ACCESS_CAP_TOKEN",
	env.APIAccessTokenExchangeURL: "API_ACCESS_TOKEN_EXCHANGE_URL",
	env.APIAccessBearerToken:      "API_ACCESS_BEARER_TOKEN",
}

func setAPIAccessEnv(t *testing.T) {
	t.Helper()
	for key, legacy := range legacyAPIAccessEnvVars {
		t.Setenv(key, "")
		t.Setenv(legacy, "")
	}
	t.Setenv(env.APIAccessRouterURL, "https://router.test")
}

func TestClientAuthentication(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		// tls serves the API over TLS with a certificate the client does not trust.
		tls        bool
		wantToken  string
		wantLegacy bool
		wantErr    string
	}{
		{
			name:      "bearer authentication",
			env:       map[string]string{env.APIAccessBearerToken: "test-token"},
			wantToken: "test-token",
		},
		{
			name:    "CA file is read",
			env:     map[string]string{env.APIAccessBearerToken: "test-token", env.APIAccessCAFile: "/example/ca.pem"},
			wantErr: "read CA file",
		},
		{
			name:      "insecure TLS is applied",
			env:       map[string]string{env.APIAccessBearerToken: "test-token", env.APIAccessInsecureTLS: "true"},
			tls:       true,
			wantToken: "test-token",
		},
		{
			name:    "certificates are checked without insecure TLS",
			env:     map[string]string{env.APIAccessBearerToken: "test-token"},
			tls:     true,
			wantErr: "certificate",
		},
		{
			name:    "missing credentials",
			wantErr: "no token exchange credentials:",
		},
		{
			name:    "partial exchange credentials do not fall back to bearer",
			env:     map[string]string{env.APIAccessCAPToken: "test-cap", env.APIAccessBearerToken: "test-token"},
			wantErr: "token exchange: GF_API_ACCESS_CAP_TOKEN is set but GF_API_ACCESS_TOKEN_EXCHANGE_URL is not",
		},
		{
			name:       "legacy names are still read",
			env:        map[string]string{"API_ACCESS_BEARER_TOKEN": "test-token"},
			wantLegacy: true,
			wantToken:  "test-token",
		},
		{
			name:      "new names take precedence over legacy names",
			env:       map[string]string{env.APIAccessBearerToken: "test-token", "API_ACCESS_BEARER_TOKEN": "legacy-token"},
			wantToken: "test-token",
		},
		{
			name:    "missing URL",
			env:     map[string]string{env.APIAccessRouterURL: ""},
			wantErr: "no API server URL: set GF_API_ACCESS_ROUTER_URL",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setAPIAccessEnv(t)
			var gotToken atomic.Value
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotToken.Store(r.Header.Get("Authorization"))
				w.WriteHeader(http.StatusOK)
			})
			backend := httptest.NewServer(handler)
			if tt.tls {
				backend.Close()
				backend = httptest.NewTLSServer(handler)
			}
			defer backend.Close()
			if tt.wantLegacy {
				t.Setenv(env.APIAccessRouterURL, "")
				t.Setenv("API_ACCESS_ROUTER_URL", backend.URL)
			} else {
				t.Setenv(env.APIAccessRouterURL, backend.URL)
			}
			for key, value := range tt.env {
				t.Setenv(key, value)
			}
			client, err := New(WithAudiences("example.test", "grafana", "router.test"))
			if err == nil {
				var resp *http.Response
				resp, err = getAPI(context.Background(), client, "/apis/example.test/v1/examples")
				if err == nil {
					_ = resp.Body.Close()
				}
			}
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "Bearer "+tt.wantToken, gotToken.Load())
		})
	}
}

func TestClientAuthentication_TokenExchange(t *testing.T) {
	tests := []struct {
		name          string
		additions     []string
		wantAudiences []string
		deny          bool
	}{
		{name: "explicit audiences", wantAudiences: []string{"example.test", "grafana"}},
		{name: "additional audience", additions: []string{"router.test"}, wantAudiences: []string{"example.test", "grafana", "router.test"}},
		{name: "unauthorized audience", additions: []string{"router.test"}, wantAudiences: []string{"example.test", "grafana", "router.test"}, deny: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setAPIAccessEnv(t)
			t.Setenv(env.APIAccessBearerToken, "unused-legacy-token")
			var signerCalls atomic.Int32
			signer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				signerCalls.Add(1)
				assert.Equal(t, "Bearer test-cap", r.Header.Get("Authorization"))
				var request struct {
					Audiences []string `json:"audiences"`
					Namespace string   `json:"namespace"`
				}
				if !assert.NoError(t, json.UnmarshalRead(r.Body, &request)) {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				assert.Equal(t, tt.wantAudiences, request.Audiences)
				// Additional audiences must not change the existing namespace scope.
				assert.Equal(t, "*", request.Namespace)
				if tt.deny {
					w.WriteHeader(http.StatusForbidden)
					_, _ = io.WriteString(w, `{"error":"audience not allowed"}`)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"data":{"token":"test-access-token"}}`)
			}))
			defer signer.Close()
			var resourceCalls atomic.Int32
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				resourceCalls.Add(1)
				assert.Equal(t, "Bearer test-access-token", r.Header.Get("Authorization"))
				assert.Equal(t, "test-access-token", r.Header.Get("X-Access-Token"))
				w.WriteHeader(http.StatusOK)
			}))
			defer backend.Close()
			t.Setenv(env.APIAccessRouterURL, backend.URL)
			t.Setenv(env.APIAccessTokenExchangeURL, signer.URL)
			t.Setenv(env.APIAccessCAPToken, "test-cap")

			client, err := New(WithAudiences(append([]string{"example.test", "grafana"}, tt.additions...)...), WithAllNamespaces())
			require.NoError(t, err)
			response, err := getAPI(context.Background(), client, "/apis/example.test/v1/examples")
			assert.Equal(t, int32(1), signerCalls.Load())
			if tt.deny {
				require.ErrorContains(t, err, "audience not allowed")
				assert.Zero(t, resourceCalls.Load())
				return
			}
			require.NoError(t, err)
			defer func() { _ = response.Body.Close() }()
			assert.Equal(t, http.StatusOK, response.StatusCode)
			assert.Equal(t, int32(1), resourceCalls.Load())
		})
	}
}

// kubeConfigCaller is a caller's AuthInfo, as the plugin SDK gives a handler.
type kubeConfigCaller struct {
	types.AuthInfo
	accessToken, idToken, namespace string
}

func (c kubeConfigCaller) GetAccessToken() string { return c.accessToken }
func (c kubeConfigCaller) GetIDToken() string     { return c.idToken }
func (c kubeConfigCaller) GetNamespace() string   { return c.namespace }

func TestClientAuthentication_ExchangesOnBehalfOfCaller(t *testing.T) {
	scopedWildcard, err := auth.WithRequestNamespace(types.WithAuthInfo(context.Background(), kubeConfigCaller{accessToken: "caller-access-token", namespace: "*"}), "stacks-2")
	require.NoError(t, err)
	scopedBackground, err := auth.WithRequestNamespace(context.Background(), "stacks-2")
	require.NoError(t, err)
	// What the plugin SDK makes of a plugin protocol v2 call that has no token.
	unauthenticated, err := auth.NewRequestAuthenticator(auth.Settings{}).AuthenticateHeader(context.Background(), "stacks-1", "")
	require.NoError(t, err)
	unverified, err := auth.NewRequestAuthenticator(auth.Settings{}).AuthenticateHeader(context.Background(), "stacks-1", "unverified-access-token")
	require.NoError(t, err)

	tests := []struct {
		name             string
		ctx              context.Context
		wantSubjectToken string
		wantNamespace    string
		wantErr          string
		denyExchange     bool
	}{
		{
			name:             "with caller",
			ctx:              types.WithAuthInfo(context.Background(), kubeConfigCaller{accessToken: "caller-access-token", namespace: "stacks-1"}),
			wantSubjectToken: "caller-access-token",
			wantNamespace:    "stacks-1",
		},
		{
			name:             "caller access token takes precedence over ID tokens",
			ctx:              types.WithAuthInfo(context.Background(), kubeConfigCaller{accessToken: "caller-access-token", idToken: "auth-info-id-token", namespace: "stacks-1"}), //nolint:gosec // Test identity tokens.
			wantSubjectToken: "caller-access-token",
			wantNamespace:    "stacks-1",
		},
		{
			name:             "caller AuthInfo can supply an ID token",
			ctx:              types.WithAuthInfo(context.Background(), kubeConfigCaller{idToken: "caller-id-token", namespace: "stacks-1"}),
			wantSubjectToken: "caller-id-token",
			wantNamespace:    "stacks-1",
		},
		{
			name:          "without caller, as the plugin's own work, acts as the plugin",
			ctx:           context.Background(),
			wantNamespace: "*",
		},
		{
			name:          "background work preserves an explicit namespace",
			ctx:           scopedBackground,
			wantNamespace: "stacks-2",
		},
		{
			name:          "a plugin request without caller acts as the plugin",
			ctx:           unauthenticated,
			wantNamespace: "stacks-1",
		},
		{
			name:    "a caller without a usable token never falls back to the plugin",
			ctx:     types.WithAuthInfo(context.Background(), kubeConfigCaller{namespace: "stacks-1"}),
			wantErr: auth.ErrNoCaller.Error(),
		},
		{
			name:    "an unverified caller token never falls back to the plugin",
			ctx:     unverified,
			wantErr: auth.ErrNoCaller.Error(),
		},
		{
			name:    "request namespace must be covered by the caller",
			ctx:     types.WithAuthInfo(scopedBackground, kubeConfigCaller{accessToken: "caller-access-token", namespace: "stacks-1"}),
			wantErr: auth.ErrNamespace.Error(),
		},
		{
			name:             "a denied caller exchange never retries as the plugin",
			ctx:              types.WithAuthInfo(context.Background(), kubeConfigCaller{accessToken: "caller-access-token", namespace: "stacks-1"}),
			wantSubjectToken: "caller-access-token",
			wantNamespace:    "stacks-1",
			wantErr:          "caller exchange denied",
			denyExchange:     true,
		},
		{
			name:             "a scoped wildcard caller retains its identity",
			ctx:              scopedWildcard,
			wantSubjectToken: "caller-access-token",
			wantNamespace:    "stacks-2",
		},
		{
			name:    "a caller for every namespace needs a request namespace",
			ctx:     types.WithAuthInfo(context.Background(), kubeConfigCaller{accessToken: "caller-access-token", namespace: "*"}),
			wantErr: auth.ErrNamespace.Error(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setAPIAccessEnv(t)
			var exchanges atomic.Int32
			var gotSubjectToken, gotNamespace string
			signer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				exchanges.Add(1)
				var body struct {
					SubjectToken string `json:"subjectToken"`
					Namespace    string `json:"namespace"`
				}
				assert.NoError(t, json.UnmarshalRead(r.Body, &body))
				gotSubjectToken, gotNamespace = body.SubjectToken, body.Namespace
				if tt.denyExchange {
					w.WriteHeader(http.StatusForbidden)
					_, _ = io.WriteString(w, `{"error":"caller exchange denied"}`)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"data":{"token":"test-access-token"}}`)
			}))
			defer signer.Close()
			var resourceCalls atomic.Int32
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				resourceCalls.Add(1)
				w.WriteHeader(http.StatusOK)
			}))
			defer backend.Close()
			t.Setenv(env.APIAccessRouterURL, backend.URL)
			t.Setenv(env.APIAccessTokenExchangeURL, signer.URL)
			t.Setenv(env.APIAccessCAPToken, "test-cap")

			client, err := New(WithAudiences("example.test", "grafana"), WithAllNamespaces())
			require.NoError(t, err)
			request, err := client.NewRequest(tt.ctx, http.MethodGet, "/apis/example.test/v1/examples", nil)
			require.NoError(t, err)
			response, err := client.Do(request)
			assert.True(t, request.Context() == tt.ctx, "the original request context is unchanged")
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				if tt.denyExchange {
					assert.Equal(t, int32(1), exchanges.Load(), "no retry with the plugin's identity")
					assert.Equal(t, tt.wantSubjectToken, gotSubjectToken)
					assert.Equal(t, tt.wantNamespace, gotNamespace)
				} else {
					assert.Zero(t, exchanges.Load(), "no token is asked for")
				}
				assert.Zero(t, resourceCalls.Load(), "and nothing is sent")
				return
			}
			require.NoError(t, err)
			defer func() { _ = response.Body.Close() }()

			assert.Equal(t, tt.wantSubjectToken, gotSubjectToken)
			assert.Equal(t, tt.wantNamespace, gotNamespace)
			assert.Equal(t, int32(1), resourceCalls.Load())
		})
	}
}

func TestLegacyBearerCannotRequireCaller(t *testing.T) {
	setAPIAccessEnv(t)
	t.Setenv(env.APIAccessBearerToken, "test-token")
	_, err := New(WithRequireCaller())
	require.ErrorContains(t, err, "WithRequireCaller requires token exchange")
}
