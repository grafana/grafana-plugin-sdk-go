// Package ofrep helps backend plugins read feature flags from the OFREP
// endpoint that the Grafana instance hosting the plugin advertises.
//
// The package does not evaluate flags itself. Plugins use the OpenFeature SDK
// with an OFREP provider, and give that provider an HTTP client that uses
// [NewCachingTransport]. The endpoint URL arrives with each request, so set up
// the provider once a request has a valid config, and again if the URL
// changes. A named provider keeps it apart from any other OpenFeature use in
// the plugin:
//
//	var (
//		mu          sync.Mutex
//		providerURL string
//		httpClient  = &http.Client{Transport: ofrep.NewCachingTransport(nil)}
//	)
//
//	func flagClient(ctx context.Context, pCtx backend.PluginContext) (*openfeature.Client, openfeature.EvaluationContext) {
//		of, err := backend.GrafanaConfigFromContext(ctx).OpenFeature()
//		if err == nil && of.ProviderType == "ofrep" {
//			mu.Lock()
//			if of.URL != providerURL {
//				_ = openfeature.SetNamedProvider("my-plugin", ofrepprovider.NewProvider(of.URL, ofrepprovider.WithClient(httpClient)))
//				providerURL = of.URL
//			}
//			mu.Unlock()
//		}
//		// Without a provider the client returns the caller's defaults.
//		return openfeature.NewClient("my-plugin"), openfeature.NewEvaluationContext(ofrep.EvaluationContext(pCtx, of))
//	}
//
//	flags, evalCtx := flagClient(ctx, req.PluginContext)
//	enabled, _ := flags.BooleanValue(ctx, "my-flag", true, evalCtx)
//
// The cache key includes the whole evaluation context. Build it with
// [EvaluationContext] and do not add attributes that change from call to
// call, such as a request or user id, or every call misses the cache and gets
// the default.
//
// Until the first answer for a flag arrives, its evaluations return an error
// and the caller's default, so error hooks and metrics see one error per flag
// and context after the plugin starts.
package ofrep

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
	"github.com/grafana/grafana-plugin-sdk-go/config"
)

const (
	defaultCacheTTL = time.Minute
	refreshTimeout  = 5 * time.Second

	// maxFailureTTL caps how long a failed evaluation is remembered, so a flag
	// that failed is asked for again soon even when the host TTL is long.
	maxFailureTTL = time.Minute

	// maxStale is how long after it expires an answer is still served while
	// the endpoint is unavailable.
	maxStale = 10 * time.Minute

	maxResponseBytes = 1 << 20

	// evaluatePath is the OFREP single flag evaluation path. Only these
	// requests are cached.
	evaluatePath = "/ofrep/v1/evaluate/flags/"
)

// ErrNotCached is returned for a flag evaluation that has no cached answer
// yet. The answer is being fetched in the background, so the request does not
// wait for it. OpenFeature turns the error into the caller's default value.
var ErrNotCached = errors.New("ofrep: flag answer is not cached yet")

// cachedResponse is the last result for one key: a response from the
// endpoint, or err when the request got no response.
type cachedResponse struct {
	status  int
	header  http.Header
	body    []byte
	err     error
	expires time.Time
	// staleUntil is set for a 200 answer: until then it is kept when the
	// endpoint is unavailable.
	staleUntil time.Time
}

func (r *cachedResponse) toResponse(req *http.Request) *http.Response {
	return &http.Response{
		Status:        fmt.Sprintf("%d %s", r.status, http.StatusText(r.status)),
		StatusCode:    r.status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        r.header.Clone(),
		Body:          io.NopCloser(bytes.NewReader(r.body)),
		ContentLength: int64(len(r.body)),
		Request:       req,
	}
}

type cachingTransport struct {
	next http.RoundTripper

	mu         sync.Mutex
	entries    map[string]*cachedResponse
	refreshing map[string]bool
}

