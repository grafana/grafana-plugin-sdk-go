package plugin

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/grafana/authlib/authn"
	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdkapi "github.com/grafana/grafana-plugin-sdk-go/v3/api"
)

// signAccessToken returns an access token, as a token exchange signs one, with
// the given permissions.
func signAccessToken(t *testing.T, permissions, delegated []string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key},
		(&jose.SignerOptions{}).WithType(jose.ContentType(authn.TokenTypeAccess)))
	require.NoError(t, err)
	token, err := jwt.Signed(signer).Claims(jwt.Claims{
		Subject: "access-policy:my-app",
		Expiry:  jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).Claims(authn.AccessTokenClaims{
		Namespace:            "*",
		Permissions:          permissions,
		DelegatedPermissions: delegated,
	}).Serialize()
	require.NoError(t, err)
	return token
}

type fakeExchanger struct {
	token string
	err   error
	calls int
	req   authn.TokenExchangeRequest
}

func (e *fakeExchanger) Exchange(_ context.Context, req authn.TokenExchangeRequest) (*authn.TokenExchangeResponse, error) {
	e.calls++
	e.req = req
	if e.err != nil {
		return nil, e.err
	}
	return &authn.TokenExchangeResponse{Token: e.token}, nil
}

func folders(actions ...sdkapi.KindPermissionAction) sdkapi.KindPermission {
	return sdkapi.KindPermission{Group: "folder.grafana.app", Resource: "folders", Actions: actions}
}

func dashboards(actions ...sdkapi.KindPermissionAction) sdkapi.KindPermission {
	return sdkapi.KindPermission{Group: "dashboard.grafana.app", Resource: "dashboards", Actions: actions}
}

func agents(actions ...sdkapi.KindPermissionAction) sdkapi.KindPermission {
	return sdkapi.KindPermission{Group: "agenthub.ext.grafana.app", Resource: "agents", Actions: actions}
}

func manifestWith(p *sdkapi.Permissions) sdkapi.GroupDefinition {
	return sdkapi.GroupDefinition{AppName: "my-app", Group: "myapp.ext.grafana.app", ExtraPermissions: p}
}

func testAPIAccessCheck(manifest sdkapi.GroupDefinition, exchanger authn.TokenExchanger) *apiAccessCheck {
	return &apiAccessCheck{manifest: manifest, audiences: sdkapi.TokenExchangeAudiences(manifest), exchanger: exchanger, now: time.Now}
}

func TestNewAPIAccessCheckWithoutPermissions(t *testing.T) {
	// No CAP token is needed for a manifest that requests nothing.
	assert.Nil(t, newAPIAccessCheck(manifestWith(nil)))
	assert.Nil(t, newAPIAccessCheck(manifestWith(&sdkapi.Permissions{})))
	assert.Nil(t, newAPIAccessCheck(manifestWith(&sdkapi.Permissions{
		AccessKinds:          []sdkapi.KindPermission{folders()},
		DelegatedAccessKinds: []sdkapi.KindPermission{dashboards()},
	})), "kinds without actions request nothing")
	assert.NotNil(t, newAPIAccessCheck(manifestWith(&sdkapi.Permissions{DelegatedAccessKinds: []sdkapi.KindPermission{dashboards("get")}})))
}

