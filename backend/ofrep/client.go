// Package ofrep evaluates boolean feature flags through the OFREP endpoint
// that the Grafana instance hosting a backend plugin advertises.
//
// The endpoint URL, the cache TTL and the evaluation context come from
// [config.OpenFeatureConfig], which is read from the context of the request
// being handled. A [Client] keeps each answer for the host's TTL and refreshes
// it in the background, so a query never waits for the endpoint.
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
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
	"github.com/grafana/grafana-plugin-sdk-go/config"
)

const (
	// ProviderType is the OpenFeature provider type the client evaluates
	// flags for. Hosts that advertise any other type, such as one that needs
	// credentials, are not queried and every flag reads as false.
	ProviderType = "ofrep"

	// DefaultCacheTTL is how long an answer is kept when the host does not
	// advertise a TTL.
	DefaultCacheTTL = time.Minute

	// DefaultRequestTimeout is how long one evaluation request may take.
	DefaultRequestTimeout = 5 * time.Second

	// maxFailureTTL caps how long a failed evaluation is remembered, so a
	// flag that failed once is asked for again soon even when the host TTL is
	// long.
	maxFailureTTL = time.Minute

	maxResponseBytes = 1 << 20

	evaluatePath = "/ofrep/v1/evaluate/flags/"
)

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient sets the HTTP client used for evaluation requests. Use it to
// share the plugin's own transport, middlewares or proxy settings. A request
// timeout set on the client applies in addition to the one from
// WithRequestTimeout.
func WithHTTPClient(c *http.Client) Option {
	return func(client *Client) {
		if c != nil {
			client.httpClient = c
		}
	}
}

// WithRequestTimeout sets how long one evaluation request may take. Values of
// zero or less are ignored.
func WithRequestTimeout(d time.Duration) Option {
	return func(client *Client) {
		if d > 0 {
			client.requestTimeout = d
		}
	}
}

// WithDefaultCacheTTL sets how long an answer is kept when the host does not
// advertise a TTL. Values of zero or less are ignored.
func WithDefaultCacheTTL(d time.Duration) Option {
	return func(client *Client) {
		if d > 0 {
			client.defaultTTL = d
		}
	}
}

// WithLogger sets the logger that failed evaluations are reported to. It
// defaults to log.DefaultLogger.
func WithLogger(l log.Logger) Option {
	return func(client *Client) {
		if l != nil {
			client.logger = l
		}
	}
}

// Client evaluates boolean flags against the host's OFREP endpoint and caches
// the answers. It is safe for concurrent use. Create one per plugin process
// and share it, because the cache lives in the client.
//
// Answers are cached per flag, endpoint and namespace. There is no size limit
// or eviction, so the memory used grows with the number of distinct
// combinations, which for a plugin is the number of flags it reads times the
// number of namespaces it serves.
type Client struct {
	httpClient     *http.Client
	requestTimeout time.Duration
	defaultTTL     time.Duration
	logger         log.Logger
	cache          *cache

	// refreshes tracks the background requests, so tests can wait for them.
	refreshes sync.WaitGroup
}

