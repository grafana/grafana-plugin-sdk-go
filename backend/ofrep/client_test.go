package ofrep

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
	"github.com/grafana/grafana-plugin-sdk-go/config"
)

const testFlag = "plugin.new-thing"

type recordedRequest struct {
	Method      string
	Path        string
	ContentType string
	Body        map[string]any
}

// fakeHost is an OFREP endpoint whose answer a test can change.
type fakeHost struct {
	server *httptest.Server

	mu       sync.Mutex
	status   int
	body     string
	hold     chan struct{}
	requests []recordedRequest
}

func newFakeHost(t *testing.T) *fakeHost {
	t.Helper()
	h := &fakeHost{status: http.StatusOK, body: boolBody(true)}
	h.server = httptest.NewServer(h)
	t.Cleanup(h.server.Close)
	return h
}

func boolBody(v bool) string {
	return fmt.Sprintf(`{"key":%q,"value":%t,"reason":"STATIC","variant":"v"}`, testFlag, v)
}

func (h *fakeHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)

	h.mu.Lock()
	h.requests = append(h.requests, recordedRequest{
		Method:      r.Method,
		Path:        r.URL.EscapedPath(),
		ContentType: r.Header.Get("Content-Type"),
		Body:        body,
	})
	status, resp, hold := h.status, h.body, h.hold
	h.mu.Unlock()

	if hold != nil {
		select {
		case <-hold:
		case <-r.Context().Done():
			return
		}
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, resp)
}

func (h *fakeHost) respond(status int, body string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.status, h.body = status, body
}

// holdResponses makes the host wait before it answers, until release is called.
func (h *fakeHost) holdResponses(t *testing.T) (release func()) {
	t.Helper()
	hold := make(chan struct{})
	h.mu.Lock()
	h.hold = hold
	h.mu.Unlock()
	release = sync.OnceFunc(func() { close(hold) })
	t.Cleanup(release)
	return release
}

func (h *fakeHost) received() []recordedRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]recordedRequest(nil), h.requests...)
}

func (h *fakeHost) count() int { return len(h.received()) }

func hostContext(t *testing.T, endpoint string, extra map[string]string) context.Context {
	t.Helper()
	cfg := map[string]string{
		config.OpenFeatureProviderURL:  endpoint,
		config.OpenFeatureProviderType: ProviderType,
	}
	maps.Copy(cfg, extra)
	return config.WithGrafanaConfig(t.Context(), config.NewGrafanaCfg(cfg))
}

func newTestClient(opts ...Option) (*Client, *fakeClock) {
	clock := newFakeClock()
	c := NewClient(append([]Option{WithLogger(log.NewNullLogger())}, opts...)...)
	c.cache = newCache(clock.Now)
	return c, clock
}

func pluginCtx(namespace string) backend.PluginContext {
	return backend.PluginContext{Namespace: namespace}
}

func TestIsEnabled(t *testing.T) {
	t.Run("returns false first, then the host's answer once the refresh is done", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, nil)
		c, _ := newTestClient()

		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		c.refreshes.Wait()
		require.True(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		require.True(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		require.Equal(t, 1, host.count())
	})

	t.Run("returns false while the first request is still running", func(t *testing.T) {
		host := newFakeHost(t)
		release := host.holdResponses(t)
		ctx := hostContext(t, host.server.URL, nil)
		c, _ := newTestClient()

		for range 3 {
			require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		}
		release()
		c.refreshes.Wait()
		require.True(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		require.Equal(t, 1, host.count())
	})

	t.Run("a false answer from the host stays false", func(t *testing.T) {
		host := newFakeHost(t)
		host.respond(http.StatusOK, boolBody(false))
		ctx := hostContext(t, host.server.URL, nil)
		c, _ := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
	})

	t.Run("posts the flag and the evaluation context to the OFREP endpoint", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL+"/", map[string]string{
			config.OpenFeatureContext: `{"slug":"mystack","stackId":"1"}`,
		})
		c, _ := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()

		require.Equal(t, []recordedRequest{{
			Method:      http.MethodPost,
			Path:        "/ofrep/v1/evaluate/flags/" + testFlag,
			ContentType: "application/json",
			Body: map[string]any{"context": map[string]any{
				"targetingKey": "stacks-1",
				"namespace":    "stacks-1",
				"slug":         "mystack",
				"stackId":      "1",
			}},
		}}, host.received())
	})

	t.Run("escapes the flag key in the path", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, nil)
		c, _ := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), "a/b c")
		c.refreshes.Wait()

		require.Equal(t, "/ofrep/v1/evaluate/flags/a%2Fb%20c", host.received()[0].Path)
	})

	t.Run("a base URL with a path prefix keeps it", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL+"/grafana/", nil)
		c, _ := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()

		require.Equal(t, "/grafana/ofrep/v1/evaluate/flags/"+testFlag, host.received()[0].Path)
	})

	t.Run("targets the host namespace attribute when the plugin context has none", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, map[string]string{
			config.OpenFeatureContext: `{"namespace":"stacks-2"}`,
		})
		c, _ := newTestClient()

		c.IsEnabled(ctx, backend.PluginContext{}, testFlag)
		c.refreshes.Wait()

		require.Equal(t, map[string]any{"targetingKey": "stacks-2", "namespace": "stacks-2"}, host.received()[0].Body["context"])
	})

	t.Run("host attributes win over the plugin namespace attribute", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, map[string]string{
			config.OpenFeatureContext: `{"namespace":"stacks-9"}`,
		})
		c, _ := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()

		require.Equal(t, map[string]any{"targetingKey": "stacks-1", "namespace": "stacks-9"}, host.received()[0].Body["context"])
	})

	t.Run("sends no targeting key without a namespace", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, nil)
		c, _ := newTestClient()

		c.IsEnabled(ctx, backend.PluginContext{}, testFlag)
		c.refreshes.Wait()

		require.Equal(t, map[string]any{}, host.received()[0].Body["context"])
	})
}

