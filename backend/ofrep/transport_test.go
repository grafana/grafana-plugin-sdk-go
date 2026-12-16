package ofrep

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/config"
)

const flagURL = "http://host/ofrep/v1/evaluate/flags/my-flag"

// fakeHost is an in-memory OFREP endpoint. A real listener does not work
// inside a synctest bubble.
type fakeHost struct {
	mu     sync.Mutex
	status int
	body   string
	err    error
	delay  time.Duration
	bodies []string
	paths  []string
}

func newFakeHost(body string) *fakeHost {
	return &fakeHost{status: http.StatusOK, body: body}
}

func (h *fakeHost) RoundTrip(r *http.Request) (*http.Response, error) {
	var reqBody []byte
	if r.Body != nil {
		reqBody, _ = io.ReadAll(r.Body)
	}

	h.mu.Lock()
	h.bodies = append(h.bodies, string(reqBody))
	h.paths = append(h.paths, r.URL.Path)
	status, body, err, delay := h.status, h.body, h.err, h.delay
	h.mu.Unlock()

	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	if err != nil {
		return nil, err
	}
	rec := httptest.NewRecorder()
	rec.WriteHeader(status)
	_, _ = io.WriteString(rec, body)
	return rec.Result(), nil
}

func (h *fakeHost) respond(status int, body string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.status, h.body, h.err = status, body, err
}

func (h *fakeHost) setDelay(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.delay = d
}

func (h *fakeHost) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.bodies)
}

func hostCtx(ctx context.Context, cfg map[string]string) context.Context {
	base := map[string]string{
		config.OpenFeatureProviderURL:  "http://host",
		config.OpenFeatureProviderType: "ofrep",
	}
	maps.Copy(base, cfg)
	return config.WithGrafanaConfig(ctx, config.NewGrafanaCfg(base))
}

// send sends a flag evaluation through an http.Client, as an OFREP provider
// does, and returns the status and body, or the error.
func send(t *testing.T, c *http.Client, ctx context.Context, url, evalCtx string) (int, string, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(evalCtx))
	require.NoError(t, err)
	resp, err := c.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body), nil
}

// evaluate is send for a request that must not get an error response.
func evaluate(t *testing.T, c *http.Client, ctx context.Context, url, evalCtx string) (string, error) {
	t.Helper()
	status, body, err := send(t, c, ctx, url, evalCtx)
	if err == nil {
		require.Equal(t, http.StatusOK, status)
	}
	return body, err
}

const (
	evalCtxA = `{"context":{"targetingKey":"stacks-1"}}`
	evalCtxB = `{"context":{"targetingKey":"stacks-1","slug":"other"}}`
	answerOn = `{"key":"my-flag","value":true}`
	answerV2 = `{"key":"my-flag","value":"v2"}`
)

func newTestClient(h *fakeHost) *http.Client {
	return &http.Client{Transport: NewCachingTransport(h)}
}

