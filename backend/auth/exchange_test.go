package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
)

// fakeExchanger records the requests it gets.
type fakeExchanger struct {
	requests []authn.TokenExchangeRequest
	resp     *authn.TokenExchangeResponse
	err      error
}

func (f *fakeExchanger) Exchange(_ context.Context, r authn.TokenExchangeRequest) (*authn.TokenExchangeResponse, error) {
	f.requests = append(f.requests, r)
	if f.err != nil {
		return nil, f.err
	}
	if f.resp != nil {
		return f.resp, nil
	}
	return &authn.TokenExchangeResponse{Token: "exchanged"}, nil
}

// callerInfo is an AuthInfo with the tokens and namespace a test chooses.
type callerInfo struct {
	types.AuthInfo
	accessToken, idToken, namespace string
}

func (c callerInfo) GetAccessToken() string { return c.accessToken }
func (c callerInfo) GetIDToken() string     { return c.idToken }
func (c callerInfo) GetNamespace() string   { return c.namespace }

// requestContext is the context of a request for requestNamespace, as the
// plugin SDK builds it, with the exchanger and the caller if there is one.
func requestContext(e *tokenExchanger, caller *callerInfo, requestNamespace string) context.Context {
	ctx := context.Background()
	if caller != nil {
		ctx = types.WithAuthInfo(ctx, *caller)
	}
	ctx = withNamespace(ctx, requestNamespace)
	if e != nil {
		ctx = withExchanger(ctx, e)
	}
	return ctx
}

func TestExchangerToken(t *testing.T) {
	access := callerInfo{accessToken: "access", idToken: "id", namespace: "stacks-1"}
	for _, tt := range []struct {
		name             string
		caller           *callerInfo
		requestNamespace string
		audiences        []string
		want             authn.TokenExchangeRequest
		wantErr          error
		wantErrText      string
	}{
		{
			name:             "exchanges the caller's access token in the request's namespace",
			caller:           &access,
			requestNamespace: "stacks-1",
			audiences:        []string{"grafana", "k6-cloud.grafana.app"},
			want:             authn.TokenExchangeRequest{Namespace: "stacks-1", Audiences: []string{"grafana", "k6-cloud.grafana.app"}, SubjectToken: "access"},
		},
		{
			name:             "falls back to the ID token",
			caller:           &callerInfo{idToken: "id", namespace: "stacks-1"},
			requestNamespace: "stacks-1",
			audiences:        []string{"grafana"},
			want:             authn.TokenExchangeRequest{Namespace: "stacks-1", Audiences: []string{"grafana"}, SubjectToken: "id"},
		},
		{
			name:             "a caller for every namespace gets the request's",
			caller:           &callerInfo{accessToken: "access", namespace: "*"},
			requestNamespace: "stacks-2",
			audiences:        []string{"grafana"},
			want:             authn.TokenExchangeRequest{Namespace: "stacks-2", Audiences: []string{"grafana"}, SubjectToken: "access"},
		},
		{
			name:      "a context the SDK didn't build uses the caller's concrete namespace",
			caller:    &access,
			audiences: []string{"grafana"},
			want:      authn.TokenExchangeRequest{Namespace: "stacks-1", Audiences: []string{"grafana"}, SubjectToken: "access"},
		},
		{
			name:      "a caller for every namespace and no request namespace has none",
			caller:    &callerInfo{accessToken: "access", namespace: "*"},
			audiences: []string{"grafana"},
			wantErr:   ErrNamespace,
		},
		{
			name:      "a caller with no namespace and no request namespace has none",
			caller:    &callerInfo{accessToken: "access"},
			audiences: []string{"grafana"},
			wantErr:   ErrNamespace,
		},
		{
			name:             "a namespace the caller's token doesn't cover",
			caller:           &access,
			requestNamespace: "stacks-2",
			audiences:        []string{"grafana"},
			wantErr:          ErrNamespace,
		},
		{
			name:             "a caller with no namespace doesn't cover the request's",
			caller:           &callerInfo{accessToken: "access"},
			requestNamespace: "stacks-1",
			audiences:        []string{"grafana"},
			wantErr:          ErrNamespace,
		},
		{
			name:             "a caller with no token is never replaced by the plugin",
			caller:           &callerInfo{namespace: "stacks-1"},
			requestNamespace: "stacks-1",
			audiences:        []string{"grafana"},
			wantErr:          ErrNoCaller,
		},
		{
			name:             "no caller",
			requestNamespace: "stacks-1",
			audiences:        []string{"grafana"},
			wantErr:          ErrNoCaller,
		},
		{
			name:             "no audience",
			caller:           &access,
			requestNamespace: "stacks-1",
			wantErrText:      "at least one audience",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeExchanger{}
			token, err := (&tokenExchanger{client: fake}).token(requestContext(nil, tt.caller, tt.requestNamespace), tt.audiences...)
			if tt.wantErr != nil || tt.wantErrText != "" {
				require.Error(t, err)
				if tt.wantErr != nil {
					require.ErrorIs(t, err, tt.wantErr)
				} else {
					require.ErrorContains(t, err, tt.wantErrText)
				}
				require.Empty(t, token)
				require.Empty(t, fake.requests, "nothing is exchanged")
				return
			}
			require.NoError(t, err)
			require.Equal(t, "exchanged", token)
			require.Len(t, fake.requests, 1)
			require.Equal(t, tt.want, fake.requests[0])
		})
	}
}

