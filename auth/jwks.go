package auth

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/grafana/authlib/authn"
	"golang.org/x/sync/singleflight"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
)

const (
	// jwksRefreshInterval is how long fetched keys are used before they are
	// fetched again. A key removed from the set stops working by then.
	jwksRefreshInterval = 5 * time.Minute
	// jwksMaxStale is how long fetched keys are still used while fetches
	// fail, so that a short outage of the server that serves them does not
	// reject every request.
	jwksMaxStale = time.Hour
	// jwksUnknownKeyInterval is how often a token with a key ID the plugin
	// does not have can fetch the keys again, to find a newly added key.
	jwksUnknownKeyInterval = time.Minute
	// jwksRetryInterval is how long requests wait after a failed fetch before
	// they fetch again.
	jwksRetryInterval = 5 * time.Second
	jwksFetchTimeout  = 10 * time.Second
	jwksMaxRedirects  = 10
	jwksMaxSize       = 1 << 20
)

// remoteKeys is a KeyRetriever for a JWKS served at a URL. Fetched keys are
// used for jwksRefreshInterval, then fetched again. A successful fetch
// replaces them all. While fetches fail, they are used until they are
// jwksMaxStale old, and then no token is accepted until a fetch succeeds.
type remoteKeys struct {
	url    string
	client *http.Client
	now    func() time.Time
	group  singleflight.Group

	mu      sync.Mutex
	keys    map[string]*jose.JSONWebKey
	fetched time.Time // zero before the first successful fetch
	failed  time.Time // last failed fetch, zero after a successful one
}

func newRemoteKeys(url string) *remoteKeys {
	return &remoteKeys{url: url, client: newJWKSClient(), now: time.Now}
}

// newJWKSClient returns a client that follows redirects only within the
// origin (scheme, host and port) of the first request.
func newJWKSClient() *http.Client {
	return &http.Client{
		Timeout: jwksFetchTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= jwksMaxRedirects {
				return fmt.Errorf("stopped after %d redirects", jwksMaxRedirects)
			}
			from := via[0].URL
			if req.URL.Scheme != from.Scheme || req.URL.Host != from.Host {
				return fmt.Errorf("redirect from %s://%s to %s://%s: signing keys must be served from the origin of %s",
					from.Scheme, from.Host, req.URL.Scheme, req.URL.Host, env.JWKSURL)
			}
			return nil
		},
	}
}

func (k *remoteKeys) Get(ctx context.Context, keyID string) (*jose.JSONWebKey, error) {
	key, fetch, err := k.lookup(keyID)
	if !fetch {
		return key, err
	}
	// One fetch serves every request waiting for it, so it does not end
	// when the request that started it is canceled.
	_, fetchErr, _ := k.group.Do("fetch", func() (any, error) {
		return nil, k.refresh(context.WithoutCancel(ctx))
	})
	// After the fetch, lookup answers from the new keys or, if it failed,
	// from the old ones while they are not too old.
	key, fetch, err = k.lookup(keyID)
	if fetch {
		if fetchErr != nil {
			return nil, fetchErr
		}
		return nil, authn.ErrInvalidSigningKey
	}
	return key, err
}

// lookup returns the key for keyID, or whether the keys must be fetched
// before it is known. When they need not be, err is the result for keyID.
func (k *remoteKeys) lookup(keyID string) (key *jose.JSONWebKey, fetch bool, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	have := !k.fetched.IsZero()
	age := now.Sub(k.fetched)
	key, found := k.keys[keyID]
	fresh := have && age < jwksRefreshInterval
	if fresh && found {
		return key, false, nil
	}
	if fresh && age < jwksUnknownKeyInterval {
		return nil, false, authn.ErrInvalidSigningKey
	}
	if !k.failed.IsZero() && now.Sub(k.failed) < jwksRetryInterval {
		// The last fetch failed: use the keys while they are not too old.
		if found && have && age < jwksMaxStale {
			return key, false, nil
		}
		return nil, false, fmt.Errorf("%w: the last fetch failed", authn.ErrFetchingSigningKey)
	}
	return nil, true, nil
}

func (k *remoteKeys) refresh(ctx context.Context) error {
	keys, err := k.fetchKeys(ctx)
	k.mu.Lock()
	defer k.mu.Unlock()
	if err != nil {
		k.failed = k.now()
		return err
	}
	k.keys, k.fetched, k.failed = keys, k.now(), time.Time{}
	return nil
}

func (k *remoteKeys) fetchKeys(ctx context.Context) (map[string]*jose.JSONWebKey, error) {
	ctx, cancel := context.WithTimeout(ctx, jwksFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.url, nil)
	if err != nil {
		return nil, fetchError(err)
	}
	resp, err := k.client.Do(req)
	if err != nil {
		return nil, fetchError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", authn.ErrFetchingSigningKey, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, jwksMaxSize+1))
	if err != nil {
		return nil, fetchError(err)
	}
	if len(body) > jwksMaxSize {
		return nil, fmt.Errorf("%w: the JWKS is larger than %d bytes", authn.ErrFetchingSigningKey, jwksMaxSize)
	}
	var set jose.JSONWebKeySet
	if err := json.Unmarshal(body, &set, jsonv1.DefaultOptionsV1()); err != nil {
		return nil, fetchError(fmt.Errorf("decode JWKS: %w", err))
	}
	// Keys that could not sign a token are skipped, as are key IDs used by
	// more than one key, rather than failing the whole set.
	keys := make(map[string]*jose.JSONWebKey, len(set.Keys))
	duplicates := map[string]bool{}
	for i := range set.Keys {
		key := &set.Keys[i]
		if checkSigningKey(key) != nil {
			continue
		}
		if _, ok := keys[key.KeyID]; ok {
			duplicates[key.KeyID] = true
		}
		keys[key.KeyID] = key
	}
	for keyID := range duplicates {
		delete(keys, keyID)
	}
	return keys, nil
}

// checkSigningKey reports why key cannot verify access tokens, if it cannot.
func checkSigningKey(key *jose.JSONWebKey) error {
	switch {
	case key.KeyID == "":
		return errors.New("has no key ID")
	case !key.IsPublic():
		// Anyone who can read a private key could sign tokens with it.
		return errors.New("is not a public key")
	case !key.Valid():
		return errors.New("is invalid")
	case key.Use != "" && key.Use != "sig":
		return errors.New("is not a signing key")
	}
	return nil
}

// fetchError reports a failed fetch. It keeps only err's text: a fetch that
// timed out must not read as the deadline of the request that started it.
func fetchError(err error) error {
	return fmt.Errorf("%w: %s", authn.ErrFetchingSigningKey, err.Error())
}
