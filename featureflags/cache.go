package featureflags

import (
	"bytes"
	"crypto/sha256"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// cacheTransport caches successful OFREP evaluation responses for ttl. The
// OFREP provider sends one POST per evaluation, with the flag key in the URL
// and the evaluation context in the body, so a response is cached by method,
// URL, Authorization header and body. The Authorization header is part of the
// key because a caller-supplied HTTP client may evaluate with different
// identities, which the host may answer differently.
type cacheTransport struct {
	next http.RoundTripper
	ttl  time.Duration
	now  func() time.Time

	mu        sync.Mutex
	entries   map[[sha256.Size]byte]cacheEntry
	nextSweep time.Time
}

type cacheEntry struct {
	status  int
	header  http.Header
	body    []byte
	expires time.Time
}

func newCacheTransport(next http.RoundTripper, ttl time.Duration) *cacheTransport {
	if next == nil {
		next = http.DefaultTransport
	}
	return &cacheTransport{next: next, ttl: ttl, now: time.Now, entries: map[[sha256.Size]byte]cacheEntry{}}
}

func (c *cacheTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		var err error
		body, err = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
	}

	h := sha256.New()
	for _, s := range []string{req.Method, req.URL.String(), req.Header.Get("Authorization")} {
		_, _ = io.WriteString(h, s)
		_, _ = h.Write([]byte{0})
	}
	_, _ = h.Write(body)
	var key [sha256.Size]byte
	h.Sum(key[:0])

	now := c.now()
	c.mu.Lock()
	e, ok := c.entries[key]
	c.mu.Unlock()
	if ok && now.Before(e.expires) {
		return e.response(req), nil
	}

	resp, err := c.next.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		return resp, err
	}
	respBody, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	e = cacheEntry{status: resp.StatusCode, header: resp.Header.Clone(), body: respBody, expires: now.Add(c.ttl)}

	c.mu.Lock()
	// Drop expired entries at most once per TTL, so the cache holds only the
	// contexts evaluated in roughly the last two TTLs.
	if !now.Before(c.nextSweep) {
		for k, old := range c.entries {
			if !now.Before(old.expires) {
				delete(c.entries, k)
			}
		}
		c.nextSweep = now.Add(c.ttl)
	}
	c.entries[key] = e
	c.mu.Unlock()
	return e.response(req), nil
}

func (e cacheEntry) response(req *http.Request) *http.Response {
	return &http.Response{
		Status:        strconv.Itoa(e.status) + " " + http.StatusText(e.status),
		StatusCode:    e.status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        e.header.Clone(),
		Body:          io.NopCloser(bytes.NewReader(e.body)),
		ContentLength: int64(len(e.body)),
		Request:       req,
	}
}