func TestExchangerErrors(t *testing.T) {
	ctx := requestContext(nil, &callerInfo{accessToken: "secret-access-token", namespace: "stacks-1"}, "stacks-1")

	t.Run("the exchange fails", func(t *testing.T) {
		cause := errors.New("auth api is down")
		_, err := (&tokenExchanger{client: &fakeExchanger{err: cause}}).token(ctx, "grafana")
		require.ErrorIs(t, err, cause)
		require.NotContains(t, err.Error(), "secret-access-token")
	})
	t.Run("the exchange returns no token", func(t *testing.T) {
		_, err := (&tokenExchanger{client: &fakeExchanger{resp: &authn.TokenExchangeResponse{}}}).token(ctx, "grafana")
		require.ErrorContains(t, err, "no token")
	})
}

func TestNewExchangerFromEnv(t *testing.T) {
	for _, tt := range []struct {
		name    string
		env     map[string]string
		wantErr string
		noErr   bool
		isNone  bool
	}{
		{name: "neither", isNone: true},
		{name: "both", env: map[string]string{EnvVarAPIAccessCAPToken: "cap", EnvVarAPIAccessTokenExchangeURL: "http://auth.example/v1/sign-access-token"}, noErr: true},           //nolint:gosec // test values, not credentials
		{name: "the older names", env: map[string]string{"API_ACCESS_CAP_TOKEN": "cap", "API_ACCESS_TOKEN_EXCHANGE_URL": "http://auth.example/v1/sign-access-token"}, noErr: true}, //nolint:gosec // test values, not credentials
		{name: "only the token", env: map[string]string{EnvVarAPIAccessCAPToken: "cap"}, wantErr: EnvVarAPIAccessTokenExchangeURL},
		{name: "only the URL", env: map[string]string{EnvVarAPIAccessTokenExchangeURL: "http://auth.example"}, wantErr: EnvVarAPIAccessCAPToken}, //nolint:gosec // test values, not credentials
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range []string{EnvVarAPIAccessCAPToken, EnvVarAPIAccessTokenExchangeURL, "API_ACCESS_CAP_TOKEN", "API_ACCESS_TOKEN_EXCHANGE_URL"} {
				t.Setenv(name, "")
			}
			for name, value := range tt.env {
				t.Setenv(name, value)
			}
			e, err := newExchangerFromEnv()
			switch {
			case tt.noErr:
				require.NoError(t, err)
				require.NotNil(t, e)
			case tt.isNone:
				require.ErrorIs(t, err, ErrNoCredentials)
			default:
				require.Error(t, err)
				require.NotErrorIs(t, err, ErrNoCredentials)
				require.ErrorContains(t, err, tt.wantErr)
				require.NotContains(t, err.Error(), "cap")
			}
		})
	}
}

