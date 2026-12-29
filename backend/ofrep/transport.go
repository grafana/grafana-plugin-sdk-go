// Package ofrep helps backend plugins read feature flags from the OFREP
// endpoint that the Grafana instance hosting the plugin advertises.
//
// The package does not evaluate flags itself. Plugins use the OpenFeature SDK
// with an OFREP provider, and give that provider an HTTP client that uses
// [NewCachingTransport]. The endpoint URL arrives with each request, so set up
// the provider on the first request that has a valid config. Do it only once: a
// new transport starts with an empty cache.
//
//	var setProvider sync.Once // package level
//
//	of, err := backend.GrafanaConfigFromContext(ctx).OpenFeature()
//	if err == nil && of.ProviderType == "ofrep" {
//		setProvider.Do(func() {
//			client := &http.Client{Transport: ofrep.NewCachingTransport(nil)}
//			_ = openfeature.SetNamedProviderAndWait("my-plugin", ofrepprovider.NewProvider(of.URL, ofrepprovider.WithClient(client)))
//		})
//	}
//	// Without a provider the client returns the caller's defaults.
//	flags := openfeature.NewClient("my-plugin")
//	// evalCtx holds the plugin's namespace and of.ContextAttrs.
//	enabled, _ := flags.BooleanValue(ctx, "my-flag", true, evalCtx)
//
// The example keeps the first URL until the plugin restarts. Do not use it in a
// plugin process that serves many Grafana instances: it can get more than one
// URL and needs a provider for each.
//
// When there is no answer for a flag, its evaluation returns the caller's
// default and an error: FLAG_NOT_FOUND for a flag the endpoint does not know,
// and GENERAL otherwise.
package ofrep

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/grafana/grafana-plugin-sdk-go/backend/httpclient"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
	"github.com/grafana/grafana-plugin-sdk-go/config"
)

const (
	defaultCacheTTL = time.Minute
	requestTimeout  = 5 * time.Second

	// firstReadMaxWait is how long a read with no result to return waits for
	// the request.
	firstReadMaxWait = time.Second

	// failedRetryDelay is how long after a failed request the next one may
	// start, so a flag that keeps failing does not cost one request per read.
	failedRetryDelay = 10 * time.Second

	// maxExpiredAge is how long after it expired a result may still be
	// returned. Without a limit, a flag that is read once a day would always
	// get the value from the day before.
	maxExpiredAge = 5 * time.Minute

	maxResponseBytes = 1 << 20

	// evaluatePath is the OFREP single flag evaluation path. Only these
	// requests are cached.
	evaluatePath = "/ofrep/v1/evaluate/flags/"
)

// errNoAnswer is returned when the first request for a flag is still running
// after the wait, or when the last request failed.
var errNoAnswer = errors.New("ofrep: no flag answer available")

// cachedResult is what reads of a key return: the last 200 or 404 response, or
// err when there is none and the request failed.
type cachedResult struct {
	status  int
	header  http.Header
	body    []byte
	err     error
	expires time.Time
	// retryAt is when the next request may start after a failed refresh.
	retryAt time.Time
}

func (r *cachedResult) toResponse(req *http.Request) (*http.Response, error) {
	if r.err != nil {
		return nil, r.err
	}
	return &http.Response{
		StatusCode:    r.status,
		Header:        r.header.Clone(),
		Body:          io.NopCloser(bytes.NewReader(r.body)),
		ContentLength: int64(len(r.body)),
		Request:       req,
	}, nil
}

type cachingTransport struct {
	next     http.RoundTripper
	requests singleflight.Group

	mu      sync.Mutex
	results map[string]*cachedResult
}

// NewCachingTransport returns a transport that caches OFREP single flag
// evaluations, so that reading a flag does not wait for a slow endpoint. It
// sends the requests through next, or http.DefaultTransport when next is nil.
// Requests to other paths are passed through unchanged.
//
// The last result is cached per URL and request body:
//
//   - A fresh result is returned as it is.
//   - A result that expired up to 5 minutes ago is returned too, and a new one
//     is fetched in the background.
//   - Otherwise the read waits for the request for one second at most and then
//     fails. The request keeps running and saves its result. If the request
//     context ends during the wait, the read fails with the context error.
//
// A 200 response is fresh for the TTL that the host advertises in the config
// on the request context, or for one minute when the host gives none.
//
// A 404 response is fresh for 10 seconds. It is returned as it is, so the
// provider can report an unknown flag.
//
// Any other result is a failure: a network error, a timeout, another status, or
// a body that is over 1 MiB or not a JSON object. The previous result is kept
// until it is too old, and without one the read fails. The next request starts
// after 10 seconds at the earliest.
//
// Only one request per key runs at a time. It keeps the values of the request
// context but not its cancellation.
//
// The request body holds the whole evaluation context. Do not add attributes
// that change from call to call, such as a request or user id: every call would
// miss the cache, and results are never evicted. Request headers are not part
// of the key, so do not share a transport between clients that send different
// credentials.
func NewCachingTransport(next http.RoundTripper) http.RoundTripper {
	if next == nil {
		next = http.DefaultTransport
	}
	return &cachingTransport{next: next, results: map[string]*cachedResult{}}
}

