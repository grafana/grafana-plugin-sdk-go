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

	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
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
// plugin SDK builds it, with the caller if there is one.
func requestContext(caller *callerInfo, requestNamespace string) context.Context {
	ctx := context.Background()
	if caller != nil {
		ctx = types.WithAuthInfo(ctx, *caller)
	}
	ctx = withNamespace(ctx, requestNamespace)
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
			token, err := (&tokenExchanger{client: fake}).token(requestContext(tt.caller, tt.requestNamespace), tt.audiences...)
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
	ctx := requestContext(&callerInfo{accessToken: "secret-access-token", namespace: "stacks-1"}, "stacks-1")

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
		{name: "both", env: map[string]string{env.APIAccessCAPToken: "cap", env.APIAccessTokenExchangeURL: "http://auth.example/v1/sign-access-token"}, noErr: true},               //nolint:gosec // test values, not credentials
		{name: "the older names", env: map[string]string{"API_ACCESS_CAP_TOKEN": "cap", "API_ACCESS_TOKEN_EXCHANGE_URL": "http://auth.example/v1/sign-access-token"}, noErr: true}, //nolint:gosec // test values, not credentials
		{name: "only the token", env: map[string]string{env.APIAccessCAPToken: "cap"}, wantErr: env.APIAccessTokenExchangeURL},
		{name: "only the URL", env: map[string]string{env.APIAccessTokenExchangeURL: "http://auth.example"}, wantErr: env.APIAccessCAPToken}, //nolint:gosec // test values, not credentials
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range []string{env.APIAccessCAPToken, env.APIAccessTokenExchangeURL, "API_ACCESS_CAP_TOKEN", "API_ACCESS_TOKEN_EXCHANGE_URL"} {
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
	t.Setenv(env.JWKS, testJWKS(t, jose.JSONWebKey{Key: &key.PublicKey, KeyID: "test", Algorithm: string(jose.ES256), Use: "sig"}))
	t.Setenv(env.JWKSURL, "")

	newAuthenticator := func(t *testing.T) (*RequestAuthenticator, *fakeExchanger) {
		t.Helper()
		fake := &fakeExchanger{}
		settings, err := Settings{}.Resolve("example-app")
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

			exchanger := &tokenExchanger{client: fake}
			exchanged, err := exchanger.token(ctx, "grafana")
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

		exchanger := &tokenExchanger{client: fake}
		_, err = exchanger.token(ctx, "grafana")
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
			exchanger := &tokenExchanger{client: fake}
			_, err = exchanger.token(ctx, "grafana")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.wantNamespace, fake.requests[0].Namespace)
		})
	}
}
