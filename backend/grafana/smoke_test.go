package grafana

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/grafana/authlib/authn"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/backend/auth"
)

// TestRequestToGrafana runs the whole chain with real code and fake servers:
// a signed token arrives with a request, the SDK checks it, and a handler calls
// Grafana through the real token exchange client.
func TestRequestToGrafana(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	jwks, err := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: string(jose.ES256), Use: "sig"}}})
	require.NoError(t, err)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}}, (&jose.SignerOptions{}).WithType(jose.ContentType(authn.TokenTypeAccess)))
	require.NoError(t, err)
	incoming, err := jwt.Signed(signer).
		Claims(jwt.Claims{Subject: "user:u1", Audience: jwt.Audience{"example-app"}, Expiry: jwt.NewNumericDate(time.Now().Add(time.Hour))}).
		Claims(authn.AccessTokenClaims{Namespace: "stacks-1"}).Serialize()
	require.NoError(t, err)

	var exchange authn.TokenExchangeRequest
	var exchangeAuth string
	authAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchangeAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&exchange)
		_, _ = w.Write([]byte(`{"data":{"token":"issued-token"}}`))
	}))
	t.Cleanup(authAPI.Close)

	router := newServer(t, ok)

	t.Setenv(auth.EnvVarGrafanaJWKS, string(jwks))
	t.Setenv(auth.EnvVarGrafanaJWKSURL, "")
	t.Setenv(auth.EnvVarAPIAccessCAPToken, "cap-token")
	t.Setenv(auth.EnvVarAPIAccessTokenExchangeURL, authAPI.URL)

	// What backend.Manage does for each plugin protocol v2 call.
	settings, err := auth.Settings{}.Resolve("example-app")
	require.NoError(t, err)
	ctx, err := auth.NewRequestAuthenticator(settings).AuthenticateHeader(context.Background(), "stacks-1", "Bearer "+incoming)
	require.NoError(t, err)

	// What a handler does.
	client, err := ClientFor(ctx)
	require.NoError(t, err)
	var team struct{ Name string }
	_, err = get(ctx, client, "/apis/iam.grafana.app/v0alpha1/namespaces/{namespace}/teams/team-a", &team)
	require.NoError(t, err)
	require.Equal(t, "team-a", team.Name)

	require.Equal(t, "Bearer cap-token", exchangeAuth, "the exchange is authenticated with the CAP")
	require.Equal(t, incoming, exchange.SubjectToken, "and exchanges the caller's own token")
	require.Equal(t, "stacks-1", exchange.Namespace)
	require.Equal(t, []string{"grafana"}, exchange.Audiences)

	r := router.requests[0]
	require.Equal(t, "/apis/iam.grafana.app/v0alpha1/namespaces/stacks-1/teams/team-a", r.URL.Path)
	require.Equal(t, "Bearer issued-token", r.Header.Get("Authorization"))
	require.Equal(t, "issued-token", r.Header.Get(auth.AccessTokenHeader))
}
