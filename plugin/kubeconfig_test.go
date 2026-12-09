package plugin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/grafana/authlib/types"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/rest"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/k8s"
)

// Keep compatibility with callers that store the original function value.
var _ func(app.ManifestData) (*rest.Config, error) = BuildKubeConfig

func TestTokenExchangeAudiences(t *testing.T) {
	manifest := app.ManifestData{
		Group: "example.test",
		ExtraPermissions: &app.Permissions{
			AccessKinds: []app.KindPermission{
				{Group: "other.test"},
				{Group: "example.test"},
			},
			DelegatedAccessKinds: []app.KindPermission{
				{Group: "delegated.test"},
				{Group: "other.test"},
			},
		},
	}
	tests := []struct {
		name      string
		manifest  app.ManifestData
		additions []string
		want      []string
	}{
		{
			name:     "manifest audiences are preserved",
			manifest: manifest,
			want:     []string{"example.test", "grafana", "other.test", "delegated.test"},
		},
		{
			name:      "additional audience is appended",
			manifest:  manifest,
			additions: []string{"router.test"},
			want:      []string{"example.test", "grafana", "other.test", "delegated.test", "router.test"},
		},
		{
			name:      "duplicate and empty additions are ignored",
			manifest:  manifest,
			additions: []string{"other.test", "delegated.test", "router.test", "", "router.test"},
			want:      []string{"example.test", "grafana", "other.test", "delegated.test", "router.test"},
		},
		{
			name: "empty manifest group retains existing behavior",
			want: []string{"", "grafana"},
		},
		{
			name:      "empty additions do not remove an empty manifest group",
			additions: []string{"", "router.test"},
			want:      []string{"", "grafana", "router.test"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TokenExchangeAudiences(tt.manifest, tt.additions...)
			assert.Equal(t, tt.want, got)
		})
	}
}

// legacyAPIAccessEnvVars are the names the API access variables replace,
// which the plugin SDK still reads when the new names are unset.
var legacyAPIAccessEnvVars = map[string]string{ //nolint:gosec // variable names, not credentials
	auth.EnvVarAPIAccessRouterURL:        "API_ACCESS_ROUTER_URL",
	auth.EnvVarAPIAccessCAFile:           "API_ACCESS_CA_FILE",
	auth.EnvVarAPIAccessInsecureTLS:      "API_ACCESS_INSECURE_TLS",
	auth.EnvVarAPIAccessCAPToken:         "API_ACCESS_CAP_TOKEN",
	auth.EnvVarAPIAccessTokenExchangeURL: "API_ACCESS_TOKEN_EXCHANGE_URL",
	auth.EnvVarAPIAccessBearerToken:      "API_ACCESS_BEARER_TOKEN",
}

func setKubeConfigEnv(t *testing.T) {
	t.Helper()
	for key, legacy := range legacyAPIAccessEnvVars {
		t.Setenv(key, "")
		t.Setenv(legacy, "")
	}
	t.Setenv(auth.EnvVarAPIAccessRouterURL, "https://router.test")
}

func TestBuildKubeConfigWithOptions(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    *rest.Config
		wantErr string
	}{
		{
			name: "bearer authentication",
			env:  map[string]string{auth.EnvVarAPIAccessBearerToken: "test-token"},
			want: &rest.Config{Host: "https://router.test", APIPath: "/apis", BearerToken: "test-token"},
		},
		{
			name: "CA file is preserved",
			env:  map[string]string{auth.EnvVarAPIAccessBearerToken: "test-token", auth.EnvVarAPIAccessCAFile: "/example/ca.pem"},
			want: &rest.Config{Host: "https://router.test", APIPath: "/apis", BearerToken: "test-token", TLSClientConfig: rest.TLSClientConfig{CAFile: "/example/ca.pem"}},
		},
		{
			name: "insecure TLS is preserved",
			env:  map[string]string{auth.EnvVarAPIAccessBearerToken: "test-token", auth.EnvVarAPIAccessInsecureTLS: "true"},
			want: &rest.Config{Host: "https://router.test", APIPath: "/apis", BearerToken: "test-token", TLSClientConfig: rest.TLSClientConfig{Insecure: true}},
		},
		{
			name:    "missing credentials",
			wantErr: "no credentials provided: set GF_API_ACCESS_TOKEN_EXCHANGE_URL+GF_API_ACCESS_CAP_TOKEN or GF_API_ACCESS_BEARER_TOKEN",
		},
		{
			name:    "partial exchange credentials do not fall back to bearer",
			env:     map[string]string{auth.EnvVarAPIAccessCAPToken: "test-cap", auth.EnvVarAPIAccessBearerToken: "test-token"},
			wantErr: "token exchange: GF_API_ACCESS_CAP_TOKEN is set but GF_API_ACCESS_TOKEN_EXCHANGE_URL is not",
		},
		{
			name: "legacy names are still read",
			env:  map[string]string{auth.EnvVarAPIAccessRouterURL: "", "API_ACCESS_ROUTER_URL": "https://legacy.test", "API_ACCESS_BEARER_TOKEN": "test-token", "API_ACCESS_CA_FILE": "/example/ca.pem"},
			want: &rest.Config{Host: "https://legacy.test", APIPath: "/apis", BearerToken: "test-token", TLSClientConfig: rest.TLSClientConfig{CAFile: "/example/ca.pem"}},
		},
		{
			name: "new names take precedence over legacy names",
			env:  map[string]string{"API_ACCESS_ROUTER_URL": "https://legacy.test", auth.EnvVarAPIAccessBearerToken: "test-token", "API_ACCESS_BEARER_TOKEN": "legacy-token"},
			want: &rest.Config{Host: "https://router.test", APIPath: "/apis", BearerToken: "test-token"},
		},
		{
			name:    "missing URL",
			env:     map[string]string{auth.EnvVarAPIAccessRouterURL: ""},
			wantErr: "no url provided: set GF_API_ACCESS_ROUTER_URL",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setKubeConfigEnv(t)
			for key, value := range tt.env {
				t.Setenv(key, value)
			}
			manifest := app.ManifestData{Group: "example.test"}
			// Both entry points must preserve these concrete authentication settings.
			for _, build := range []func(app.ManifestData) (*rest.Config, error){
				BuildKubeConfig,
				func(m app.ManifestData) (*rest.Config, error) {
					return BuildKubeConfigWithOptions(m, KubeConfigOptions{AdditionalTokenAudiences: []string{"router.test"}})
				},
			} {
				got, err := build(manifest)
				if tt.wantErr != "" {
					require.EqualError(t, err, tt.wantErr)
					continue
				}
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			}
		})
	}
}