func TestCachingTransport(t *testing.T) {
	t.Run("the first evaluation does not wait and the next one gets the answer", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			h.setDelay(time.Second)
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), nil)

			_, err := evaluate(t, c, ctx, flagURL, evalCtxA)
			require.ErrorIs(t, err, ErrNotCached)

			time.Sleep(time.Second)
			synctest.Wait()
			body, err := evaluate(t, c, ctx, flagURL, evalCtxA)
			require.NoError(t, err)
			require.Equal(t, answerOn, body)
			require.Equal(t, []string{evalCtxA}, h.bodies)
		})
	})

	t.Run("many evaluations without an answer send one request", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			h.setDelay(time.Second)
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), nil)

			var wg sync.WaitGroup
			for range 50 {
				wg.Go(func() {
					_, err := evaluate(t, c, ctx, flagURL, evalCtxA)
					require.ErrorIs(t, err, ErrNotCached)
				})
			}
			wg.Wait()
			time.Sleep(time.Second)
			synctest.Wait()
			require.Equal(t, 1, h.count())
		})
	})

	t.Run("an answer is kept for the host TTL", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), map[string]string{config.OpenFeatureCacheTTL: "30"})

			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			time.Sleep(30*time.Second - time.Nanosecond)
			_, err := evaluate(t, c, ctx, flagURL, evalCtxA)
			require.NoError(t, err)
			synctest.Wait()
			require.Equal(t, 1, h.count())
		})
	})

	t.Run("the default TTL applies when the host gives none", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), nil)

			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			time.Sleep(defaultCacheTTL - time.Nanosecond)
			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			require.Equal(t, 1, h.count())

			time.Sleep(time.Nanosecond)
			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			require.Equal(t, 2, h.count())
		})
	})

	t.Run("an expired answer is returned while one refresh runs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), nil)

			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()

			h.respond(http.StatusOK, answerV2, nil)
			h.setDelay(time.Second)
			time.Sleep(defaultCacheTTL)
			for range 20 {
				body, err := evaluate(t, c, ctx, flagURL, evalCtxA)
				require.NoError(t, err)
				require.Equal(t, answerOn, body)
			}

			time.Sleep(time.Second)
			synctest.Wait()
			body, err := evaluate(t, c, ctx, flagURL, evalCtxA)
			require.NoError(t, err)
			require.Equal(t, answerV2, body)
			require.Equal(t, 2, h.count())
		})
	})

	t.Run("the refresh sends the same body", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), nil)

			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			time.Sleep(defaultCacheTTL)
			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			require.Equal(t, []string{evalCtxA, evalCtxA}, h.bodies)
		})
	})

	t.Run("the refresh outlives a cancelled request", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			h.setDelay(time.Second)
			c := newTestClient(h)
			ctx, cancel := context.WithCancel(hostCtx(t.Context(), nil))

			_, err := evaluate(t, c, ctx, flagURL, evalCtxA)
			require.ErrorIs(t, err, ErrNotCached)
			cancel()

			time.Sleep(time.Second)
			synctest.Wait()
			_, err = evaluate(t, c, hostCtx(t.Context(), nil), flagURL, evalCtxA)
			require.NoError(t, err)
		})
	})
}

func TestCachingTransportKeys(t *testing.T) {
	tests := []struct {
		name          string
		url, evalCtx  string
		sharesWithKey bool
	}{
		{name: "same flag and context", url: flagURL, evalCtx: evalCtxA, sharesWithKey: true},
		{name: "other evaluation context", url: flagURL, evalCtx: evalCtxB},
		{name: "other flag", url: "http://host/ofrep/v1/evaluate/flags/other-flag", evalCtx: evalCtxA},
		{name: "other endpoint", url: "http://other/ofrep/v1/evaluate/flags/my-flag", evalCtx: evalCtxA},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newFakeHost(answerOn)
				c := newTestClient(h)
				ctx := hostCtx(t.Context(), nil)

				_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
				synctest.Wait()

				_, err := evaluate(t, c, ctx, tt.url, tt.evalCtx)
				synctest.Wait()
				if tt.sharesWithKey {
					require.NoError(t, err)
					require.Equal(t, 1, h.count())
				} else {
					require.ErrorIs(t, err, ErrNotCached)
					require.Equal(t, 2, h.count())
				}
			})
		})
	}
}