func TestNewAPIAccessCheckConfiguration(t *testing.T) {
	for _, key := range []string{env.APIAccessCAPToken, env.APIAccessTokenExchangeURL, "API_ACCESS_CAP_TOKEN", "API_ACCESS_TOKEN_EXCHANGE_URL"} {
		t.Setenv(key, "")
	}
	manifest := manifestWith(&sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get")}})

	t.Run("no CAP token", func(t *testing.T) {
		t.Setenv(env.APIAccessTokenExchangeURL, "https://exchange.example")
		t.Setenv(env.APIAccessBearerToken, "a-bearer-token") //nolint:staticcheck // a bearer token is not enough
		err := newAPIAccessCheck(manifest).Check(context.Background())
		assert.ErrorContains(t, err, env.APIAccessCAPToken+" is not set")
	})
	t.Run("no token exchange URL", func(t *testing.T) {
		t.Setenv(env.APIAccessCAPToken, "a-cap-token")
		err := newAPIAccessCheck(manifest).Check(context.Background())
		assert.ErrorContains(t, err, env.APIAccessTokenExchangeURL+" is not set")
	})
	t.Run("configured", func(t *testing.T) {
		t.Setenv(env.APIAccessCAPToken, "a-cap-token")
		t.Setenv(env.APIAccessTokenExchangeURL, "https://exchange.example")
		check := newAPIAccessCheck(manifest)
		require.NotNil(t, check)
		assert.NoError(t, check.configErr)
		assert.NotNil(t, check.exchanger)
	})
}

func TestAPIAccessCheck(t *testing.T) {
	for _, tt := range []struct {
		name        string
		permissions *sdkapi.Permissions
		granted     []string
		delegated   []string
		wantErr     string
	}{
		{
			name:        "every action granted",
			permissions: &sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get", "list")}},
			granted:     []string{"folder.grafana.app/folders:get"},
		},
		{
			name:        "the policy may grant more than requested",
			permissions: &sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get")}},
			granted:     []string{"folder.grafana.app/folders:get", "folder.grafana.app/folders:create", "dashboard.grafana.app:*"},
		},
		{
			name:        "granted by wildcards",
			permissions: &sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get", "create"), dashboards("delete")}},
			granted:     []string{"folder.grafana.app/folders:*", "dashboard.grafana.app:*"},
		},
		{
			name:        "missing actions",
			permissions: &sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get", "create"), dashboards("get")}},
			granted:     []string{"folder.grafana.app/folders:get"},
			wantErr:     "the access policy does not grant folder.grafana.app/folders:create, dashboard.grafana.app/dashboards:get",
		},
		{
			name:        "delegation is not checked without delegated access kinds",
			permissions: &sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get")}},
			granted:     []string{"folder.grafana.app/folders:get"},
		},
		{
			name: "delegates access kinds and delegated access kinds",
			permissions: &sdkapi.Permissions{
				AccessKinds:          []sdkapi.KindPermission{folders("get")},
				DelegatedAccessKinds: []sdkapi.KindPermission{dashboards("get", "update")},
			},
			granted:   []string{"folder.grafana.app/folders:get"},
			delegated: []string{"folder.grafana.app/folders:get", "dashboard.grafana.app/dashboards:*"},
		},
		{
			name: "delegation missing",
			permissions: &sdkapi.Permissions{
				AccessKinds:          []sdkapi.KindPermission{folders("get")},
				DelegatedAccessKinds: []sdkapi.KindPermission{dashboards("get", "update")},
			},
			granted:   []string{"folder.grafana.app/folders:get"},
			delegated: []string{"dashboard.grafana.app/dashboards:get"},
			wantErr:   "the access policy does not delegate folder.grafana.app/folders:get, dashboard.grafana.app/dashboards:update",
		},
		{
			name: "delegation into an app plugin's group needs app access",
			permissions: &sdkapi.Permissions{
				DelegatedAccessKinds: []sdkapi.KindPermission{agents("get")},
			},
			delegated: []string{"agenthub.ext.grafana.app/agents:get"},
			wantErr:   "the access policy does not delegate plugins.app:access",
		},
		{
			name: "delegated app access",
			permissions: &sdkapi.Permissions{
				AccessKinds:          []sdkapi.KindPermission{agents("get")},
				DelegatedAccessKinds: []sdkapi.KindPermission{dashboards("get")},
			},
			granted:   []string{"agenthub.ext.grafana.app/agents:get"},
			delegated: []string{"agenthub.ext.grafana.app:*", "dashboard.grafana.app/dashboards:*", "plugins.app:access", "folder.grafana.app/folders:get"},
		},
		{
			name: "app access is matched exactly",
			permissions: &sdkapi.Permissions{
				DelegatedAccessKinds: []sdkapi.KindPermission{agents("get")},
			},
			delegated: []string{"agenthub.ext.grafana.app/agents:get", "plugins.app:*"},
			wantErr:   "the access policy does not delegate plugins.app:access",
		},
		{
			name:        "app access is not needed without delegation",
			permissions: &sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{agents("get")}},
			granted:     []string{"agenthub.ext.grafana.app/agents:get"},
		},
		{
			name: "only delegated access kinds",
			permissions: &sdkapi.Permissions{
				DelegatedAccessKinds: []sdkapi.KindPermission{dashboards("get")},
			},
			wantErr: "the access policy does not delegate dashboard.grafana.app/dashboards:get",
		},
		{
			name: "grant and delegation missing",
			permissions: &sdkapi.Permissions{
				AccessKinds:          []sdkapi.KindPermission{folders("get")},
				DelegatedAccessKinds: []sdkapi.KindPermission{dashboards("get")},
			},
			wantErr: "the access policy does not grant folder.grafana.app/folders:get; the access policy does not delegate folder.grafana.app/folders:get, dashboard.grafana.app/dashboards:get",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manifest := manifestWith(tt.permissions)
			exchanger := &fakeExchanger{token: signAccessToken(t, tt.granted, tt.delegated)}
			err := testAPIAccessCheck(manifest, exchanger).Check(context.Background())
			if tt.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tt.wantErr)
			}
			// A token of the app's own, for the audiences its clients request.
			assert.Equal(t, authn.TokenExchangeRequest{Namespace: "*", Audiences: sdkapi.TokenExchangeAudiences(manifest)}, exchanger.req)
		})
	}
}