func TestBuildKubeConfigWithOptions_TokenExchange(t *testing.T) {
	tests := []struct {
		name          string
		additions     []string
		wantAudiences []string
		deny          bool
	}{
		{name: "manifest audiences", wantAudiences: []string{"example.test", "grafana"}},
		{name: "additional audience", additions: []string{"router.test"}, wantAudiences: []string{"example.test", "grafana", "router.test"}},
		{name: "unauthorized audience", additions: []string{"router.test"}, wantAudiences: []string{"example.test", "grafana", "router.test"}, deny: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setKubeConfigEnv(t)
			var signerCalls atomic.Int32
			signer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				signerCalls.Add(1)
				assert.Equal(t, "Bearer test-cap", r.Header.Get("Authorization"))
				var request struct {
					Audiences []string `json:"audiences"`
					Namespace string   `json:"namespace"`
				}
				if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&request)) {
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
			t.Setenv(auth.EnvVarAPIAccessRouterURL, backend.URL)
			t.Setenv(auth.EnvVarAPIAccessTokenExchangeURL, signer.URL)
			t.Setenv(auth.EnvVarAPIAccessCAPToken, "test-cap")

			cfg, err := BuildKubeConfigWithOptions(app.ManifestData{Group: "example.test"}, KubeConfigOptions{AdditionalTokenAudiences: tt.additions})
			require.NoError(t, err)
			client, err := rest.HTTPClientFor(cfg)
			require.NoError(t, err)
			response, err := client.Get(backend.URL + "/apis/example.test/v1/examples")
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

func TestBuildKubeConfigWithOptions_ExchangesOnBehalfOfCaller(t *testing.T) {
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
			ctx:              k8s.ContextWithIDToken(types.WithAuthInfo(context.Background(), kubeConfigCaller{accessToken: "caller-access-token", idToken: "auth-info-id-token", namespace: "stacks-1"}), "legacy-id-token"),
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
			name:    "a legacy ID token is refused, not dropped",
			ctx:     k8s.ContextWithIDToken(context.Background(), "caller-id-token"),
			wantErr: errLegacyIDToken.Error(),
		},
		{
			name:             "a scoped wildcard caller retains its identity",
			ctx:              scopedWildcard,
			wantSubjectToken: "caller-access-token",
			wantNamespace:    "stacks-2",
		},
		{
			// k8s.NewTokenExchangeRestConfig exchanges for "*" here.
			name:    "a caller for every namespace needs a request namespace",
			ctx:     types.WithAuthInfo(context.Background(), kubeConfigCaller{accessToken: "caller-access-token", namespace: "*"}),
			wantErr: auth.ErrNamespace.Error(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setKubeConfigEnv(t)
			var exchanges atomic.Int32
			var gotSubjectToken, gotNamespace string
			signer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				exchanges.Add(1)
				var body struct {
					SubjectToken string `json:"subjectToken"`
					Namespace    string `json:"namespace"`
				}
				assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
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
			t.Setenv(auth.EnvVarAPIAccessRouterURL, backend.URL)
			t.Setenv(auth.EnvVarAPIAccessTokenExchangeURL, signer.URL)
			t.Setenv(auth.EnvVarAPIAccessCAPToken, "test-cap")

			cfg, err := BuildKubeConfigWithOptions(app.ManifestData{Group: "example.test"}, KubeConfigOptions{})
			require.NoError(t, err)
			client, err := rest.HTTPClientFor(cfg)
			require.NoError(t, err)
			request, err := http.NewRequestWithContext(tt.ctx, http.MethodGet, backend.URL+"/apis/example.test/v1/examples", nil)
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

func TestTokenExchangeAudiences_CopiesAdditions(t *testing.T) {
	additions := []string{"router.test"}
	got := TokenExchangeAudiences(app.ManifestData{Group: "example.test"}, additions...)
	additions[0] = "changed.test"
	assert.Equal(t, []string{"example.test", "grafana", "router.test"}, got)
}
