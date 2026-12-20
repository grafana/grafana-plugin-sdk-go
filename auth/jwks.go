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

	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
)

const (
	// jwksRefreshInterval is the age at which a request that finds its key
	// starts a fetch in the background. The request does not wait for it.
	// Nothing fetches without a request.
	jwksRefreshInterval = 5 * time.Minute
	// jwksMaxAge is the age at which fetched keys are no longer used, even
	// while fetches fail. A key removed from the set stops working by then.
	// The next request waits for a fetch.
	jwksMaxAge = 10 * time.Minute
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

// remoteKeys is a KeyRetriever for a JWKS served at a URL. Once fetched keys
// are jwksRefreshInterval old, a request fetches them again in the background.
// A successful fetch replaces them all. Keys jwksMaxAge old are not used: the
// next request waits for a fetch, and fails if it fails.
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
	m := signingKeyMetrics()
	key, next, err := k.lookup(keyID)
	switch next {
	case useKey:
		if err != nil {
			m.rejected.Inc()
		} else {
			m.hit.Inc()
		}
		return key, err
	case refreshInBackground:
		m.background.Inc()
		// The request does not wait. DoChan joins a fetch already running.
		k.group.DoChan("fetch", func() (any, error) {
			return nil, k.refresh(context.WithoutCancel(ctx))
		})
		return key, err
	}
	// One fetch serves every request waiting for it, so it does not end
	// when the request that started it is canceled.
	m.wait.Inc()
	_, fetchErr, _ := k.group.Do("fetch", func() (any, error) {
		return nil, k.refresh(context.WithoutCancel(ctx))
	})
	// After the fetch, lookup answers from the new keys, or fails if the
	// fetch failed.
	key, next, err = k.lookup(keyID)
	if next == fetchFirst {
		if fetchErr != nil {
			return nil, fetchErr
		}
		return nil, authn.ErrInvalidSigningKey
	}
	return key, err
}

// What Get does after lookup.
const (
	useKey              = iota // return lookup's result
	refreshInBackground        // return lookup's result and fetch in the background
	fetchFirst                 // fetch, then look up again
)

// lookup returns the result for keyID, and what Get does next.
func (k *remoteKeys) lookup(keyID string) (key *jose.JSONWebKey, next int, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	age := now.Sub(k.fetched)
	usable := !k.fetched.IsZero() && age < jwksMaxAge
	retryWait := !k.failed.IsZero() && now.Sub(k.failed) < jwksRetryInterval
	key, found := k.keys[keyID]
	switch {
	case usable && found:
		if age >= jwksRefreshInterval && !retryWait {
			return key, refreshInBackground, nil
		}
		return key, useKey, nil
	case usable && age < jwksUnknownKeyInterval:
		return nil, useKey, authn.ErrInvalidSigningKey
	case retryWait:
		return nil, useKey, fmt.Errorf("%w: the last fetch failed", authn.ErrFetchingSigningKey)
	}
	return nil, fetchFirst, nil
}

func (k *remoteKeys) refresh(ctx context.Context) error {
	m := signingKeyMetrics()
	start := time.Now()
	keys, err := k.fetchKeys(ctx)
	if err != nil {
		m.failed.Observe(time.Since(start).Seconds())
	} else {
		m.success.Observe(time.Since(start).Seconds())
	}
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
