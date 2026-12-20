package featureflags

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
)

var noContext = openfeature.EvaluationContext{}

func newClient(t *testing.T, vars map[string]string, opts ...Option) *openfeature.Client {
	t.Helper()
	opts = append([]Option{WithLookup(lookupFrom(vars)), WithDomain(t.Name())}, opts...)
	client, err := New(opts...)
	require.NoError(t, err)
	return client
}

func TestStaticProvider(t *testing.T) {
	ctx := context.Background()
	client := newClient(t, map[string]string{env.FeatureTogglesEnable: "enabledToggle,other"})

	t.Run("enabled toggles are true", func(t *testing.T) {
		details, err := client.BooleanValueDetails(ctx, "enabledToggle", false, noContext)
		require.NoError(t, err)
		require.True(t, details.Value)
		require.Equal(t, openfeature.StaticReason, details.Reason)
	})

	t.Run("other flags get the caller's default", func(t *testing.T) {
		for _, def := range []bool{false, true} {
			details, err := client.BooleanValueDetails(ctx, "unknownToggle", def, noContext)
			require.NoError(t, err)
			require.Equal(t, def, details.Value)
			require.Equal(t, openfeature.DefaultReason, details.Reason)
		}
		v, err := client.StringValue(ctx, "unknownToggle", "fallback", noContext)
		require.NoError(t, err)
		require.Equal(t, "fallback", v)
		i, err := client.IntValue(ctx, "unknownToggle", 7, noContext)
		require.NoError(t, err)
		require.Equal(t, int64(7), i)
	})

	t.Run("an enabled toggle is not a string", func(t *testing.T) {
		v, err := client.StringValue(ctx, "enabledToggle", "fallback", noContext)
		require.Error(t, err)
		require.Equal(t, "fallback", v)
		require.Contains(t, err.Error(), string(openfeature.TypeMismatchCode))
	})
}

func TestNotConfigured(t *testing.T) {
	client := newClient(t, nil)
	details, err := client.BooleanValueDetails(context.Background(), "anything", true, noContext)
	require.NoError(t, err)
	require.True(t, details.Value)
	require.Equal(t, openfeature.DefaultReason, details.Reason)
}

func TestMalformedConfiguration(t *testing.T) {
	_, err := New(WithLookup(lookupFrom(map[string]string{env.OpenFeatureProviderURL: "http://localhost:3000"})), WithDomain(t.Name()))
	require.ErrorContains(t, err, env.OpenFeatureProviderType)
}

func TestDomain(t *testing.T) {
	before := openfeature.ProviderMetadata()
	client := newClient(t, map[string]string{env.FeatureTogglesEnable: "a"})
	require.Equal(t, t.Name(), client.Metadata().Domain())
	require.Equal(t, "Grafana feature toggles", openfeature.NamedProviderMetadata(t.Name()).Name)
	require.Equal(t, before, openfeature.ProviderMetadata(), "the default provider must not change")
}

// ofrepServer implements the OFREP single-flag evaluation endpoint, which is
// the only one the OFREP provider calls.
type ofrepServer struct {
	*httptest.Server

	mu       sync.Mutex
	requests []ofrepRequest
}

type ofrepRequest struct {
	Flag          string
	Context       map[string]any
	Authorization string
}

func newOFREPServer(t *testing.T, flags map[string]any) *ofrepServer {
	t.Helper()
	s := &ofrepServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flag, ok := strings.CutPrefix(r.URL.Path, "/ofrep/v1/evaluate/flags/")
		if r.Method != http.MethodPost || !ok {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Context map[string]any `json:"context"`
		}
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.requests = append(s.requests, ofrepRequest{Flag: flag, Context: body.Context, Authorization: r.Header.Get("Authorization")})
		s.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		v, ok := flags[flag]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"key": flag, "errorCode": "FLAG_NOT_FOUND"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"key": flag, "value": v, "reason": "TARGETING_MATCH", "variant": "on"})
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *ofrepServer) Requests() []ofrepRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ofrepRequest(nil), s.requests...)
}