// NewCachingTransport returns a transport that caches OFREP single flag
// evaluations, so that reading a flag never waits for the endpoint. It sends
// the requests through next, or http.DefaultTransport when next is nil.
// Requests to other paths are passed through unchanged.
//
// An answer is cached per URL and request body, so the flag, the endpoint and
// the whole evaluation context are part of the key. It is kept for the TTL
// that the host advertises in the config on the request context, or for one
// minute when the host gives none.
//
//   - With no cached answer, the request fails at once with [ErrNotCached] and
//     the answer is fetched in the background.
//   - With an expired answer, the old answer is returned and a fresh one is
//     fetched in the background.
//   - Only one background request per key runs at a time. It keeps the values
//     of the request context but not its cancellation.
//   - A 200 response is kept for the TTL.
//   - When the endpoint is unavailable (a network error, a timeout or a
//     status other than 200, 400 and 404), the previous 200 answer is kept for
//     at most 10 minutes after it expires, and asked for again after the TTL,
//     but at most one minute.
//   - Any other failure, and an unavailable endpoint with no answer to keep,
//     replaces the answer for the TTL, but for at most one minute. An error
//     response, such as 404 for an undefined flag, is returned as it is, so
//     the provider reports its error code. A network error or a timeout is
//     returned as an error. Either way the caller gets its default.
//
// Cached answers are never evicted. The number of entries grows with the
// number of distinct flag and evaluation context pairs the plugin reads.
func NewCachingTransport(next http.RoundTripper) http.RoundTripper {
	if next == nil {
		next = http.DefaultTransport
	}
	return &cachingTransport{
		next:       next,
		entries:    map[string]*cachedResponse{},
		refreshing: map[string]bool{},
	}
}

func (t *cachingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPost || !strings.Contains(req.URL.Path, evaluatePath) {
		return t.next.RoundTrip(req)
	}

	var body []byte
	if req.Body != nil {
		var err error
		body, err = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
	}
	key := req.URL.String() + "\x00" + string(body)

	t.mu.Lock()
	defer t.mu.Unlock()
	entry := t.entries[key]
	if (entry == nil || !time.Now().Before(entry.expires)) && !t.refreshing[key] {
		t.refreshing[key] = true
		// Clone now: the caller may reuse req once RoundTrip returns.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(req.Context()), refreshTimeout)
		refreshReq := req.Clone(ctx)
		refreshReq.Body = io.NopCloser(bytes.NewReader(body))
		refreshReq.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
		refreshReq.ContentLength = int64(len(body))
		go func() {
			defer cancel()
			t.refresh(refreshReq, key)
		}()
	}
	switch {
	case entry == nil:
		return nil, ErrNotCached
	case entry.err != nil:
		return nil, entry.err
	}
	return entry.toResponse(req), nil
}

func (t *cachingTransport) refresh(req *http.Request, key string) {
	ttl := cacheTTL(req.Context())
	entry := t.fetch(req)
	now := time.Now()
	if entry.err == nil && entry.status == http.StatusOK {
		entry.expires = now.Add(ttl)
		entry.staleUntil = entry.expires.Add(maxStale)
	} else {
		log.DefaultLogger.Warn("OFREP flag evaluation failed", "url", req.URL.Redacted(), "status", entry.status, "error", entry.err)
		entry.expires = now.Add(min(ttl, maxFailureTTL))
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.refreshing, key)
	if prev := t.entries[key]; unavailable(entry) && prev != nil && now.Before(prev.staleUntil) {
		kept := *prev
		kept.expires = entry.expires
		if prev.staleUntil.Before(kept.expires) {
			kept.expires = prev.staleUntil
		}
		entry = &kept
	}
	t.entries[key] = entry
}

// unavailable reports whether a failed result says nothing about the flag,
// only that the endpoint could not answer. The OFREP provider reports these
// as GENERAL errors. A 400 or 404 is an answer about the flag or the context.
func unavailable(r *cachedResponse) bool {
	if r.err != nil {
		return true
	}
	switch r.status {
	case http.StatusOK, http.StatusBadRequest, http.StatusNotFound:
		return false
	}
	return true
}

func (t *cachingTransport) fetch(req *http.Request) *cachedResponse {
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		return &cachedResponse{err: fmt.Errorf("ofrep: last flag evaluation failed: %w", err)}
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err == nil && len(body) > maxResponseBytes {
		err = fmt.Errorf("response is larger than %d bytes", maxResponseBytes)
	}
	if err != nil {
		return &cachedResponse{err: fmt.Errorf("ofrep: last flag evaluation failed: %w", err)}
	}
	return &cachedResponse{status: resp.StatusCode, header: resp.Header.Clone(), body: body}
}

func cacheTTL(ctx context.Context) time.Duration {
	of, err := config.GrafanaConfigFromContext(ctx).OpenFeature()
	if err != nil {
		return defaultCacheTTL
	}
	return cmp.Or(of.CacheTTL, defaultCacheTTL)
}