func TestIsEnabledNotConfigured(t *testing.T) {
	host := newFakeHost(t)

	tests := []struct {
		name string
		ctx  context.Context
	}{
		{name: "no config on the context", ctx: t.Context()},
		{name: "no provider URL", ctx: config.WithGrafanaConfig(t.Context(), config.NewGrafanaCfg(map[string]string{}))},
		{
			name: "provider URL without a type",
			ctx: config.WithGrafanaConfig(t.Context(), config.NewGrafanaCfg(map[string]string{
				config.OpenFeatureProviderURL: host.server.URL,
			})),
		},
		{
			name: "malformed host context",
			ctx:  hostContext(t, host.server.URL, map[string]string{config.OpenFeatureContext: "not json"}),
		},
		{
			name: "malformed TTL",
			ctx:  hostContext(t, host.server.URL, map[string]string{config.OpenFeatureCacheTTL: "soon"}),
		},
		{
			name: "provider that needs credentials",
			ctx: config.WithGrafanaConfig(t.Context(), config.NewGrafanaCfg(map[string]string{
				config.OpenFeatureProviderURL:  host.server.URL,
				config.OpenFeatureProviderType: "features-service",
			})),
		},
		{
			name: "static provider",
			ctx: config.WithGrafanaConfig(t.Context(), config.NewGrafanaCfg(map[string]string{
				config.OpenFeatureProviderURL:  host.server.URL,
				config.OpenFeatureProviderType: "static",
			})),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newTestClient()
			require.False(t, c.IsEnabled(tt.ctx, pluginCtx("stacks-1"), testFlag))
			c.refreshes.Wait()
			require.Zero(t, host.count())
		})
	}
}

