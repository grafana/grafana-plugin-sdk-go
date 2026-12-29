package ofrep

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/config"
)

// The tests use literal durations, not the constants from transport.go, so a
// changed constant fails a test.
//
// While a request is running the tests use assert, not require: synctest panics
// when a test stops before its goroutines end.

const (
	flagURL  = "http://host/ofrep/v1/evaluate/flags/my-flag"
	evalCtxA = `{"context":{"targetingKey":"stacks-1"}}`
	evalCtxB = `{"context":{"targetingKey":"stacks-1","slug":"other"}}`
)

// reply is what the host answers, and also what a read returns.
type reply struct {
	status int
	body   string
	err    error
}

var (
	answerV1 = reply{status: http.StatusOK, body: `{"key":"my-flag","value":"v1"}`}
	answerV2 = reply{status: http.StatusOK, body: `{"key":"my-flag","value":"v2"}`}
	notFound = reply{status: http.StatusNotFound, body: `{"key":"my-flag","errorCode":"FLAG_NOT_FOUND"}`}
	noAnswer = reply{err: errNoAnswer}
)

// fakeHost is an in-memory OFREP endpoint. A real listener does not work
// inside a synctest bubble. It has no lock: read or change the fields only
// when no request is running, for example after synctest.Wait.
type fakeHost struct {
	reply reply
	delay time.Duration

	requests   []*http.Request
	bodies     []string // request bodies
	openBodies int      // response bodies that are not closed yet
}

func (h *fakeHost) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	h.requests = append(h.requests, r)
	h.bodies = append(h.bodies, string(body))
	reply := h.reply

	select {
	case <-time.After(h.delay):
	case <-r.Context().Done():
		return nil, r.Context().Err()
	case <-r.Cancel: //nolint:staticcheck // http.Client still uses it for its Timeout
		return nil, errors.New("request canceled")
	}
	if reply.err != nil {
		return nil, reply.err
	}
	rec := httptest.NewRecorder()
	rec.WriteHeader(reply.status)
	_, _ = rec.WriteString(reply.body)
	resp := rec.Result()
	h.openBodies++
	resp.Body = &countedBody{Reader: resp.Body, host: h}
	return resp, nil
}

type countedBody struct {
	io.Reader
	host *fakeHost
}

func (b *countedBody) Close() error {
	b.host.openBodies--
	return nil
}

func newRequest(ctx context.Context, url, evalCtx string) *http.Request {
	var body io.Reader
	if evalCtx != "" {
		body = strings.NewReader(evalCtx)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		panic(err)
	}
	return req
}

func send(rt http.RoundTripper, req *http.Request) reply {
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return reply{err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	return reply{status: resp.StatusCode, body: string(body), err: err}
}

// readFlag evaluates my-flag with evalCtxA.
func readFlag(ctx context.Context, rt http.RoundTripper) reply {
	return send(rt, newRequest(ctx, flagURL, evalCtxA))
}

func TestFirstReadWaitsForTheAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{reply: answerV1, delay: time.Second - time.Nanosecond}
		rt := NewCachingTransport(h)
		req := newRequest(t.Context(), flagURL, evalCtxA)
		req.Header.Set("X-Custom", "kept")

		start := time.Now()
		require.Equal(t, answerV1, send(rt, req))
		require.Equal(t, h.delay, time.Since(start))

		require.Equal(t, []string{evalCtxA}, h.bodies)
		require.Equal(t, "kept", h.requests[0].Header.Get("X-Custom"))
	})
}

func TestFirstReadFailsAfterOneSecondAndTheRequestKeepsRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Just below the request timeout.
		h := &fakeHost{reply: answerV1, delay: 5*time.Second - time.Nanosecond}
		rt := NewCachingTransport(h)
		req := newRequest(t.Context(), flagURL, evalCtxA)

		start := time.Now()
		assert.Equal(t, noAnswer, send(rt, req))
		assert.Equal(t, time.Second, time.Since(start))

		// The caller may reuse its request. The running one must not change.
		req.URL.Path = "/changed"

		time.Sleep(5 * time.Second)
		synctest.Wait()
		require.Equal(t, answerV1, readFlag(t.Context(), rt))
		require.Len(t, h.requests, 1)
		require.Equal(t, flagURL, h.requests[0].URL.String())
	})
}

func TestCancelledReadStopsAndTheRequestKeepsRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{reply: answerV1, delay: 500 * time.Millisecond}
		rt := NewCachingTransport(h)
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(100*time.Millisecond, cancel)

		assert.Equal(t, reply{err: context.Canceled}, readFlag(ctx, rt))

		time.Sleep(time.Second)
		synctest.Wait()
		require.Equal(t, answerV1, readFlag(t.Context(), rt))
		require.Len(t, h.requests, 1)
	})
}

func TestClientTimeoutDoesNotStopTheRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{reply: answerV1, delay: 700 * time.Millisecond}
		rt := NewCachingTransport(h)
		client := &http.Client{Transport: rt, Timeout: 300 * time.Millisecond}

		resp, err := client.Do(newRequest(t.Context(), flagURL, evalCtxA))
		if err == nil {
			_ = resp.Body.Close()
		}
		assert.ErrorIs(t, err, context.DeadlineExceeded)

		time.Sleep(time.Second)
		synctest.Wait()
		require.Equal(t, answerV1, readFlag(t.Context(), rt))
		require.Len(t, h.requests, 1)
	})
}

func TestParallelFirstReadsShareOneRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{reply: answerV1, delay: 500 * time.Millisecond}
		rt := NewCachingTransport(h)

		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() { assert.Equal(t, answerV1, readFlag(t.Context(), rt)) })
		}
		wg.Wait()
		require.Len(t, h.requests, 1)
	})
}

func TestExpiredAnswerIsReturnedWhileOneRefreshRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{reply: answerV1}
		rt := NewCachingTransport(h)
		require.Equal(t, answerV1, readFlag(t.Context(), rt))

		h.reply, h.delay = answerV2, time.Second
		time.Sleep(time.Minute)
		start := time.Now()
		for range 3 {
			assert.Equal(t, answerV1, readFlag(t.Context(), rt))
		}
		assert.Equal(t, start, time.Now(), "no wait")

		time.Sleep(time.Second)
		synctest.Wait()
		require.Equal(t, answerV2, readFlag(t.Context(), rt))
		require.Equal(t, []string{evalCtxA, evalCtxA}, h.bodies)
	})
}

func TestResultIsFreshFor(t *testing.T) {
	serverError := reply{status: http.StatusInternalServerError}
	tests := []struct {
		name    string
		hostTTL string // seconds, empty when the host gives none
		reply   reply
		want    reply
		fresh   time.Duration
	}{
		{name: "answer, host TTL", hostTTL: "30", reply: answerV1, want: answerV1, fresh: 30 * time.Second},
		{name: "answer, no host TTL", reply: answerV1, want: answerV1, fresh: time.Minute},
		{name: "404, host TTL is ignored", hostTTL: "3600", reply: notFound, want: notFound, fresh: 10 * time.Second},
		{name: "other failure, host TTL is ignored", hostTTL: "3600", reply: serverError, want: noAnswer, fresh: 10 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := &fakeHost{reply: tt.reply}
				rt := NewCachingTransport(h)
				cfg := map[string]string{
					config.OpenFeatureProviderURL:  "http://host",
					config.OpenFeatureProviderType: "ofrep",
				}
				if tt.hostTTL != "" {
					cfg[config.OpenFeatureCacheTTL] = tt.hostTTL
				}
				ctx := config.WithGrafanaConfig(t.Context(), config.NewGrafanaCfg(cfg))

				require.Equal(t, tt.want, readFlag(ctx, rt))
				time.Sleep(tt.fresh - time.Nanosecond)
				readFlag(ctx, rt)
				synctest.Wait()
				require.Len(t, h.requests, 1, "still fresh")

				time.Sleep(time.Nanosecond)
				readFlag(ctx, rt)
				synctest.Wait()
				require.Len(t, h.requests, 2, "expired")
			})
		})
	}
}

func TestOldResultIsNotReturned(t *testing.T) {
	tests := []struct {
		name  string
		reply reply
		want  reply
		fresh time.Duration
	}{
		{name: "answer", reply: answerV1, want: answerV1, fresh: time.Minute},
		{name: "404", reply: notFound, want: notFound, fresh: 10 * time.Second},
		{name: "other failure", reply: reply{err: errors.New("connection refused")}, want: noAnswer, fresh: 10 * time.Second},
	}
	for _, tt := range tests {
		for _, tooOld := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, too old: %t", tt.name, tooOld), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					h := &fakeHost{reply: tt.reply}
					rt := NewCachingTransport(h)
					require.Equal(t, tt.want, readFlag(t.Context(), rt))

					h.reply, h.delay = answerV2, 500*time.Millisecond
					want, wait := tt.want, time.Duration(0)
					time.Sleep(tt.fresh + 5*time.Minute)
					if tooOld {
						want, wait = answerV2, h.delay
						time.Sleep(time.Nanosecond)
					}
					start := time.Now()
					assert.Equal(t, want, readFlag(t.Context(), rt))
					assert.Equal(t, wait, time.Since(start))

					time.Sleep(time.Second)
					synctest.Wait()
					require.Len(t, h.requests, 2)
				})
			})
		}
	}
}

