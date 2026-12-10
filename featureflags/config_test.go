package featureflags

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func env(vars map[string]string) LookupFunc {
	return func(key string) (string, bool) {
		v, ok := vars[key]
		return v, ok
	}
}

func TestLoadConfig(t *testing.T) {
	t.Run("it should read every variable", func(t *testing.T) {
		cfg, err := LoadConfig(env(map[string]string{
			ProviderTypeEnv:   "ofrep",
			ProviderURLEnv:    "http://localhost:3000",
			CacheTTLEnv:       "30",
			ContextEnv:        `{"grafana_version":"12.3.0","namespace":"stacks-123"}`,
			EnabledTogglesEnv: "a,b",
		}))
		require.NoError(t, err)
		require.Equal(t, Config{
			ProviderType:   "ofrep",
			URL:            "http://localhost:3000",
			CacheTTL:       30 * time.Second,
			ContextAttrs:   map[string]string{"grafana_version": "12.3.0", "namespace": "stacks-123"},
			EnabledToggles: []string{"a", "b"},
		}, cfg)
	})

	t.Run("it should not require the cache TTL, context attributes or toggles", func(t *testing.T) {
		cfg, err := LoadConfig(env(map[string]string{
			ProviderTypeEnv: "static",
			ProviderURLEnv:  "http://localhost:3000",
		}))
		require.NoError(t, err)
		require.Equal(t, Config{ProviderType: "static", URL: "http://localhost:3000"}, cfg)
	})

	t.Run("it should read the toggles without a provider", func(t *testing.T) {
		cfg, err := LoadConfig(env(map[string]string{EnabledTogglesEnv: "a,,b "}))
		require.NoError(t, err)
		require.Equal(t, Config{EnabledToggles: []string{"a", "", "b "}}, cfg)
	})

	t.Run("an empty toggle list is configuration", func(t *testing.T) {
		cfg, err := LoadConfig(env(map[string]string{EnabledTogglesEnv: ""}))
		require.NoError(t, err)
		require.Zero(t, cfg)
	})

	t.Run("it should return ErrNotConfigured if nothing is set", func(t *testing.T) {
		cfg, err := LoadConfig(env(nil))
		require.ErrorIs(t, err, ErrNotConfigured)
		require.Zero(t, cfg)
	})

	t.Run("it should read the process environment by default", func(t *testing.T) {
		t.Setenv(EnabledTogglesEnv, "fromEnv")
		cfg, err := LoadConfig(nil)
		require.NoError(t, err)
		require.Equal(t, []string{"fromEnv"}, cfg.EnabledToggles)
	})

	t.Run("it should return an error if the provider type is missing", func(t *testing.T) {
		_, err := LoadConfig(env(map[string]string{ProviderURLEnv: "http://localhost:3000"}))
		require.ErrorContains(t, err, ProviderTypeEnv)
		require.False(t, errors.Is(err, ErrNotConfigured), "a URL without a type is malformed configuration, not absent configuration")
	})

	t.Run("it should keep unknown provider types", func(t *testing.T) {
		cfg, err := LoadConfig(env(map[string]string{
			ProviderTypeEnv: "some-future-provider",
			ProviderURLEnv:  "http://localhost:3000",
		}))
		require.NoError(t, err)
		require.Equal(t, "some-future-provider", cfg.ProviderType)
	})

	t.Run("it should parse the cache TTL", func(t *testing.T) {
		for v, want := range map[string]time.Duration{"": 0, "0": 0, "1": time.Second, "3600": time.Hour} {
			cfg, err := LoadConfig(env(map[string]string{CacheTTLEnv: v}))
			require.NoError(t, err, v)
			require.Equal(t, want, cfg.CacheTTL, v)
		}
	})

	t.Run("it should reject a malformed cache TTL", func(t *testing.T) {
		for v, msg := range map[string]string{
			"30s":         "integer number of seconds",
			"1.5":         "integer number of seconds",
			"-1":          "non-negative",
			"10000000000": "does not fit in a time.Duration",
		} {
			_, err := LoadConfig(env(map[string]string{CacheTTLEnv: v}))
			require.ErrorContains(t, err, msg, v)
		}
	})

	t.Run("it should reject context that is not a JSON object of strings", func(t *testing.T) {
		for _, v := range []string{"not-json", `{"stackId":123}`, `["a","b"]`} {
			_, err := LoadConfig(env(map[string]string{ContextEnv: v}))
			require.ErrorContains(t, err, "JSON object", v)
		}
	})
}