func TestIsEnabledFailures(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "server error", status: http.StatusInternalServerError, body: `{"errorCode":"GENERAL","errorDetails":"boom"}`},
		{name: "flag not found", status: http.StatusNotFound, body: `{"key":"x","errorCode":"FLAG_NOT_FOUND"}`},
		{name: "unauthorized", status: http.StatusUnauthorized, body: ``},
		{name: "rate limited", status: http.StatusTooManyRequests, body: `{"errorCode":"GENERAL"}`},
		{name: "bad JSON", status: http.StatusOK, body: `{"value": tru`},
		{name: "not JSON", status: http.StatusOK, body: `<html>login</html>`},
		{name: "empty body", status: http.StatusOK, body: ``},
		{name: "value missing", status: http.StatusOK, body: `{"key":"x","reason":"STATIC"}`},
		{name: "value is a string", status: http.StatusOK, body: `{"key":"x","value":"true","reason":"STATIC"}`},
		{name: "value is a number", status: http.StatusOK, body: `{"key":"x","value":1,"reason":"STATIC"}`},
		{name: "value is null", status: http.StatusOK, body: `{"key":"x","value":null,"reason":"STATIC"}`},
		{name: "error reason", status: http.StatusOK, body: `{"key":"x","value":true,"reason":"ERROR"}`},
		{name: "error code with a true value", status: http.StatusOK, body: `{"key":"x","value":true,"errorCode":"PARSE_ERROR"}`},
		{name: "accepted without a body", status: http.StatusNoContent, body: ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			host := newFakeHost(t)
			host.respond(tt.status, tt.body)
			ctx := hostContext(t, host.server.URL, nil)
			c, _ := newTestClient()

			require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
			c.refreshes.Wait()
			require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
			require.Equal(t, 1, host.count())
		})
	}

	t.Run("an unreachable host", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, nil)
		host.server.Close()
		c, _ := newTestClient()

		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		c.refreshes.Wait()
		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
	})

	t.Run("a response that takes longer than the request timeout", func(t *testing.T) {
		host := newFakeHost(t)
		host.holdResponses(t)
		ctx := hostContext(t, host.server.URL, nil)
		c, _ := newTestClient(WithRequestTimeout(20 * time.Millisecond))

		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		c.refreshes.Wait()
		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
	})

	t.Run("a failure after a success turns the flag off", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, map[string]string{config.OpenFeatureCacheTTL: "60"})
		c, clock := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		require.True(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))

		host.respond(http.StatusInternalServerError, `{}`)
		clock.Advance(time.Minute)
		// The expired answer is served while the refresh runs.
		require.True(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		c.refreshes.Wait()
		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
	})

	t.Run("a failed flag is asked for again after at most a minute", func(t *testing.T) {
		host := newFakeHost(t)
		host.respond(http.StatusInternalServerError, `{}`)
		ctx := hostContext(t, host.server.URL, map[string]string{config.OpenFeatureCacheTTL: "3600"})
		c, clock := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		clock.Advance(time.Minute - time.Second)
		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		c.refreshes.Wait()
		require.Equal(t, 1, host.count())

		host.respond(http.StatusOK, boolBody(true))
		clock.Advance(time.Second)
		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		c.refreshes.Wait()
		require.True(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		require.Equal(t, 2, host.count())
	})

	t.Run("a short host TTL also shortens how long a failure is kept", func(t *testing.T) {
		host := newFakeHost(t)
		host.respond(http.StatusInternalServerError, `{}`)
		ctx := hostContext(t, host.server.URL, map[string]string{config.OpenFeatureCacheTTL: "5"})
		c, clock := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		clock.Advance(5 * time.Second)
		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		require.Equal(t, 2, host.count())
	})
}

func TestIsEnabledExpiry(t *testing.T) {
	t.Run("serves the stale answer and refreshes once for many concurrent callers", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, map[string]string{config.OpenFeatureCacheTTL: "30"})
		c, clock := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		require.True(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		require.Equal(t, 1, host.count())

		host.respond(http.StatusOK, boolBody(false))
		release := host.holdResponses(t)
		clock.Advance(30 * time.Second)

		var stale atomic.Int32
		var wg sync.WaitGroup
		for range 64 {
			wg.Go(func() {
				if c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag) {
					stale.Add(1)
				}
			})
		}
		wg.Wait()
		require.Equal(t, int32(64), stale.Load(), "every caller reads the stale answer while the refresh is running")

		release()
		c.refreshes.Wait()
		require.Equal(t, 2, host.count())
		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		require.Equal(t, 2, host.count())
	})

	t.Run("does not refresh before the host TTL has passed", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, map[string]string{config.OpenFeatureCacheTTL: "30"})
		c, clock := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		clock.Advance(30*time.Second - time.Nanosecond)
		require.True(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		c.refreshes.Wait()
		require.Equal(t, 1, host.count())
	})

	t.Run("uses the default TTL when the host advertises none", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, map[string]string{config.OpenFeatureCacheTTL: "0"})
		c, clock := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		clock.Advance(DefaultCacheTTL - time.Nanosecond)
		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		require.Equal(t, 1, host.count())

		clock.Advance(time.Nanosecond)
		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		require.Equal(t, 2, host.count())
	})

	t.Run("WithDefaultCacheTTL changes the default", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, nil)
		c, clock := newTestClient(WithDefaultCacheTTL(10 * time.Second))

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		clock.Advance(10 * time.Second)
		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		require.Equal(t, 2, host.count())
	})

	t.Run("the refresh finishes after the query that started it is cancelled", func(t *testing.T) {
		host := newFakeHost(t)
		release := host.holdResponses(t)
		parent := hostContext(t, host.server.URL, nil)
		ctx, cancel := context.WithCancel(parent)
		c, _ := newTestClient()

		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		cancel()
		release()
		c.refreshes.Wait()
		require.True(t, c.IsEnabled(parent, pluginCtx("stacks-1"), testFlag))
	})

	t.Run("keeps running under the race detector with many keys and callers", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, map[string]string{config.OpenFeatureCacheTTL: "1"})
		c, clock := newTestClient()

		var wg sync.WaitGroup
		for i := range 16 {
			wg.Go(func() {
				for j := range 20 {
					c.IsEnabled(ctx, pluginCtx(fmt.Sprintf("stacks-%d", i%4)), testFlag)
					if j%5 == 0 {
						clock.Advance(500 * time.Millisecond)
					}
				}
			})
		}
		wg.Wait()
		c.refreshes.Wait()
		require.NotZero(t, host.count())
	})
}

