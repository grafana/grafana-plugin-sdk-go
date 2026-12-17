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
	gate    chan struct{} // when set, each response waits for it to close
	fetches atomic.Int32
}

func newJWKSServer(t *testing.T, jwks string) *jwksServer {
	t.Helper()
	s := &jwksServer{jwks: jwks, status: http.StatusOK}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.fetches.Add(1)
		s.mu.Lock()
		gate := s.gate
		s.mu.Unlock()
		if gate != nil {
			<-gate
		}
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

// hold makes responses wait until gate is closed; nil stops holding them.
func (s *jwksServer) hold(gate chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gate = gate
}

// fakeClock is safe to use from the fetches Get starts in the background.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newTestRemoteKeys(t *testing.T, jwks string) (*remoteKeys, *jwksServer, *fakeClock) {
	t.Helper()
	server := newJWKSServer(t, jwks)
	clock := &fakeClock{now: time.Unix(1_000_000, 0)}
	keys := newRemoteKeys(server.URL)
	keys.now = clock.Now
	return keys, server, clock
}

// waitForRefresh waits until a fetch that Get started in the background has
// stored its result.
func waitForRefresh(t *testing.T, keys *remoteKeys, clock *fakeClock) {
	t.Helper()
	require.Eventually(t, func() bool {
		keys.mu.Lock()
		defer keys.mu.Unlock()
		now := clock.Now()
		return keys.fetched.Equal(now) || keys.failed.Equal(now)
	}, 5*time.Second, time.Millisecond)
}

func testPublicKey(t *testing.T, keyID string) jose.JSONWebKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	return jose.JSONWebKey{Key: &key.PublicKey, KeyID: keyID, Algorithm: string(jose.ES256), Use: "sig"}
}

func TestRemoteKeysRefresh(t *testing.T) {
	a, b := testPublicKey(t, "a"), testPublicKey(t, "b")
	keys, server, clock := newTestRemoteKeys(t, testJWKS(t, a))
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

	// The server replaces b with a. Until the keys are 5 minutes old,
	// requests do not fetch.
	server.set(http.StatusOK, testJWKS(t, a))
	clock.Advance(4 * time.Minute)
	_, err = keys.Get(ctx, "b")
	require.NoError(t, err)
	require.EqualValues(t, 2, server.fetches.Load())

	// From 5 minutes, a request gets its key and fetches in the background,
	// which drops b.
	clock.Advance(time.Minute)
	_, err = keys.Get(ctx, "b")
	require.NoError(t, err)
	waitForRefresh(t, keys, clock)
	require.EqualValues(t, 3, server.fetches.Load())
	_, err = keys.Get(ctx, "b")
	require.ErrorIs(t, err, authn.ErrInvalidSigningKey)
	_, err = keys.Get(ctx, "a")
	require.NoError(t, err)

	// Without requests, nothing fetches. Once the keys are 10 minutes old,
	// the next request waits for a fetch.
	server.set(http.StatusOK, testJWKS(t, b))
	clock.Advance(jwksMaxAge)
	require.EqualValues(t, 3, server.fetches.Load())
	_, err = keys.Get(ctx, "a")
	require.ErrorIs(t, err, authn.ErrInvalidSigningKey)
	require.EqualValues(t, 4, server.fetches.Load())
	_, err = keys.Get(ctx, "b")
	require.NoError(t, err)
}

func TestRemoteKeysBackgroundRefresh(t *testing.T) {
	a := testPublicKey(t, "a")
	keys, server, clock := newTestRemoteKeys(t, testJWKS(t, a))
	ctx := context.Background()

	_, err := keys.Get(ctx, "a")
	require.NoError(t, err)

	// Requests do not wait for the fetch in the background, and share one.
	gate := make(chan struct{})
	server.hold(gate)
	clock.Advance(jwksRefreshInterval)
	for range 3 {
		_, err = keys.Get(ctx, "a")
		require.NoError(t, err)
	}
	require.Eventually(t, func() bool { return server.fetches.Load() == 2 }, 5*time.Second, time.Millisecond)
	server.hold(nil)
	close(gate)
	waitForRefresh(t, keys, clock)
	require.EqualValues(t, 2, server.fetches.Load())

	// A failed fetch in the background leaves the keys in use, and requests
	// right after it do not fetch again.
	server.set(http.StatusInternalServerError, "")
	clock.Advance(jwksRefreshInterval)
	_, err = keys.Get(ctx, "a")
	require.NoError(t, err)
	waitForRefresh(t, keys, clock)
	require.EqualValues(t, 3, server.fetches.Load())
	_, err = keys.Get(ctx, "a")
	require.NoError(t, err)
	require.EqualValues(t, 3, server.fetches.Load())
}

func TestRemoteKeysFetchFailure(t *testing.T) {
	a := testPublicKey(t, "a")
	keys, server, clock := newTestRemoteKeys(t, testJWKS(t, a))
	ctx := context.Background()

	_, err := keys.Get(ctx, "a")
	require.NoError(t, err)
	server.set(http.StatusInternalServerError, "")

	// While fetches fail, keys less than 10 minutes old are still used.
	clock.Advance(jwksRefreshInterval)
	_, err = keys.Get(ctx, "a")
	require.NoError(t, err)
	waitForRefresh(t, keys, clock)
	clock.Advance(jwksMaxAge - jwksRefreshInterval - time.Second)
	_, err = keys.Get(ctx, "a")
	require.NoError(t, err)
	waitForRefresh(t, keys, clock)
	require.EqualValues(t, 3, server.fetches.Load())

	// A key ID that is not in them cannot be checked.
	_, err = keys.Get(ctx, "unknown")
	require.ErrorIs(t, err, authn.ErrFetchingSigningKey)
	require.False(t, authn.IsUnauthenticatedErr(err), "a failed fetch is not an invalid token")
	require.EqualValues(t, 3, server.fetches.Load())

	// Past 10 minutes they are not used: the request waits for a fetch, which fails.
	clock.Advance(jwksRetryInterval)
	_, err = keys.Get(ctx, "a")
	require.ErrorIs(t, err, authn.ErrFetchingSigningKey)
	require.False(t, authn.IsUnauthenticatedErr(err), "a failed fetch is not an invalid token")
	require.EqualValues(t, 4, server.fetches.Load())

	// Requests right after a failed fetch do not fetch again.
	_, err = keys.Get(ctx, "a")
	require.ErrorIs(t, err, authn.ErrFetchingSigningKey)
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