func TestTokenFor(t *testing.T) {
	caller := &callerInfo{accessToken: "access", namespace: "stacks-1"}

	_, err := TokenFor(requestContext(nil, caller, "stacks-1"), "grafana")
	require.ErrorIs(t, err, ErrNoCredentials, "no exchanger in the context")

	fake := &fakeExchanger{}
	ctx := requestContext(&tokenExchanger{client: fake}, caller, "stacks-1")
	token, err := TokenFor(ctx, "grafana")
	require.NoError(t, err)
	require.Equal(t, "exchanged", token)
	require.Equal(t, "access", fake.requests[0].SubjectToken)

	_, ok := exchangerFrom(context.Background())
	require.False(t, ok)
}

// signTestTokenIn is signTestToken for a namespace.
func signTestTokenIn(t *testing.T, key *ecdsa.PrivateKey, keyID, audience, namespace string) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: key, KeyID: keyID}}, (&jose.SignerOptions{}).WithType(jose.ContentType(authn.TokenTypeAccess)))
	require.NoError(t, err)
	token, err := jwt.Signed(signer).Claims(jwt.Claims{Subject: "access-policy:grafana", Audience: jwt.Audience{audience}, Expiry: jwt.NewNumericDate(time.Now().Add(time.Hour))}).
		Claims(authn.AccessTokenClaims{Namespace: namespace}).Serialize()
	require.NoError(t, err)
	return token
}

// TestRequestAuthenticatorGivesHandlersTheNamespace checks the whole chain with
// real signed tokens: the SDK verifies the token and works out the request's
// namespace once, so a handler gets a token without ever naming one.
func TestRequestAuthenticatorGivesHandlersTheNamespace(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	t.Setenv(EnvVarGrafanaJWKS, testJWKS(t, jose.JSONWebKey{Key: &key.PublicKey, KeyID: "test", Algorithm: string(jose.ES256), Use: "sig"}))
	t.Setenv(EnvVarGrafanaJWKSURL, "")

	newAuthenticator := func(t *testing.T) (*RequestAuthenticator, *fakeExchanger) {
		t.Helper()
		fake := &fakeExchanger{}
		settings, err := Settings{exchanger: &tokenExchanger{client: fake}}.Resolve("example-app")
		require.NoError(t, err)
		return NewRequestAuthenticator(settings), fake
	}

	for _, tt := range []struct {
		name             string
		tokenNamespace   string
		requestNamespace string
		wantNamespace    string
		wantErr          error
	}{
		{name: "the token and the request agree", tokenNamespace: "stacks-1", requestNamespace: "stacks-1", wantNamespace: "stacks-1"},
		{name: "a token for every namespace gets the request's", tokenNamespace: "*", requestNamespace: "stacks-2", wantNamespace: "stacks-2"},
		{name: "a request with no namespace gets the token's", tokenNamespace: "stacks-1", wantNamespace: "stacks-1"},
		{name: "a token for every namespace and no request namespace has none", tokenNamespace: "*", wantErr: ErrNamespace},
	} {
		t.Run("v2: "+tt.name, func(t *testing.T) {
			a, fake := newAuthenticator(t)
			token := signTestTokenIn(t, key, "test", "example-app", tt.tokenNamespace)

			ctx, err := a.AuthenticateHeader(context.Background(), tt.requestNamespace, "Bearer "+token)
			require.NoError(t, err)

			exchanged, err := TokenFor(ctx, "grafana")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				require.Empty(t, fake.requests)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "exchanged", exchanged)
			// The exchange gets the caller's own token, not a different one.
			require.Equal(t, authn.TokenExchangeRequest{Namespace: tt.wantNamespace, Audiences: []string{"grafana"}, SubjectToken: token}, fake.requests[0])
		})
	}

	t.Run("v2: a call without a token has the request's namespace and no caller", func(t *testing.T) {
		a, fake := newAuthenticator(t)
		ctx, err := a.AuthenticateHeader(context.Background(), "stacks-1", "")
		require.NoError(t, err)

		_, err = TokenFor(ctx, "grafana")
		require.ErrorIs(t, err, ErrNoCaller)
		namespace, err := requestNamespace(ctx, nil)
		require.NoError(t, err)
		require.Equal(t, "stacks-1", namespace)
		require.Empty(t, fake.requests)
	})

	t.Run("v2: a rejected token gets nothing", func(t *testing.T) {
		a, _ := newAuthenticator(t)
		_, err := a.AuthenticateHeader(context.Background(), "stacks-2", "Bearer "+signTestTokenIn(t, key, "test", "example-app", "stacks-1"))
		require.Error(t, err)
	})

	for _, tt := range []struct {
		name          string
		namespace     string
		wantNamespace string
		wantErr       error
	}{
		{name: "v3: a token for one tenant", namespace: "stacks-1", wantNamespace: "stacks-1"},
		{name: "v3: a token for every namespace has none", namespace: "*", wantErr: ErrNamespace},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, fake := newAuthenticator(t)
			token := signTestTokenIn(t, key, "test", "example-app", tt.namespace)
			in := metadata.NewIncomingContext(context.Background(), metadata.Pairs(AccessTokenMetadataKey, token))

			ctx, err := a.AuthenticateMetadata(in)
			require.NoError(t, err)
			_, err = TokenFor(ctx, "grafana")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.wantNamespace, fake.requests[0].Namespace)
		})
	}
}