func (t *cachingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.Contains(req.URL.Path, evaluatePath) {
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

	result, fresh := t.lookup(key)
	if fresh {
		return result.toResponse(req)
	}
	done := t.startRequest(req, key, body)
	if result != nil {
		return result.toResponse(req)
	}

	select {
	case res := <-done:
		return res.Val.(*cachedResult).toResponse(req)
	case <-time.After(firstReadMaxWait):
		return nil, errNoAnswer
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
}

// lookup returns the last result for key, or nil when there is none or it is too
// old to return. No request is needed while the result is fresh.
func (t *cachingTransport) lookup(key string) (result *cachedResult, fresh bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	result = t.results[key]
	if result == nil || time.Since(result.expires) > maxExpiredAge {
		return nil, false
	}
	now := time.Now()
	return result, now.Before(result.expires) || now.Before(result.retryAt)
}

// startRequest starts the request for key in the background, or joins the one
// that is already running.
func (t *cachingTransport) startRequest(req *http.Request, key string, body []byte) <-chan singleflight.Result {
	// Clone now: the caller may reuse req once RoundTrip returns.
	bgReq := req.Clone(context.WithoutCancel(req.Context()))
	bgReq.Body = io.NopCloser(bytes.NewReader(body))
	// http.Client uses this field to stop the request on its Timeout.
	bgReq.Cancel = nil //nolint:staticcheck
	return t.requests.DoChan(key, func() (any, error) {
		// Another request may have ended since the caller's lookup.
		last, fresh := t.lookup(key)
		if fresh {
			return last, nil
		}
		result := t.runRequest(bgReq)
		t.mu.Lock()
		defer t.mu.Unlock()
		if result.err != nil && last != nil && last.err == nil {
			// Keep the last answer. lookup stops returning it when it is too old.
			last.retryAt = result.expires
			return last, nil
		}
		t.results[key] = result
		return result, nil
	})
}

func (t *cachingTransport) runRequest(req *http.Request) *cachedResult {
	ctx, cancel := context.WithTimeout(req.Context(), requestTimeout)
	defer cancel()
	result, err := t.fetch(req.WithContext(ctx))
	if err != nil {
		log.DefaultLogger.Warn("OFREP flag evaluation failed", "url", req.URL.Redacted(), "error", err)
		return &cachedResult{err: errNoAnswer, expires: time.Now().Add(failedRetryDelay)}
	}
	// On an error the config is empty, so the default TTL applies.
	of, _ := config.GrafanaConfigFromContext(ctx).OpenFeature()
	ttl := cmp.Or(of.CacheTTL, defaultCacheTTL)
	if result.status != http.StatusOK {
		log.DefaultLogger.Warn("OFREP flag evaluation failed", "url", req.URL.Redacted(), "status", result.status)
		ttl = failedRetryDelay
	}
	result.expires = time.Now().Add(ttl)
	return result
}

// fetch returns a 200 answer or a 404 response, and an error for anything else.
func (t *cachingTransport) fetch(req *http.Request) (*cachedResult, error) {
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(httpclient.MaxBytesReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, err
	}
	// The provider cannot use a 200 body that is not a JSON object, so caching
	// it would make every read fail until the TTL ends.
	if resp.StatusCode == http.StatusOK && !isJSONObject(body) {
		return nil, errors.New("the answer is not a JSON object")
	}
	return &cachedResult{status: resp.StatusCode, header: resp.Header, body: body}, nil
}

func isJSONObject(body []byte) bool {
	var object map[string]json.RawMessage
	// JSON null decodes into a nil map without an error.
	return json.Unmarshal(body, &object) == nil && object != nil
}
