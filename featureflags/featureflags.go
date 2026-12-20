package featureflags

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/open-feature/go-sdk-contrib/providers/ofrep"
	"github.com/open-feature/go-sdk/openfeature"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
)

// Domain is the OpenFeature domain under which New registers its provider.
// openfeature.NewClient(Domain) returns a client for the same provider, but
// without the hook that New adds; use the client New returns.
const Domain = "grafana-instance"

// DefaultCacheTTL is how long OFREP evaluation results are cached when the
// host gives no caching advice.
const DefaultCacheTTL = 5 * time.Minute

// defaultTimeout bounds each OFREP request, as the OFREP provider does by
// default.
const defaultTimeout = 10 * time.Second

// Option configures New.
type Option func(*options)

type options struct {
	lookup LookupFunc
	client *http.Client
	domain string
}

// WithLookup makes New read the environment through lookup instead of
// the SDK lookup. It is meant for tests.
func WithLookup(lookup LookupFunc) Option {
	return func(o *options) { o.lookup = lookup }
}

// WithHTTPClient makes the OFREP provider send its requests with client, for
// example to authenticate them. Its transport is wrapped with the evaluation
// cache; the client itself is not modified.
func WithHTTPClient(client *http.Client) Option {
	return func(o *options) { o.client = client }
}

// WithDomain registers the provider under domain instead of Domain.
func WithDomain(domain string) Option {
	return func(o *options) { o.domain = domain }
}

// New reads the configuration from the environment, registers a provider for
// it under the OpenFeature domain Domain, and returns a client for that
// domain. It does not touch OpenFeature's default provider, so it leaves a
// plugin's own OpenFeature setup alone. Calling New again replaces the
// domain's provider.
//
// The provider is chosen as LoadConfig describes: the OFREP provider for the
// host's provider URL, the static provider of an explicit toggle list, or the
// OFREP provider for the API server URL. When the
// environment has no feature flag configuration at all, New still succeeds:
// every flag evaluates to the caller's default.
//
// The client adds a hook that sets the evaluation context of every
// evaluation as EvaluationContext does, so callers can pass an empty
// openfeature.EvaluationContext.
//
// New returns an error if the configuration is malformed or does not name one
// source of flags (see LoadConfig), or if the provider cannot be registered.
// Call it at startup, so that such settings stop the plugin before it serves
// requests.
func New(opts ...Option) (*openfeature.Client, error) {
	o := options{domain: Domain}
	for _, opt := range opts {
		opt(&o)
	}

	cfg, err := LoadConfig(o.lookup)
	if err != nil && !errors.Is(err, ErrNotConfigured) {
		return nil, err
	}

	if err := openfeature.SetNamedProviderAndWait(o.domain, NewProvider(cfg, o.client)); err != nil {
		return nil, fmt.Errorf("featureflags: registering the provider: %w", err)
	}
	client := openfeature.NewClient(o.domain)
	client.AddHooks(contextHook{cfg: cfg})
	return client, nil
}

// NewProvider returns the provider for cfg, for plugins that manage
// OpenFeature themselves: the OFREP provider for cfg.URL, sending requests
// with client (if nil, a client with a 10 second timeout and cfg.TLS) and
// caching results for cfg.CacheTTL (DefaultCacheTTL if zero); or, when
// cfg.URL is empty, the static provider of cfg.EnabledToggles.
//
// Pair it with EvaluationContext: the provider does not add the host's
// context attributes itself.
func NewProvider(cfg Config, client *http.Client) openfeature.FeatureProvider {
	if cfg.URL == "" {
		return NewStaticProvider(cfg.EnabledToggles...)
	}

	var c http.Client
	if client != nil {
		c = *client
	} else {
		c.Timeout = defaultTimeout
		if cfg.TLS != nil {
			transport := http.DefaultTransport.(*http.Transport).Clone()
			transport.TLSClientConfig = cfg.TLS.Clone()
			c.Transport = transport
		}
	}
	ttl := cfg.CacheTTL
	if ttl == 0 {
		ttl = DefaultCacheTTL
	}
	c.Transport = newCacheTransport(c.Transport, ttl)
	return ofrep.NewProvider(cfg.URL, ofrep.WithClient(&c))
}

// EvaluationContext returns evalCtx with the host's context attributes and
// the request's namespace:
//
//   - The attributes in cfg.ContextAttrs replace the caller's attributes of
//     the same name. Callers must not override host-asserted attributes.
//   - The targeting key is the request namespace from auth.RequestNamespace,
//     which also replaces the namespace attribute. Without a request
//     namespace, for example in background work that does not call
//     auth.WithRequestNamespace, it is the host's namespace attribute, and
//     only without that the caller's targeting key.
//
// The client returned by New applies it to every evaluation.
func (cfg Config) EvaluationContext(ctx context.Context, evalCtx openfeature.EvaluationContext) openfeature.EvaluationContext {
	attrs := evalCtx.Attributes()
	for k, v := range cfg.ContextAttrs {
		attrs[k] = v
	}
	key := cfg.ContextAttrs["namespace"]
	if ns, err := auth.RequestNamespace(ctx); err == nil {
		key = ns
		attrs["namespace"] = ns
	}
	if key == "" {
		key = evalCtx.TargetingKey()
	}
	return openfeature.NewEvaluationContext(key, attrs)
}

// contextHook applies Config.EvaluationContext before every evaluation. A
// before hook's context takes precedence over the invocation's.
type contextHook struct {
	openfeature.UnimplementedHook
	cfg Config
}

func (h contextHook) Before(ctx context.Context, hc openfeature.HookContext, _ openfeature.HookHints) (*openfeature.EvaluationContext, error) {
	evalCtx := h.cfg.EvaluationContext(ctx, hc.EvaluationContext())
	return &evalCtx, nil
}