func TestOFREPProvider(t *testing.T) {
	server := newOFREPServer(t, map[string]any{"boolFlag": true, "stringFlag": "blue"})
	client := newClient(t, map[string]string{
		env.OpenFeatureProviderType: "ofrep",
		env.OpenFeatureProviderURL:  server.URL,
		env.OpenFeatureCacheTTL:     "60",
		env.OpenFeatureContext:      `{"namespace":"stacks-1","slug":"host-slug"}`,
	})
	ctx, err := auth.WithRequestNamespace(context.Background(), "stacks-7")
	require.NoError(t, err)

	t.Run("it evaluates over OFREP with the request's context", func(t *testing.T) {
		callerCtx := openfeature.NewEvaluationContext("caller-key", map[string]any{"slug": "caller-slug", "plugin": "mine"})
		v, err := client.BooleanValue(ctx, "boolFlag", false, callerCtx)
		require.NoError(t, err)
		require.True(t, v)

		reqs := server.Requests()
		require.Len(t, reqs, 1)
		require.Equal(t, "boolFlag", reqs[0].Flag)
		require.Equal(t, map[string]any{
			"targetingKey": "stacks-7",
			"namespace":    "stacks-7",
			"slug":         "host-slug",
			"plugin":       "mine",
		}, reqs[0].Context)

		s, err := client.StringValue(ctx, "stringFlag", "red", noContext)
		require.NoError(t, err)
		require.Equal(t, "blue", s)
	})

	t.Run("it caches results for the advised TTL", func(t *testing.T) {
		n := len(server.Requests())
		for range 3 {
			v, err := client.StringValue(ctx, "stringFlag", "red", noContext)
			require.NoError(t, err)
			require.Equal(t, "blue", v)
		}
		require.Len(t, server.Requests(), n, "cached evaluations must not reach the server")

		other, err := auth.WithRequestNamespace(context.Background(), "stacks-8")
		require.NoError(t, err)
		_, err = client.StringValue(other, "stringFlag", "red", noContext)
		require.NoError(t, err)
		require.Len(t, server.Requests(), n+1, "another namespace is another evaluation")
	})

	t.Run("an unknown flag is not found", func(t *testing.T) {
		v, err := client.BooleanValue(ctx, "unknownFlag", false, noContext)
		require.Error(t, err)
		require.False(t, v)
		require.Contains(t, err.Error(), string(openfeature.FlagNotFoundCode))
	})

	t.Run("without a request namespace, the host's namespace is the targeting key", func(t *testing.T) {
		_, err := client.BooleanValue(context.Background(), "boolFlag", false, noContext)
		require.NoError(t, err)
		reqs := server.Requests()
		require.Equal(t, "stacks-1", reqs[len(reqs)-1].Context["targetingKey"])
		require.Equal(t, "stacks-1", reqs[len(reqs)-1].Context["namespace"])
	})
}

func TestOFREPProviderHTTPClient(t *testing.T) {
	server := newOFREPServer(t, map[string]any{"boolFlag": true})
	hc := &http.Client{Transport: headerTransport{"Authorization", "Bearer token"}}
	client := newClient(t, map[string]string{
		env.OpenFeatureProviderType: "static",
		env.OpenFeatureProviderURL:  server.URL,
	}, WithHTTPClient(hc))

	v, err := client.BooleanValue(context.Background(), "boolFlag", false, noContext)
	require.NoError(t, err)
	require.True(t, v)
	require.Equal(t, "Bearer token", server.Requests()[0].Authorization)
	require.IsType(t, headerTransport{}, hc.Transport, "the caller's client must not be modified")
}

type headerTransport struct{ key, value string }

func (h headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set(h.key, h.value)
	return http.DefaultTransport.RoundTrip(req)
}

func TestEvaluationContext(t *testing.T) {
	caller := openfeature.NewEvaluationContext("caller-key", map[string]any{"namespace": "caller-ns", "slug": "caller-slug", "extra": 1})

	t.Run("host attributes override the caller's", func(t *testing.T) {
		cfg := Config{ContextAttrs: map[string]string{"namespace": "stacks-1", "slug": "host"}}
		got := cfg.EvaluationContext(context.Background(), caller)
		require.Equal(t, "stacks-1", got.TargetingKey())
		require.Equal(t, map[string]any{"namespace": "stacks-1", "slug": "host", "extra": 1}, got.Attributes())
	})

	t.Run("the request namespace is the targeting key", func(t *testing.T) {
		ctx, err := auth.WithRequestNamespace(context.Background(), "stacks-9")
		require.NoError(t, err)
		cfg := Config{ContextAttrs: map[string]string{"namespace": "stacks-1"}}
		got := cfg.EvaluationContext(ctx, caller)
		require.Equal(t, "stacks-9", got.TargetingKey())
		require.Equal(t, "stacks-9", got.Attribute("namespace"))
	})

	t.Run("without any namespace, the caller's targeting key is kept", func(t *testing.T) {
		got := Config{}.EvaluationContext(context.Background(), caller)
		require.Equal(t, "caller-key", got.TargetingKey())
		require.Equal(t, caller.Attributes(), got.Attributes())
	})
}