func TestSettingsResolveBuildsTheExchanger(t *testing.T) {
	t.Setenv(EnvVarGrafanaJWKS, "")
	t.Setenv(EnvVarGrafanaJWKSURL, "")
	t.Setenv(EnvVarAPIAccessCAPToken, "cap")
	t.Setenv(EnvVarAPIAccessTokenExchangeURL, "http://auth.example/v1/sign-access-token")

	settings, err := Settings{}.Resolve("example-app")
	require.NoError(t, err)
	require.NotNil(t, settings.exchanger)

	custom := &tokenExchanger{client: &fakeExchanger{}}
	settings, err = Settings{exchanger: custom}.Resolve("example-app")
	require.NoError(t, err)
	require.Same(t, custom, settings.exchanger, "an exchanger from the plugin is kept")

	t.Setenv(EnvVarAPIAccessTokenExchangeURL, "")
	_, err = Settings{}.Resolve("example-app")
	require.ErrorContains(t, err, EnvVarAPIAccessTokenExchangeURL, "half-configured credentials fail")

	t.Setenv(EnvVarAPIAccessCAPToken, "")
	settings, err = Settings{}.Resolve("example-app")
	require.NoError(t, err)
	require.Nil(t, settings.exchanger, "no credentials is fine")
}

func TestCheck(t *testing.T) {
	exchanger := &tokenExchanger{client: &fakeExchanger{}}
	for name, tt := range map[string]struct {
		ctx     context.Context
		want    string
		wantErr error
	}{
		"the request's namespace":      {ctx: requestContext(exchanger, &callerInfo{namespace: "*"}, "stacks-1"), want: "stacks-1"},
		"the caller's, if concrete":    {ctx: requestContext(exchanger, &callerInfo{namespace: "stacks-2"}, ""), want: "stacks-2"},
		"no credentials":               {ctx: requestContext(nil, &callerInfo{namespace: "stacks-1"}, "stacks-1"), wantErr: ErrNoCredentials},
		"no caller":                    {ctx: requestContext(exchanger, nil, "stacks-1"), wantErr: ErrNoCaller},
		"no namespace for every one":   {ctx: requestContext(exchanger, &callerInfo{namespace: "*"}, ""), wantErr: ErrNamespace},
		"a namespace the caller can't": {ctx: requestContext(exchanger, &callerInfo{namespace: "stacks-1"}, "stacks-2"), wantErr: ErrNamespace},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Check(tt.ctx)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}
