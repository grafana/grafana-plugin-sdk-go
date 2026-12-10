package featureflags

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment variables read by LoadConfig and New. Grafana sets them in the
// plugin's process environment.
const (
	// ProviderURLEnv is the base URL of the OFREP-compatible endpoint that the
	// Grafana instance hosting the plugin advertises. The OFREP provider
	// appends /ofrep/v1/evaluate/flags/{key} to it.
	ProviderURLEnv = "GF_INSTANCE_OPENFEATURE_PROVIDER_URL"
	// ProviderTypeEnv is the kind of endpoint ProviderURLEnv points at:
	// "static" (the host Grafana serving its own feature toggle
	// configuration), or "features-service" or "ofrep" (a remote OFREP
	// service). It is required when ProviderURLEnv is set. Unknown values are
	// accepted, so a newer host can advertise a new provider type without
	// breaking older plugins: every type is evaluated over OFREP.
	ProviderTypeEnv = "GF_INSTANCE_OPENFEATURE_PROVIDER_TYPE"
	// CacheTTLEnv is the host's advisory TTL for caching flag evaluation
	// results, as an integer number of seconds so that plugins in any
	// language can parse it. A value of 0, like an absent variable, means the
	// host offers no caching advice and the plugin applies its own default;
	// hosts must not use 0 to demand that caching be disabled.
	CacheTTLEnv = "GF_INSTANCE_OPENFEATURE_CACHE_TTL"
	// ContextEnv is a JSON object of host-owned evaluation context attributes
	// with string values (for example namespace, stackId and slug). Callers
	// must not override them.
	ContextEnv = "GF_INSTANCE_OPENFEATURE_CONTEXT"
	// EnabledTogglesEnv lists the feature toggles enabled on the Grafana
	// instance, comma-separated. Without a provider URL, these are the flags
	// that evaluate to true. It has the same value as config.EnabledFeatures.
	EnabledTogglesEnv = "GF_INSTANCE_FEATURE_TOGGLES_ENABLE"
)

// ErrNotConfigured is returned by LoadConfig when the environment sets none of
// the variables above: the process was not started by a Grafana that passes
// feature flag configuration, or one that has nothing to pass. A more recent
// version of Grafana may be required. New does not fail in this case.
var ErrNotConfigured = errors.New("featureflags: no feature flag configuration in the environment")

// Config is the feature flag configuration that the Grafana instance hosting
// the plugin passes in the process environment.
type Config struct {
	// ProviderType is the kind of endpoint URL points at, such as "static",
	// "features-service" or "ofrep". Unknown values are kept as they are.
	ProviderType string
	// URL is the OFREP base URL. When it is empty, flags are evaluated from
	// EnabledToggles.
	URL string
	// CacheTTL is the host's advisory TTL for caching evaluation results.
	// Zero means the host gave no caching advice.
	CacheTTL time.Duration
	// ContextAttrs are host-owned evaluation context attributes. They are
	// merged into every evaluation context and override the caller's.
	ContextAttrs map[string]string
	// EnabledToggles are the feature toggles enabled on the instance.
	EnabledToggles []string
}

// LookupFunc looks up an environment variable, like os.LookupEnv.
type LookupFunc func(key string) (string, bool)

// LoadConfig reads the feature flag configuration from the environment
// variables above, using lookup, or os.LookupEnv if lookup is nil.
//
// It returns an error wrapping ErrNotConfigured, and a zero Config, when none
// of the variables is set. Any other error means the host sent malformed
// configuration, for example a provider URL without a provider type.
func LoadConfig(lookup LookupFunc) (Config, error) {
	if lookup == nil {
		lookup = os.LookupEnv
	}

	var cfg Config
	found := false
	get := func(key string) string {
		v, ok := lookup(key)
		found = found || ok
		return v
	}

	cfg.URL = get(ProviderURLEnv)
	cfg.ProviderType = get(ProviderTypeEnv)
	ttl := get(CacheTTLEnv)
	attrs := get(ContextEnv)
	toggles := get(EnabledTogglesEnv)
	if !found {
		return Config{}, fmt.Errorf("%w: neither GF_INSTANCE_OPENFEATURE_* nor %s is set", ErrNotConfigured, EnabledTogglesEnv)
	}

	if cfg.URL != "" && cfg.ProviderType == "" {
		return Config{}, fmt.Errorf("featureflags: %s is empty or not set although %s is set", ProviderTypeEnv, ProviderURLEnv)
	}

	var err error
	if cfg.CacheTTL, err = parseCacheTTL(ttl); err != nil {
		return Config{}, err
	}

	if attrs != "" {
		if err := json.Unmarshal([]byte(attrs), &cfg.ContextAttrs); err != nil {
			return Config{}, fmt.Errorf("featureflags: parsing %s, value must be a JSON object of string attributes: %w", ContextEnv, err)
		}
	}

	if toggles != "" {
		// Kept exactly as config.FeatureToggles reads them: names are not
		// trimmed, and empty names are kept.
		cfg.EnabledToggles = strings.Split(toggles, ",")
	}
	return cfg, nil
}

func parseCacheTTL(v string) (time.Duration, error) {
	if v == "" {
		return 0, nil
	}
	secs, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("featureflags: parsing %s, value must be an integer number of seconds: %w", CacheTTLEnv, err)
	}
	if secs < 0 {
		return 0, fmt.Errorf("featureflags: parsing %s, value must be a non-negative integer number of seconds", CacheTTLEnv)
	}
	if secs > math.MaxInt64/int64(time.Second) {
		return 0, fmt.Errorf("featureflags: parsing %s, value %d seconds does not fit in a time.Duration", CacheTTLEnv, secs)
	}
	return time.Duration(secs) * time.Second, nil
}
