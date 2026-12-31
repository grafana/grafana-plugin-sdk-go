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
// and usually GENERAL otherwise.
package ofrep

import (
	"bytes"
	"cmp"
	"context"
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

	// requestTimeout is short because a read waits for the request.
	requestTimeout = time.Second

	// failedRetryDelay is how long a failure is cached, so that not every read
	// waits while the endpoint is down.
	failedRetryDelay = 10 * time.Second

	maxResponseBytes = 1 << 20

	// evaluatePath is the OFREP single flag evaluation path. Only these
	// requests are cached.
	evaluatePath = "/ofrep/v1/evaluate/flags/"
)

// cachedResult is a response, or err when the request got none.
type cachedResult struct {
	status  int
	header  http.Header
	body    []byte
	err     error
	expires time.Time
}

func (r cachedResult) toResponse(req *http.Request) (*http.Response, error) {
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
	results map[string]cachedResult
}

// NewCachingTransport returns a transport that caches OFREP single flag
// evaluations per URL and request body. It sends the requests through next, or
// http.DefaultTransport when next is nil. Requests to other paths are passed
// through unchanged.
//
// A 200 response is cached for the TTL that the host advertises in the config on
// the request context, or for one minute when the host gives none. After that
// the next read waits for a new response, for one second at most.
//
// Anything else is cached for 10 seconds: another status, a network error, a
// timeout, or a body over 1 MiB. During that time reads get the same failure
// without waiting, so their evaluation returns the caller's default.
//
// Reads of the same key share one request. It goes on when the context of one of
// them ends.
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
	return &cachingTransport{next: next, results: map[string]cachedResult{}}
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

	t.mu.Lock()
	result, ok := t.results[key]
	t.mu.Unlock()
	if ok && time.Now().Before(result.expires) {
		return result.toResponse(req)
	}

	// Clone now: the caller may reuse req when it stops waiting.
	shared := req.Clone(context.WithoutCancel(req.Context()))
	shared.Body = io.NopCloser(bytes.NewReader(body))
	// http.Client uses this field to stop the request on its Timeout.
	shared.Cancel = nil //nolint:staticcheck
	done := t.requests.DoChan(key, func() (any, error) {
		result := t.fetch(shared)
		t.mu.Lock()
		defer t.mu.Unlock()
		t.results[key] = result
		return result, nil
	})
	select {
	case res := <-done:
		return res.Val.(cachedResult).toResponse(req)
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
}

// fetch sends the request and decides how long its result is cached.
func (t *cachingTransport) fetch(req *http.Request) cachedResult {
	ctx, cancel := context.WithTimeout(req.Context(), requestTimeout)
	defer cancel()
	result, err := t.send(req.WithContext(ctx))
	if err != nil || result.status != http.StatusOK {
		log.DefaultLogger.Warn("OFREP flag evaluation failed", "url", req.URL.Redacted(), "status", result.status, "error", err)
		result.err = err
		result.expires = time.Now().Add(failedRetryDelay)
		return result
	}
	// On an error the config is empty, so the default TTL applies.
	of, _ := config.GrafanaConfigFromContext(ctx).OpenFeature()
	result.expires = time.Now().Add(cmp.Or(of.CacheTTL, defaultCacheTTL))
	return result
}

func (t *cachingTransport) send(req *http.Request) (cachedResult, error) {
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		return cachedResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(httpclient.MaxBytesReader(resp.Body, maxResponseBytes))
	if err != nil {
		return cachedResult{}, err
	}
	return cachedResult{status: resp.StatusCode, header: resp.Header, body: body}, nil
}
