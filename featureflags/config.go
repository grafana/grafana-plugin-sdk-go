package featureflags

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
)

// ErrNotConfigured is returned by LoadConfig when the environment sets none of
// the env.OpenFeature* variables or env.FeatureTogglesEnable: the process was not started by a Grafana that passes
// feature flag configuration, or one that has nothing to pass. A more recent
// version of Grafana may be required. New does not fail in this case.
var ErrNotConfigured = errors.New("featureflags: no feature flag configuration in the environment")

// Config is the feature flag configuration that the Grafana instance hosting
// the plugin passes in the process environment.
type Config struct {
	// ProviderType is the kind of endpoint URL points at, such as "static",
	// "features-service" or "ofrep". Unknown values are kept as they are. It
	// is empty when URL is the API server's.
	ProviderType string
	// URL is the OFREP base URL: env.OpenFeatureProviderURL or, when that is
	// not set, the API server's root URL (env.APIAccessRouterURL), where
	// Grafana serves /ofrep/v1 without authentication. When it is empty,
	// flags are evaluated from EnabledToggles.
	URL string
	// TLS is the TLS configuration for URL when it is the API server's, built
	// from env.APIAccessCAFile and env.APIAccessInsecureTLS as the API client
	// builds it. It is nil otherwise, and requests use Go's defaults.
	TLS *tls.Config
	// CacheTTL is the host's advisory TTL for caching evaluation results.
	// Zero means the host gave no caching advice.
	CacheTTL time.Duration
	// ContextAttrs are host-owned evaluation context attributes. They are
	// merged into every evaluation context and override the caller's.
	ContextAttrs map[string]string
	// EnabledToggles are the feature toggles enabled on the instance.
	EnabledToggles []string
}

// LookupFunc looks up an environment variable, like env.Lookup.
type LookupFunc func(key string) (string, bool)

// LoadConfig reads the feature flag configuration from the environment
// variables above, using lookup, or env.Lookup if lookup is nil.
//
// When env.OpenFeatureProviderURL is not set, flags are evaluated over OFREP
// at the API server's root URL, env.APIAccessRouterURL, if it is set.
//
// It returns an error wrapping ErrNotConfigured, and a zero Config, when none
// of the variables is set. Any other error means the host sent malformed
// configuration, for example a provider URL without a provider type.
func LoadConfig(lookup LookupFunc) (Config, error) {
	if lookup == nil {
		lookup = env.Lookup
	}

	var cfg Config
	found := false
	get := func(key string) string {
		v, ok := lookup(key)
		found = found || ok
		return v
	}

	cfg.URL = get(env.OpenFeatureProviderURL)
	cfg.ProviderType = get(env.OpenFeatureProviderType)
	ttl := get(env.OpenFeatureCacheTTL)
	attrs := get(env.OpenFeatureContext)
	toggles := get(env.FeatureTogglesEnable)
	fromAPIServer := false
	if cfg.URL == "" {
		if apiURL, _ := lookup(env.APIAccessRouterURL); apiURL != "" {
			cfg.URL, fromAPIServer = apiURL, true
			found = true
		}
	}
	if !found {
		return Config{}, fmt.Errorf("%w: neither GF_INSTANCE_OPENFEATURE_* nor %s is set", ErrNotConfigured, env.FeatureTogglesEnable)
	}

	if cfg.URL != "" && cfg.ProviderType == "" && !fromAPIServer {
		return Config{}, fmt.Errorf("featureflags: %s is empty or not set although %s is set", env.OpenFeatureProviderType, env.OpenFeatureProviderURL)
	}

	var err error
	if cfg.CacheTTL, err = parseCacheTTL(ttl); err != nil {
		return Config{}, err
	}

	if fromAPIServer {
		caFile, _ := lookup(env.APIAccessCAFile)
		insecure, _ := lookup(env.APIAccessInsecureTLS)
		if cfg.TLS, err = apiServerTLS(caFile, insecure == "true"); err != nil {
			return Config{}, err
		}
	}

	if attrs != "" {
		if err := json.Unmarshal([]byte(attrs), &cfg.ContextAttrs); err != nil {
			return Config{}, fmt.Errorf("featureflags: parsing %s, value must be a JSON object of string attributes: %w", env.OpenFeatureContext, err)
		}
	}

	if toggles != "" {
		// Names are not trimmed, and empty names are kept.
		cfg.EnabledToggles = strings.Split(toggles, ",")
	}
	return cfg, nil
}

// apiServerTLS returns the TLS configuration for the API server: the system
// roots plus the certificates in caFile, if set, and no certificate checks if
// insecureSkipVerify is set, for local development.
func apiServerTLS(caFile string, insecureSkipVerify bool) (*tls.Config, error) {
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pem, err := os.ReadFile(caFile) //nolint:gosec // set by the deployment
		if err != nil {
			return nil, fmt.Errorf("featureflags: reading %s: %w", env.APIAccessCAFile, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("featureflags: %s %s has no certificates", env.APIAccessCAFile, caFile)
		}
		tlsConfig.RootCAs = pool
	}
	tlsConfig.InsecureSkipVerify = insecureSkipVerify //nolint:gosec // for local development
	return tlsConfig, nil
}

func parseCacheTTL(v string) (time.Duration, error) {
	if v == "" {
		return 0, nil
	}
	secs, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("featureflags: parsing %s, value must be an integer number of seconds: %w", env.OpenFeatureCacheTTL, err)
	}
	if secs < 0 {
		return 0, fmt.Errorf("featureflags: parsing %s, value must be a non-negative integer number of seconds", env.OpenFeatureCacheTTL)
	}
	if secs > math.MaxInt64/int64(time.Second) {
		return 0, fmt.Errorf("featureflags: parsing %s, value %d seconds does not fit in a time.Duration", env.OpenFeatureCacheTTL, secs)
	}
	return time.Duration(secs) * time.Second, nil
}