func TestCachingTransportErrorResponses(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		// unavailable means the endpoint could not answer, so a previous
		// answer is kept.
		unavailable bool
	}{
		{name: "flag not found", status: http.StatusNotFound, body: `{"key":"my-flag","errorCode":"FLAG_NOT_FOUND"}`},
		{name: "bad request", status: http.StatusBadRequest, body: `{"errorCode":"TARGETING_KEY_MISSING"}`},
		{name: "server error", status: http.StatusInternalServerError, body: `{"errorCode":"GENERAL"}`, unavailable: true},
		{name: "unauthorized", status: http.StatusUnauthorized, unavailable: true},
		{name: "rate limited", status: http.StatusTooManyRequests, unavailable: true},
		{name: "bad gateway", status: http.StatusBadGateway, unavailable: true},
	}
	for _, tt := range tests {
		t.Run(tt.name+": returned as it is and kept for at most a minute", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newFakeHost("")
				h.respond(tt.status, tt.body, nil)
				c := newTestClient(h)
				ctx := hostCtx(t.Context(), map[string]string{config.OpenFeatureCacheTTL: "3600"})

				_, _, err := send(t, c, ctx, flagURL, evalCtxA)
				require.ErrorIs(t, err, ErrNotCached)
				synctest.Wait()

				time.Sleep(maxFailureTTL - time.Nanosecond)
				status, body, err := send(t, c, ctx, flagURL, evalCtxA)
				require.NoError(t, err)
				require.Equal(t, tt.status, status)
				require.Equal(t, tt.body, body)
				synctest.Wait()
				require.Equal(t, 1, h.count())

				h.respond(http.StatusOK, answerOn, nil)
				time.Sleep(time.Nanosecond)
				_, _, _ = send(t, c, ctx, flagURL, evalCtxA)
				synctest.Wait()
				got, err := evaluate(t, c, ctx, flagURL, evalCtxA)
				require.NoError(t, err)
				require.Equal(t, answerOn, got)
				require.Equal(t, 2, h.count())
			})
		})

		t.Run(tt.name+": after an answer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newFakeHost(answerOn)
				c := newTestClient(h)
				ctx := hostCtx(t.Context(), nil)

				_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
				synctest.Wait()

				h.respond(tt.status, tt.body, nil)
				time.Sleep(defaultCacheTTL)
				_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
				synctest.Wait()

				status, body, err := send(t, c, ctx, flagURL, evalCtxA)
				require.NoError(t, err)
				if tt.unavailable {
					require.Equal(t, http.StatusOK, status, "the previous answer is kept")
					require.Equal(t, answerOn, body)
				} else {
					require.Equal(t, tt.status, status, "the failure replaces the answer")
				}
			})
		})
	}
}

func TestCachingTransportRequestErrors(t *testing.T) {
	tests := []struct {
		name  string
		err   error
		body  string
		delay time.Duration
	}{
		{name: "network error", err: errors.New("connection refused")},
		{name: "timeout", body: answerV2, delay: refreshTimeout + time.Second},
		{name: "response too large", body: strings.Repeat("x", maxResponseBytes+1)},
	}
	for _, tt := range tests {
		t.Run(tt.name+": the error is kept for at most a minute", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newFakeHost(tt.body)
				h.respond(http.StatusOK, tt.body, tt.err)
				h.setDelay(tt.delay)
				c := newTestClient(h)
				ctx := hostCtx(t.Context(), map[string]string{config.OpenFeatureCacheTTL: "3600"})

				_, err := evaluate(t, c, ctx, flagURL, evalCtxA)
				require.ErrorIs(t, err, ErrNotCached)
				// The error is stored when the request ends, which for a
				// timeout is the refresh timeout.
				time.Sleep(min(tt.delay, refreshTimeout))
				synctest.Wait()

				time.Sleep(maxFailureTTL - time.Nanosecond)
				_, err = evaluate(t, c, ctx, flagURL, evalCtxA)
				require.Error(t, err)
				require.NotErrorIs(t, err, ErrNotCached)
				synctest.Wait()
				require.Equal(t, 1, h.count())

				h.respond(http.StatusOK, answerOn, nil)
				h.setDelay(0)
				time.Sleep(time.Nanosecond)
				_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
				synctest.Wait()
				body, err := evaluate(t, c, ctx, flagURL, evalCtxA)
				require.NoError(t, err)
				require.Equal(t, answerOn, body)
				require.Equal(t, 2, h.count())
			})
		})

		t.Run(tt.name+": keeps the previous answer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newFakeHost(answerOn)
				c := newTestClient(h)
				ctx := hostCtx(t.Context(), nil)

				_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
				synctest.Wait()

				h.respond(http.StatusOK, tt.body, tt.err)
				h.setDelay(tt.delay)
				time.Sleep(defaultCacheTTL)
				_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
				time.Sleep(tt.delay)
				synctest.Wait()

				body, err := evaluate(t, c, ctx, flagURL, evalCtxA)
				require.NoError(t, err)
				require.Equal(t, answerOn, body)
				time.Sleep(tt.delay)
				synctest.Wait()
			})
		})
	}

	t.Run("a short host TTL also shortens how long a failure is kept", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost("")
			h.respond(http.StatusOK, "", errors.New("connection refused"))
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), map[string]string{config.OpenFeatureCacheTTL: "5"})

			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			time.Sleep(5 * time.Second)
			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			require.Equal(t, 2, h.count())
		})
	})
}