// NewClient creates a Client.
func NewClient(opts ...Option) *Client {
	c := &Client{
		httpClient:     &http.Client{},
		requestTimeout: DefaultRequestTimeout,
		defaultTTL:     DefaultCacheTTL,
		logger:         log.DefaultLogger,
		cache:          newCache(time.Now),
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// IsEnabled reports whether the boolean flag is on for the plugin context's
// namespace. The endpoint, the TTL and the evaluation context attributes are
// read from the config attached to ctx, as set by config.WithGrafanaConfig on
// every request the SDK hands to a plugin.
//
// It never blocks on the network and never fails. It returns false when the
// host advertises no OFREP endpoint, before the first answer arrives and after
// a failed request. An answer older than the host's TTL is returned once more
// while a single background request replaces it. The request keeps the values
// of ctx but not its cancellation, so it finishes even if the query that
// started it is cancelled.
//
// Answers are cached per flag, endpoint and namespace only. Other context
// attributes the host sends, such as the stack id, are passed along in the
// request but do not get their own cache entry.
func (c *Client) IsEnabled(ctx context.Context, pCtx backend.PluginContext, flag string) bool {
	of, err := config.GrafanaConfigFromContext(ctx).OpenFeature()
	if err != nil {
		if !errors.Is(err, config.ErrOpenFeatureNotConfigured) {
			c.logger.Warn("Reading OpenFeature discovery failed, treating the flag as off", "flag", flag, "error", err)
		}
		return false
	}
	if of.ProviderType != ProviderType {
		return false
	}

	namespace := cmp.Or(pCtx.Namespace, of.ContextAttrs["namespace"])
	key := cacheKey{flag: flag, endpoint: of.URL, namespace: namespace}
	value, refresh := c.cache.lookup(key)
	if !refresh {
		return value
	}

	ttl := cmp.Or(of.CacheTTL, c.defaultTTL)
	evalCtx := evaluationContext(namespace, of.ContextAttrs)
	refreshCtx := context.WithoutCancel(ctx)
	c.refreshes.Go(func() {
		c.refresh(refreshCtx, key, evalCtx, ttl)
	})
	return value
}

// refresh asks the endpoint for the flag and stores what it said. A failure
// stores false, so a flag that stops answering is not left on indefinitely.
func (c *Client) refresh(ctx context.Context, key cacheKey, evalCtx map[string]any, ttl time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, c.requestTimeout)
	defer cancel()

	value, err := c.evaluate(ctx, key.endpoint, key.flag, evalCtx)
	if err != nil {
		c.logger.Warn("Feature flag evaluation failed, treating the flag as off", "flag", key.flag, "error", err)
		c.cache.store(key, false, min(ttl, maxFailureTTL))
		return
	}
	c.cache.store(key, value, ttl)
}

// evaluationContext builds the OFREP context. The namespace is the targeting
// key and also a "namespace" attribute. Attributes the host sets win over it.
func evaluationContext(namespace string, hostAttrs map[string]string) map[string]any {
	evalCtx := make(map[string]any, len(hostAttrs)+2)
	if namespace != "" {
		evalCtx["targetingKey"] = namespace
		evalCtx["namespace"] = namespace
	}
	for k, v := range hostAttrs {
		evalCtx[k] = v
	}
	return evalCtx
}

type evaluateRequest struct {
	Context map[string]any `json:"context"`
}

type evaluateResponse struct {
	Value     json.RawMessage `json:"value"`
	Reason    string          `json:"reason"`
	ErrorCode string          `json:"errorCode"`
}

// evaluate posts to the OFREP single flag evaluation endpoint and returns the
// flag's boolean value.
func (c *Client) evaluate(ctx context.Context, endpoint, flag string, evalCtx map[string]any) (bool, error) {
	body, err := json.Marshal(evaluateRequest{Context: evalCtx})
	if err != nil {
		return false, fmt.Errorf("encoding request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, evaluateURL(endpoint, flag), bytes.NewReader(body))
	if err != nil {
		return false, fmt.Errorf("creating request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("sending request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return false, fmt.Errorf("reading response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, snippet(data))
	}

	var out evaluateResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return false, fmt.Errorf("decoding response: %w", err)
	}
	if out.ErrorCode != "" || out.Reason == "ERROR" {
		return false, fmt.Errorf("evaluation error %q", out.ErrorCode)
	}
	var value bool
	if err := json.Unmarshal(out.Value, &value); err != nil {
		return false, fmt.Errorf("flag value is not a boolean: %w", err)
	}
	return value, nil
}

// evaluateURL joins the OFREP base URL with the evaluation path of one flag.
func evaluateURL(endpoint, flag string) string {
	return strings.TrimRight(endpoint, "/") + evaluatePath + url.PathEscape(flag)
}

// snippet shortens a response body for use in an error message.
func snippet(data []byte) string {
	const limit = 200
	if len(data) > limit {
		data = data[:limit]
	}
	return strings.TrimSpace(string(data))
}