func TestCacheKey(t *testing.T) {
	tests := []struct {
		name         string
		url, evalCtx string
		wantRequests int
	}{
		{name: "same flag and context", url: flagURL, evalCtx: evalCtxA, wantRequests: 1},
		{name: "other evaluation context", url: flagURL, evalCtx: evalCtxB, wantRequests: 2},
		{name: "no request body", url: flagURL, wantRequests: 2},
		{name: "other flag", url: "http://host/ofrep/v1/evaluate/flags/other-flag", evalCtx: evalCtxA, wantRequests: 2},
		{name: "endpoint with a base path", url: "http://host/base/ofrep/v1/evaluate/flags/my-flag", evalCtx: evalCtxA, wantRequests: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &fakeHost{reply: answerV1}
			rt := NewCachingTransport(h)

			readFlag(t.Context(), rt)
			// The second read of the same key must come from the cache.
			for range 2 {
				require.Equal(t, answerV1, send(rt, newRequest(t.Context(), tt.url, tt.evalCtx)))
			}
			require.Len(t, h.requests, tt.wantRequests)
		})
	}
}

func TestOtherRequestsAreNotCached(t *testing.T) {
	h := &fakeHost{reply: answerV1}
	rt := NewCachingTransport(h)
	for range 2 {
		req := newRequest(t.Context(), "http://host/ofrep/v1/evaluate/flags", evalCtxA) // bulk evaluation
		require.Equal(t, answerV1, send(rt, req))
	}
	require.Len(t, h.requests, 2)
}

// answerOfSize returns a valid answer with a body of n bytes.
func answerOfSize(n int) reply {
	const prefix, suffix = `{"value":"`, `"}`
	return reply{status: http.StatusOK, body: prefix + strings.Repeat("x", n-len(prefix)-len(suffix)) + suffix}
}

func TestLargestAllowedAnswer(t *testing.T) {
	answer := answerOfSize(1 << 20)
	got := readFlag(t.Context(), NewCachingTransport(&fakeHost{reply: answer}))
	require.True(t, got == answer, "the whole answer is returned")
}

func TestFailedRefresh(t *testing.T) {
	tests := []struct {
		name  string
		reply reply
		delay time.Duration
		want  reply // what reads return after the failure
	}{
		{name: "network error", reply: reply{err: errors.New("connection refused")}, want: answerV1},
		{name: "timeout", reply: answerV2, delay: 5*time.Second + time.Nanosecond, want: answerV1},
		{name: "flag not found", reply: notFound, want: notFound},
		{name: "server error", reply: reply{status: http.StatusInternalServerError, body: `{"errorCode":"GENERAL"}`}, want: answerV1},
		{name: "answer too large", reply: answerOfSize(1<<20 + 1), want: answerV1},
		{name: "body is not JSON", reply: reply{status: http.StatusOK, body: "<html>proxy error</html>"}, want: answerV1},
		{name: "body is null", reply: reply{status: http.StatusOK, body: "null"}, want: answerV1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := &fakeHost{reply: answerV1}
				rt := NewCachingTransport(h)
				require.Equal(t, answerV1, readFlag(t.Context(), rt))

				// The answer expires and the refresh fails.
				h.reply, h.delay = tt.reply, tt.delay
				time.Sleep(time.Minute)
				assert.Equal(t, answerV1, readFlag(t.Context(), rt))
				time.Sleep(15 * time.Second) // request timeout + retry delay
				synctest.Wait()

				// The host works again but is slow. Reads do not wait, and
				// start one new request.
				h.reply, h.delay = answerV2, time.Second
				start := time.Now()
				for range 3 {
					assert.Equal(t, tt.want, readFlag(t.Context(), rt))
				}
				assert.Equal(t, start, time.Now(), "no wait")

				time.Sleep(time.Second)
				synctest.Wait()
				require.Equal(t, answerV2, readFlag(t.Context(), rt))
				require.Len(t, h.requests, 3)
				require.Zero(t, h.openBodies, "response bodies are closed")
			})
		})
	}
}

func TestAnswerIsKeptWhileTheHostIsDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{reply: answerV1}
		rt := NewCachingTransport(h)
		require.Equal(t, answerV1, readFlag(t.Context(), rt))

		h.reply = reply{err: errors.New("connection refused")}
		for range 6 * 60 { // fresh for 1 minute, then kept for 5
			time.Sleep(time.Second)
			require.Equal(t, answerV1, readFlag(t.Context(), rt))
			synctest.Wait()
		}
		require.Len(t, h.requests, 1+31, "one retry every 10 seconds")

		time.Sleep(time.Second)
		require.Equal(t, noAnswer, readFlag(t.Context(), rt))
	})
}

func TestOnlyTheFirstReadWaitsWhileTheHostIsDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{reply: answerV1, delay: time.Hour}
		rt := NewCachingTransport(h)
		assert.Equal(t, noAnswer, readFlag(t.Context(), rt))
		time.Sleep(5 * time.Second) // the request times out

		start := time.Now()
		for range 10 * 60 {
			time.Sleep(time.Second)
			assert.Equal(t, noAnswer, readFlag(t.Context(), rt))
		}
		assert.Equal(t, 10*time.Minute, time.Since(start), "no wait")
	})
}
