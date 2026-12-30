package ofrep

import (
	"context"
	"errors"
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
	refused  = reply{err: errors.New("connection refused")}
)

// fakeHost is an in-memory OFREP endpoint. A real listener does not work
// inside a synctest bubble. It has no lock: read or change the fields only
// when no request is running.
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

func TestResultIsCachedFor(t *testing.T) {
	serverError := reply{status: http.StatusInternalServerError, body: "try later"}
	tests := []struct {
		name    string
		hostTTL string // seconds, empty when the host gives none
		reply   reply
		cached  time.Duration
	}{
		{name: "answer, host TTL", hostTTL: "30", reply: answerV1, cached: 30 * time.Second},
		{name: "answer, no host TTL", reply: answerV1, cached: time.Minute},
		{name: "404, host TTL is ignored", hostTTL: "3600", reply: notFound, cached: 10 * time.Second},
		{name: "other status, host TTL is ignored", hostTTL: "3600", reply: serverError, cached: 10 * time.Second},
		{name: "network error, host TTL is ignored", hostTTL: "3600", reply: refused, cached: 10 * time.Second},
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
				require.Equal(t, tt.reply, readFlag(ctx, rt))

				h.reply = answerV2
				time.Sleep(tt.cached - time.Nanosecond)
				require.Equal(t, tt.reply, readFlag(ctx, rt))
				time.Sleep(time.Nanosecond)
				require.Equal(t, answerV2, readFlag(ctx, rt))

				require.Equal(t, []string{evalCtxA, evalCtxA}, h.bodies)
				require.Zero(t, h.openBodies, "response bodies are closed")
			})
		})
	}
}

func TestReadWaitsForOneSecondAtMost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{reply: answerV1, delay: time.Second + time.Nanosecond}
		rt := NewCachingTransport(h)
		timedOut := reply{err: context.DeadlineExceeded}

		start := time.Now()
		require.Equal(t, timedOut, readFlag(t.Context(), rt))
		require.Equal(t, time.Second, time.Since(start))
		require.Equal(t, timedOut, readFlag(t.Context(), rt))
		require.Equal(t, time.Second, time.Since(start), "the second read does not wait")

		h.delay = time.Second - time.Nanosecond
		time.Sleep(10 * time.Second)
		require.Equal(t, answerV1, readFlag(t.Context(), rt))
	})
}

func TestParallelReadsShareOneRequest(t *testing.T) {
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

// A read that stops early must not fail the request for the other reads.
func TestStoppedReadDoesNotStopTheRequest(t *testing.T) {
	tests := []struct {
		name string
		read func(ctx context.Context, rt http.RoundTripper) error
		want error
	}{
		{name: "context cancelled", want: context.Canceled, read: func(ctx context.Context, rt http.RoundTripper) error {
			ctx, cancel := context.WithCancel(ctx)
			time.AfterFunc(100*time.Millisecond, cancel)
			return readFlag(ctx, rt).err
		}},
		{name: "client timeout", want: context.DeadlineExceeded, read: func(ctx context.Context, rt http.RoundTripper) error {
			client := &http.Client{Transport: rt, Timeout: 100 * time.Millisecond}
			resp, err := client.Do(newRequest(ctx, flagURL, evalCtxA))
			if err == nil {
				_ = resp.Body.Close()
			}
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := &fakeHost{reply: answerV1, delay: 500 * time.Millisecond}
				rt := NewCachingTransport(h)

				start := time.Now()
				assert.ErrorIs(t, tt.read(t.Context(), rt), tt.want)
				assert.Equal(t, 100*time.Millisecond, time.Since(start))

				assert.Equal(t, answerV1, readFlag(t.Context(), rt))
				require.Len(t, h.requests, 1)
			})
		})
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

func TestAnswerSizeLimit(t *testing.T) {
	h := &fakeHost{reply: reply{status: http.StatusOK, body: strings.Repeat("x", 1<<20)}}
	require.NoError(t, readFlag(t.Context(), NewCachingTransport(h)).err)

	h.reply.body += "x"
	require.Error(t, readFlag(t.Context(), NewCachingTransport(h)).err)
}