func TestCacheTransport(t *testing.T) {
	var calls int
	next := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		status := http.StatusOK
		if strings.HasSuffix(r.URL.Path, "/missing") {
			status = http.StatusNotFound
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(strconv.Itoa(calls)))}, nil
	})
	now := time.Unix(0, 0)
	c := newCacheTransport(next, time.Minute)
	c.now = func() time.Time { return now }

	get := func(path, body, authz string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://ofrep"+path, strings.NewReader(body))
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		resp, err := c.RoundTrip(req)
		require.NoError(t, err)
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, resp.Body.Close())
		require.NoError(t, err)
		return string(b)
	}

	require.Equal(t, "1", get("/flag", "a", ""))
	require.Equal(t, "1", get("/flag", "a", ""), "cached")
	require.Equal(t, "2", get("/flag", "b", ""), "another context")
	require.Equal(t, "3", get("/other", "a", ""), "another flag")
	require.Equal(t, "4", get("/flag", "a", "Bearer x"), "another identity")
	require.Equal(t, "5", get("/missing", "a", ""))
	require.Equal(t, "6", get("/missing", "a", ""), "errors are not cached")

	now = now.Add(time.Minute)
	require.Equal(t, "7", get("/flag", "a", ""), "expired")
	require.Len(t, c.entries, 1, "expired entries are dropped")
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOFREPProviderAPIServer(t *testing.T) {
	flags := map[string]any{"boolFlag": true}

	t.Run("an explicit toggle list is used instead", func(t *testing.T) {
		server := newOFREPServer(t, flags)
		client := newClient(t, map[string]string{
			env.APIAccessRouterURL:   server.URL,
			env.FeatureTogglesEnable: "enabledToggle",
		})
		v, err := client.BooleanValue(context.Background(), "enabledToggle", false, noContext)
		require.NoError(t, err)
		require.True(t, v)
		require.Empty(t, server.Requests())
	})

	t.Run("it evaluates at the API server URL, without credentials", func(t *testing.T) {
		server := newOFREPServer(t, flags)
		client := newClient(t, map[string]string{env.APIAccessRouterURL: server.URL})
		v, err := client.BooleanValue(context.Background(), "boolFlag", false, noContext)
		require.NoError(t, err)
		require.True(t, v)
		reqs := server.Requests()
		require.Len(t, reqs, 1)
		require.Empty(t, reqs[0].Authorization)
	})

	t.Run("it keeps the API server URL's path", func(t *testing.T) {
		server := newOFREPServer(t, flags)
		mux := http.NewServeMux()
		mux.Handle("/grafana/", http.StripPrefix("/grafana", server.Config.Handler))
		sub := httptest.NewServer(mux)
		t.Cleanup(sub.Close)

		client := newClient(t, map[string]string{env.APIAccessRouterURL: sub.URL + "/grafana/"})
		v, err := client.BooleanValue(context.Background(), "boolFlag", false, noContext)
		require.NoError(t, err)
		require.True(t, v)
	})

	t.Run("it trusts the API server's CA file", func(t *testing.T) {
		server := newOFREPServer(t, flags)
		tlsServer := httptest.NewTLSServer(server.Config.Handler)
		t.Cleanup(tlsServer.Close)
		caFile := filepath.Join(t.TempDir(), "ca.pem")
		cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsServer.Certificate().Raw})
		require.NoError(t, os.WriteFile(caFile, cert, 0o600))

		client := newClient(t, map[string]string{
			env.APIAccessRouterURL: tlsServer.URL,
			env.APIAccessCAFile:    caFile,
		})
		v, err := client.BooleanValue(context.Background(), "boolFlag", false, noContext)
		require.NoError(t, err)
		require.True(t, v)

		untrusted := newClient(t, map[string]string{env.APIAccessRouterURL: tlsServer.URL}, WithDomain(t.Name()+"-untrusted"))
		_, err = untrusted.BooleanValue(context.Background(), "boolFlag", false, noContext)
		require.Error(t, err, "without the CA file, the server's certificate is not trusted")
	})
}
