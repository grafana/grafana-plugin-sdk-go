package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/grafana/authlib/authn"
	"github.com/stretchr/testify/require"
)

// jwksServer serves a JWKS that tests can change, and counts the fetches.
type jwksServer struct {
	*httptest.Server
	mu      sync.Mutex
	jwks    string
	status  int
	fetches atomic.Int32
}

func newJWKSServer(t *testing.T, jwks string) *jwksServer {
	t.Helper()
	s := &jwksServer{jwks: jwks, status: http.StatusOK}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.fetches.Add(1)
		s.mu.Lock()
		defer s.mu.Unlock()
		w.WriteHeader(s.status)
		_, _ = w.Write([]byte(s.jwks))
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *jwksServer) set(status int, jwks string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status, s.jwks = status, jwks
}

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time          { return c.now }
func (c *fakeClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

func testPublicKey(t *testing.T, keyID string) jose.JSONWebKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	return jose.JSONWebKey{Key: &key.PublicKey, KeyID: keyID, Algorithm: string(jose.ES256), Use: "sig"}
}

func TestRemoteKeysRefresh(t *testing.T) {
	a, b := testPublicKey(t, "a"), testPublicKey(t, "b")
	server := newJWKSServer(t, testJWKS(t, a))
	clock := &fakeClock{now: time.Unix(1_000_000, 0)}
	keys := newRemoteKeys(server.URL)
	keys.now = clock.Now
	ctx := context.Background()

	got, err := keys.Get(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, "a", got.KeyID)
	require.EqualValues(t, 1, server.fetches.Load())

	// The server replaces a with b.
	server.set(http.StatusOK, testJWKS(t, b))

	// Within a minute, the fetched keys answer: a still works, b is unknown.
	clock.Advance(30 * time.Second)
	_, err = keys.Get(ctx, "a")
	require.NoError(t, err)
	_, err = keys.Get(ctx, "b")
	require.ErrorIs(t, err, authn.ErrInvalidSigningKey)
	require.EqualValues(t, 1, server.fetches.Load(), "an unknown key ID fetches at most once a minute")

	// After a minute, an unknown key ID fetches the keys again, which drops a.
	clock.Advance(time.Minute)
	got, err = keys.Get(ctx, "b")
	require.NoError(t, err)
	require.Equal(t, "b", got.KeyID)
	_, err = keys.Get(ctx, "a")
	require.ErrorIs(t, err, authn.ErrInvalidSigningKey)
	require.EqualValues(t, 2, server.fetches.Load())

	// A known key is fetched again after 5 minutes, so a removed key stops working.
	server.set(http.StatusOK, testJWKS(t, a))
	clock.Advance(4 * time.Minute)
	_, err = keys.Get(ctx, "b")
	require.NoError(t, err)
	require.EqualValues(t, 2, server.fetches.Load())
	clock.Advance(time.Minute)
	_, err = keys.Get(ctx, "b")
	require.ErrorIs(t, err, authn.ErrInvalidSigningKey)
	require.EqualValues(t, 3, server.fetches.Load())
}

func TestRemoteKeysFetchFailure(t *testing.T) {
	a := testPublicKey(t, "a")
	server := newJWKSServer(t, testJWKS(t, a))
	clock := &fakeClock{now: time.Unix(1_000_000, 0)}
	keys := newRemoteKeys(server.URL)
	keys.now = clock.Now
	ctx := context.Background()

	_, err := keys.Get(ctx, "a")
	require.NoError(t, err)

	// While fetches fail, the last keys are still used.
	server.set(http.StatusInternalServerError, "")
	clock.Advance(jwksRefreshInterval)
	got, err := keys.Get(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, "a", got.KeyID)
	require.EqualValues(t, 2, server.fetches.Load())

	// Requests right after a failed fetch do not fetch again. A key ID that
	// is not in the last keys cannot be checked.
	_, err = keys.Get(ctx, "a")
	require.NoError(t, err)
	_, err = keys.Get(ctx, "unknown")
	require.ErrorIs(t, err, authn.ErrFetchingSigningKey)
	require.False(t, authn.IsUnauthenticatedErr(err), "a failed fetch is not an invalid token")
	require.EqualValues(t, 2, server.fetches.Load())

	// After the retry interval, each request fetches again.
	clock.Advance(jwksRetryInterval)
	_, err = keys.Get(ctx, "a")
	require.NoError(t, err)
	require.EqualValues(t, 3, server.fetches.Load())

	// Once the keys are an hour old, they are not used.
	clock.Advance(jwksMaxStale - jwksRefreshInterval)
	_, err = keys.Get(ctx, "a")
	require.ErrorIs(t, err, authn.ErrFetchingSigningKey)
	require.False(t, authn.IsUnauthenticatedErr(err), "a failed fetch is not an invalid token")
	require.EqualValues(t, 4, server.fetches.Load())

	// The first successful fetch replaces them.
	server.set(http.StatusOK, testJWKS(t, testPublicKey(t, "b")))
	clock.Advance(jwksRetryInterval)
	_, err = keys.Get(ctx, "b")
	require.NoError(t, err)
	_, err = keys.Get(ctx, "a")
	require.ErrorIs(t, err, authn.ErrInvalidSigningKey)
	require.EqualValues(t, 5, server.fetches.Load())
}

func TestRemoteKeysFirstFetchFails(t *testing.T) {
	server := newJWKSServer(t, "")
	server.set(http.StatusServiceUnavailable, "")
	_, err := newRemoteKeys(server.URL).Get(context.Background(), "a")
	require.ErrorIs(t, err, authn.ErrFetchingSigningKey)
	require.False(t, authn.IsUnauthenticatedErr(err))
}

func TestRemoteKeysRedirects(t *testing.T) {
	a := testPublicKey(t, "a")
	keysServer := newJWKSServer(t, testJWKS(t, a))

	mux := http.NewServeMux()
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(testJWKS(t, a)))
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/jwks", http.StatusFound)
	})
	mux.HandleFunc("/elsewhere", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, keysServer.URL, http.StatusFound)
	})
	origin := httptest.NewServer(mux)
	t.Cleanup(origin.Close)

	_, err := newRemoteKeys(origin.URL+"/moved").Get(context.Background(), "a")
	require.NoError(t, err, "a redirect within the origin is followed")

	_, err = newRemoteKeys(origin.URL+"/elsewhere").Get(context.Background(), "a")
	require.ErrorIs(t, err, authn.ErrFetchingSigningKey)
	require.Zero(t, keysServer.fetches.Load(), "a redirect to another origin is not followed")
}

func TestRemoteKeysSkipsUnusableKeys(t *testing.T) {
	good := testPublicKey(t, "good")
	encryption := testPublicKey(t, "enc")
	encryption.Use = "enc"
	duplicate := testPublicKey(t, "dup")
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	server := newJWKSServer(t, testJWKS(t, good, encryption, duplicate, testPublicKey(t, "dup"),
		jose.JSONWebKey{Key: private, KeyID: "private", Algorithm: string(jose.ES256)}))
	keys := newRemoteKeys(server.URL)

	_, err = keys.Get(context.Background(), "good")
	require.NoError(t, err)
	for _, keyID := range []string{"enc", "dup", "private"} {
		_, err := keys.Get(context.Background(), keyID)
		require.ErrorIs(t, err, authn.ErrInvalidSigningKey, keyID)
	}
	require.EqualValues(t, 1, server.fetches.Load())
}
