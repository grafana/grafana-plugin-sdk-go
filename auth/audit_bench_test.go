package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/grafana/authlib/authn"
	"google.golang.org/grpc/metadata"
	"testing"
	"time"
)

func BenchmarkAuditAuth(b *testing.B) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		b.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(authn.TokenTypeAccess)).WithHeader("kid", "audit"))
	if err != nil {
		b.Fatal(err)
	}
	token, err := jwt.Signed(signer).Claims(jwt.Claims{Subject: "access-policy:test", Audience: jwt.Audience{"test-app"}, Expiry: jwt.NewNumericDate(time.Now().Add(time.Hour))}).Claims(authn.AccessTokenClaims{Namespace: "stacks-1"}).Serialize()
	if err != nil {
		b.Fatal(err)
	}
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(AccessTokenMetadataKey, token))
	verifier := authn.NewAccessTokenVerifier(authn.VerifierConfig{AllowedAudiences: []string{"test-app"}}, staticKeys{"audit": &jose.JSONWebKey{Key: &key.PublicKey, KeyID: "audit", Algorithm: string(jose.ES256), Use: "sig"}})
	for _, tc := range []struct {
		name string
		s    Settings
	}{{"signed", Settings{Authenticator: accessTokenAuthenticator{verifier: verifier}}}, {"parse-only", Settings{InsecureSkipAuthentication: true}}} {
		b.Run(tc.name, func(b *testing.B) {
			a := NewRequestAuthenticator(tc.s)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := a.AuthenticateMetadata(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