func TestIsEnabledKeys(t *testing.T) {
	t.Run("different flags do not share an entry", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, nil)
		c, _ := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), "flag-a")
		c.refreshes.Wait()
		require.True(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), "flag-a"))
		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), "flag-b"))
		c.refreshes.Wait()

		paths := []string{}
		for _, r := range host.received() {
			paths = append(paths, r.Path)
		}
		require.ElementsMatch(t, []string{"/ofrep/v1/evaluate/flags/flag-a", "/ofrep/v1/evaluate/flags/flag-b"}, paths)
	})

	t.Run("different namespaces do not share an entry", func(t *testing.T) {
		host := newFakeHost(t)
		ctx := hostContext(t, host.server.URL, nil)
		c, _ := newTestClient()

		c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		require.True(t, c.IsEnabled(ctx, pluginCtx("stacks-1"), testFlag))
		require.False(t, c.IsEnabled(ctx, pluginCtx("stacks-2"), testFlag))
		c.refreshes.Wait()
		require.True(t, c.IsEnabled(ctx, pluginCtx("stacks-2"), testFlag))

		var targets []any
		for _, r := range host.received() {
			targets = append(targets, r.Body["context"].(map[string]any)["targetingKey"])
		}
		require.ElementsMatch(t, []any{"stacks-1", "stacks-2"}, targets)
	})

	t.Run("different endpoints do not share an entry", func(t *testing.T) {
		on := newFakeHost(t)
		off := newFakeHost(t)
		off.respond(http.StatusOK, boolBody(false))
		onCtx := hostContext(t, on.server.URL, nil)
		offCtx := hostContext(t, off.server.URL, nil)
		c, _ := newTestClient()

		c.IsEnabled(onCtx, pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		require.True(t, c.IsEnabled(onCtx, pluginCtx("stacks-1"), testFlag))
		require.False(t, c.IsEnabled(offCtx, pluginCtx("stacks-1"), testFlag))
		c.refreshes.Wait()
		require.False(t, c.IsEnabled(offCtx, pluginCtx("stacks-1"), testFlag))
		require.True(t, c.IsEnabled(onCtx, pluginCtx("stacks-1"), testFlag))
		require.Equal(t, 1, on.count())
		require.Equal(t, 1, off.count())
	})

	t.Run("the same flag, endpoint and namespace share one entry across calls", func(t *testing.T) {
		host := newFakeHost(t)
		c, _ := newTestClient()

		c.IsEnabled(hostContext(t, host.server.URL, nil), pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		require.True(t, c.IsEnabled(hostContext(t, host.server.URL, map[string]string{config.OpenFeatureContext: `{"slug":"x"}`}), pluginCtx("stacks-1"), testFlag))
		require.Equal(t, 1, host.count())
	})
}

func TestNewClientOptions(t *testing.T) {
	t.Run("ignores invalid values", func(t *testing.T) {
		c := NewClient(WithHTTPClient(nil), WithRequestTimeout(0), WithDefaultCacheTTL(-time.Second), WithLogger(nil))
		require.NotNil(t, c.httpClient)
		require.Equal(t, DefaultRequestTimeout, c.requestTimeout)
		require.Equal(t, DefaultCacheTTL, c.defaultTTL)
		require.NotNil(t, c.logger)
	})

	t.Run("uses the HTTP client it is given", func(t *testing.T) {
		host := newFakeHost(t)
		var used atomic.Bool
		hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			used.Store(true)
			return http.DefaultTransport.RoundTrip(r)
		})}
		c, _ := newTestClient(WithHTTPClient(hc))

		c.IsEnabled(hostContext(t, host.server.URL, nil), pluginCtx("stacks-1"), testFlag)
		c.refreshes.Wait()
		require.True(t, used.Load())
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