func TestCachingTransportStale(t *testing.T) {
	t.Run("keeps an answer for at most 10 minutes after it expires, asking again every TTL", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), map[string]string{config.OpenFeatureCacheTTL: "60"})

			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			// The answer expires at 1m and is kept until 11m.
			h.respond(http.StatusServiceUnavailable, "", nil)

			for minute := 1; minute < 11; minute++ {
				time.Sleep(time.Minute)
				body, err := evaluate(t, c, ctx, flagURL, evalCtxA)
				require.NoError(t, err, "minute %d", minute)
				require.Equal(t, answerOn, body, "minute %d", minute)
				synctest.Wait()
				require.Equal(t, 1+minute, h.count(), "one request each minute")
			}

			time.Sleep(time.Minute)
			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			status, _, err := send(t, c, ctx, flagURL, evalCtxA)
			require.NoError(t, err)
			require.Equal(t, http.StatusServiceUnavailable, status, "after 10 minutes the failure is returned")
		})
	})

	t.Run("a new answer starts a new stale window", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), nil)

			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()

			h.respond(http.StatusOK, answerV2, nil)
			time.Sleep(9 * time.Minute)
			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()

			h.respond(http.StatusServiceUnavailable, "", nil)
			time.Sleep(9 * time.Minute)
			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			body, err := evaluate(t, c, ctx, flagURL, evalCtxA)
			require.NoError(t, err)
			require.Equal(t, answerV2, body)
		})
	})

	t.Run("an answer about the flag ends the stale window", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), nil)

			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()

			h.respond(http.StatusServiceUnavailable, "", nil)
			time.Sleep(defaultCacheTTL)
			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()

			h.respond(http.StatusNotFound, `{"errorCode":"FLAG_NOT_FOUND"}`, nil)
			time.Sleep(maxFailureTTL)
			_, _ = evaluate(t, c, ctx, flagURL, evalCtxA)
			synctest.Wait()
			status, _, err := send(t, c, ctx, flagURL, evalCtxA)
			require.NoError(t, err)
			require.Equal(t, http.StatusNotFound, status)
		})
	})
}

func TestCachingTransportRequests(t *testing.T) {
	t.Run("a request without a body is cached", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), nil)

			for range 2 {
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, flagURL, nil)
				require.NoError(t, err)
				resp, err := c.Do(req)
				if err == nil {
					_ = resp.Body.Close()
				}
				synctest.Wait()
			}
			require.Equal(t, []string{""}, h.bodies)
		})
	})

	t.Run("changing the request after RoundTrip does not affect the refresh", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newFakeHost(answerOn)
			h.setDelay(time.Second)
			c := newTestClient(h)
			ctx := hostCtx(t.Context(), nil)

			req, err := http.NewRequestWithContext(ctx, http.MethodPost, flagURL, strings.NewReader(evalCtxA))
			require.NoError(t, err)
			resp, err := c.Transport.RoundTrip(req)
			if resp != nil {
				_ = resp.Body.Close()
			}
			require.ErrorIs(t, err, ErrNotCached)
			req.Header.Set("X-Changed", "yes")
			req.URL.Path = "/changed"

			time.Sleep(time.Second)
			synctest.Wait()
			require.Equal(t, []string{evalCtxA}, h.bodies)
			require.Equal(t, []string{"/ofrep/v1/evaluate/flags/my-flag"}, h.paths)
			body, err := evaluate(t, c, ctx, flagURL, evalCtxA)
			require.NoError(t, err)
			require.Equal(t, answerOn, body)
		})
	})
}

func TestCachingTransportPassThrough(t *testing.T) {
	tests := []struct {
		name, method, url string
	}{
		{name: "bulk evaluation", method: http.MethodPost, url: "http://host/ofrep/v1/evaluate/flags"},
		{name: "other path", method: http.MethodPost, url: "http://host/api/health"},
		{name: "GET on the flag path", method: http.MethodGet, url: flagURL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newFakeHost(answerOn)
			c := newTestClient(h)
			for range 2 {
				req, err := http.NewRequestWithContext(t.Context(), tt.method, tt.url, nil)
				require.NoError(t, err)
				resp, err := c.Do(req)
				require.NoError(t, err)
				_ = resp.Body.Close()
			}
			require.Equal(t, 2, h.count())
		})
	}
}