func TestAPIAccessCheckExchangeFailure(t *testing.T) {
	manifest := manifestWith(&sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get")}})
	exchanger := &fakeExchanger{err: errors.New("audience not allowed")}
	check := testAPIAccessCheck(manifest, exchanger)
	now := time.Now()
	check.now = func() time.Time { return now }

	err := check.Check(context.Background())
	assert.ErrorContains(t, err, "exchanging the "+env.APIAccessCAPToken+" for audiences myapp.ext.grafana.app, grafana, folder.grafana.app: audience not allowed")

	// The failure is reported, without another exchange, until the retry interval passes.
	assert.Equal(t, err, check.Check(context.Background()))
	assert.Equal(t, 1, exchanger.calls)

	exchanger.err, exchanger.token = nil, signAccessToken(t, []string{"folder.grafana.app/folders:get"}, nil)
	now = now.Add(apiAccessRetryInterval)
	assert.NoError(t, check.Check(context.Background()))
	assert.Equal(t, 2, exchanger.calls)
}

func TestAPIAccessCheckCanceledProbeIsNotCached(t *testing.T) {
	manifest := manifestWith(&sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get")}})
	exchanger := &fakeExchanger{err: context.Canceled}
	check := testAPIAccessCheck(manifest, exchanger)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.Error(t, check.Check(ctx))

	exchanger.err, exchanger.token = nil, signAccessToken(t, []string{"folder.grafana.app/folders:get"}, nil)
	assert.NoError(t, check.Check(context.Background()))
	assert.Equal(t, 2, exchanger.calls)
}

func TestAPIAccessCheckInvalidToken(t *testing.T) {
	manifest := manifestWith(&sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get")}})
	err := testAPIAccessCheck(manifest, &fakeExchanger{token: "not-a-jwt"}).Check(context.Background())
	assert.ErrorContains(t, err, "reading the exchanged access token")
}

func TestRunCAPReadiness(t *testing.T) {
	for _, mode := range []string{"server", "subprocess"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv(env.ServerAddress, "")
			if mode == "server" {
				t.Setenv(env.ServerAddress, "127.0.0.1:0")
			}
			t.Setenv(env.InsecureSkipAuthentication, "true")
			t.Setenv(env.JWKS, "")
			t.Setenv(env.JWKSURL, "")
			for _, key := range []string{env.APIAccessCAPToken, env.APIAccessTokenExchangeURL, "API_ACCESS_CAP_TOKEN", "API_ACCESS_TOKEN_EXCHANGE_URL"} {
				t.Setenv(key, "")
			}
			previous := manage
			t.Cleanup(func() { manage = previous })
			readyCalls := 0
			manage = func(opts serve.Options) error {
				require.NotNil(t, opts.Ready)
				err := opts.Ready(t.Context())
				if mode == "server" {
					require.ErrorContains(t, err, "api-access (myapp.ext.grafana.app)")
					require.ErrorContains(t, err, env.APIAccessCAPToken)
					require.Zero(t, readyCalls, "a user readiness check cannot bypass the policy check")
				} else {
					require.NoError(t, err)
					require.Equal(t, 1, readyCalls)
				}
				return nil
			}
			manifest := manifestWith(&sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get")}})
			require.NoError(t, RunOpts{
				Manifest: sdkapi.PluginManifest{ID: "test", Server: true, APIs: []sdkapi.GroupDefinition{manifest}},
				Ready:    func(context.Context) error { readyCalls++; return nil },
			}.Run())
		})
	}
}

func TestCAPReadinessExchange(t *testing.T) {
	token := signAccessToken(t, []string{"folder.grafana.app/folders:get"}, nil)
	var calls atomic.Int32
	exchange := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "Bearer test-cap", r.Header.Get("Authorization"))
		var request authn.TokenExchangeRequest
		if err := json.UnmarshalRead(r.Body, &request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		assert.Equal(t, "*", request.Namespace)
		assert.Empty(t, request.SubjectToken)
		assert.ElementsMatch(t, []string{"myapp.ext.grafana.app", "grafana", "folder.grafana.app"}, request.Audiences)
		_, _ = fmt.Fprintf(w, `{"data":{"token":%q}}`, token)
	}))
	defer exchange.Close()
	t.Setenv(env.APIAccessCAPToken, "test-cap")
	t.Setenv(env.APIAccessTokenExchangeURL, exchange.URL)
	m := manifestWith(&sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get", "list")}})
	extra := errors.New("warming up")
	check := serverReadiness([]sdkapi.GroupDefinition{m}, func(context.Context) error { return extra })
	require.ErrorIs(t, check(t.Context()), extra)
	require.ErrorIs(t, check(t.Context()), extra)
	require.EqualValues(t, 1, calls.Load(), "successful token exchanges are cached")
	// Every manifest is checked, including ones after a successful policy.
	other := manifestWith(&sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("create")}})
	check = serverReadiness([]sdkapi.GroupDefinition{m, other}, nil)
	require.ErrorContains(t, check(t.Context()), "folders:create")
	require.Nil(t, serverReadiness([]sdkapi.GroupDefinition{manifestWith(nil)}, nil))
}

func TestAPIAccessCheckExpiredToken(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(authn.TokenTypeAccess)))
	require.NoError(t, err)
	token, err := jwt.Signed(signer).Claims(jwt.Claims{Subject: "access-policy:test", Expiry: jwt.NewNumericDate(time.Now().Add(-time.Hour))}).Claims(authn.AccessTokenClaims{Permissions: []string{"folder.grafana.app:*"}}).Serialize()
	require.NoError(t, err)
	manifest := manifestWith(&sdkapi.Permissions{AccessKinds: []sdkapi.KindPermission{folders("get")}})
	require.ErrorContains(t, testAPIAccessCheck(manifest, &fakeExchanger{token: token}).Check(t.Context()), "reading the exchanged access token")
	require.ErrorContains(t, testAPIAccessCheck(manifest, &fakeExchanger{}).Check(t.Context()), "no access token")
}
