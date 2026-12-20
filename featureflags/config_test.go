package featureflags

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
)

func lookupFrom(vars map[string]string) LookupFunc {
	return func(key string) (string, bool) {
		v, ok := vars[key]
		return v, ok
	}
}

func TestLoadConfig(t *testing.T) {
	t.Run("it should read every variable", func(t *testing.T) {
		cfg, err := LoadConfig(lookupFrom(map[string]string{
			env.OpenFeatureProviderType: "ofrep",
			env.OpenFeatureProviderURL:  "http://localhost:3000",
			env.OpenFeatureCacheTTL:     "30",
			env.OpenFeatureContext:      `{"grafana_version":"12.3.0","namespace":"stacks-123"}`,
		}))
		require.NoError(t, err)
		require.Equal(t, Config{
			ProviderType: "ofrep",
			URL:          "http://localhost:3000",
			CacheTTL:     30 * time.Second,
			ContextAttrs: map[string]string{"grafana_version": "12.3.0", "namespace": "stacks-123"},
		}, cfg)
	})

	t.Run("it should not require the cache TTL, context attributes or toggles", func(t *testing.T) {
		cfg, err := LoadConfig(lookupFrom(map[string]string{
			env.OpenFeatureProviderType: "static",
			env.OpenFeatureProviderURL:  "http://localhost:3000",
		}))
		require.NoError(t, err)
		require.Equal(t, Config{ProviderType: "static", URL: "http://localhost:3000"}, cfg)
	})

	t.Run("it should read the toggles without a provider", func(t *testing.T) {
		cfg, err := LoadConfig(lookupFrom(map[string]string{env.FeatureTogglesEnable: "a,,b "}))
		require.NoError(t, err)
		require.Equal(t, Config{EnabledToggles: []string{"a", "", "b "}}, cfg)
	})

	t.Run("an empty toggle list is configuration", func(t *testing.T) {
		cfg, err := LoadConfig(lookupFrom(map[string]string{env.FeatureTogglesEnable: ""}))
		require.NoError(t, err)
		require.Zero(t, cfg)
	})

	t.Run("it should return ErrNotConfigured if nothing is set", func(t *testing.T) {
		cfg, err := LoadConfig(lookupFrom(nil))
		require.ErrorIs(t, err, ErrNotConfigured)
		require.Zero(t, cfg)
	})

	t.Run("it should read the process environment by default", func(t *testing.T) {
		t.Setenv(env.FeatureTogglesEnable, "fromEnv")
		cfg, err := LoadConfig(nil)
		require.NoError(t, err)
		require.Equal(t, []string{"fromEnv"}, cfg.EnabledToggles)
	})

	t.Run("it should return an error if the provider type is missing", func(t *testing.T) {
		_, err := LoadConfig(lookupFrom(map[string]string{env.OpenFeatureProviderURL: "http://localhost:3000"}))
		require.ErrorContains(t, err, env.OpenFeatureProviderType)
		require.False(t, errors.Is(err, ErrNotConfigured), "a URL without a type is malformed configuration, not absent configuration")
	})

	t.Run("it should keep unknown provider types", func(t *testing.T) {
		cfg, err := LoadConfig(lookupFrom(map[string]string{
			env.OpenFeatureProviderType: "some-future-provider",
			env.OpenFeatureProviderURL:  "http://localhost:3000",
		}))
		require.NoError(t, err)
		require.Equal(t, "some-future-provider", cfg.ProviderType)
	})

	t.Run("it should parse the cache TTL", func(t *testing.T) {
		for v, want := range map[string]time.Duration{"": 0, "0": 0, "1": time.Second, "3600": time.Hour} {
			cfg, err := LoadConfig(lookupFrom(map[string]string{env.OpenFeatureCacheTTL: v}))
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
			_, err := LoadConfig(lookupFrom(map[string]string{env.OpenFeatureCacheTTL: v}))
			require.ErrorContains(t, err, msg, v)
		}
	})

	t.Run("it should reject context that is not a JSON object of strings", func(t *testing.T) {
		for _, v := range []string{"not-json", `{"stackId":123}`, `["a","b"]`} {
			_, err := LoadConfig(lookupFrom(map[string]string{env.OpenFeatureContext: v}))
			require.ErrorContains(t, err, "JSON object", v)
		}
	})
}

func TestLoadConfigAPIServer(t *testing.T) {
	t.Run("without a provider URL or toggle list, it should use the API server URL", func(t *testing.T) {
		cfg, err := LoadConfig(lookupFrom(map[string]string{
			env.APIAccessRouterURL:  "https://grafana.example/sub",
			env.OpenFeatureCacheTTL: "30",
		}))
		require.NoError(t, err)
		require.Equal(t, "https://grafana.example/sub", cfg.URL)
		require.Empty(t, cfg.ProviderType)
		require.Equal(t, 30*time.Second, cfg.CacheTTL)
		require.NotNil(t, cfg.TLS)
		require.Nil(t, cfg.TLS.RootCAs)
		require.False(t, cfg.TLS.InsecureSkipVerify)
	})

	t.Run("the API server URL alone is configuration", func(t *testing.T) {
		cfg, err := LoadConfig(lookupFrom(map[string]string{env.APIAccessRouterURL: "http://localhost:3000"}))
		require.NoError(t, err)
		require.Equal(t, "http://localhost:3000", cfg.URL)
	})

	t.Run("an explicit toggle list takes precedence", func(t *testing.T) {
		for _, toggles := range []string{"a,b", ""} {
			cfg, err := LoadConfig(lookupFrom(map[string]string{
				env.APIAccessRouterURL:   "https://grafana.example",
				env.FeatureTogglesEnable: toggles,
			}))
			require.NoError(t, err)
			require.Empty(t, cfg.URL, toggles)
			require.Nil(t, cfg.TLS, toggles)
		}
	})

	t.Run("a provider URL takes precedence", func(t *testing.T) {
		cfg, err := LoadConfig(lookupFrom(map[string]string{
			env.OpenFeatureProviderType: "ofrep",
			env.OpenFeatureProviderURL:  "https://flags.example",
			env.APIAccessRouterURL:      "https://grafana.example",
		}))
		require.NoError(t, err)
		require.Equal(t, "https://flags.example", cfg.URL)
		require.Equal(t, "ofrep", cfg.ProviderType)
		require.Nil(t, cfg.TLS, "the API server's TLS settings are only for the API server")
	})

	t.Run("an empty API server URL is ignored", func(t *testing.T) {
		cfg, err := LoadConfig(lookupFrom(map[string]string{env.APIAccessRouterURL: "", env.FeatureTogglesEnable: "a"}))
		require.NoError(t, err)
		require.Empty(t, cfg.URL)
		require.Nil(t, cfg.TLS)
	})

	t.Run("it should use the API client's TLS settings", func(t *testing.T) {
		cfg, err := LoadConfig(lookupFrom(map[string]string{
			env.APIAccessRouterURL:   "https://localhost:3000",
			env.APIAccessInsecureTLS: "true",
		}))
		require.NoError(t, err)
		require.True(t, cfg.TLS.InsecureSkipVerify)
	})

	t.Run("it should reject a CA file it cannot use", func(t *testing.T) {
		empty := filepath.Join(t.TempDir(), "empty.pem")
		require.NoError(t, os.WriteFile(empty, []byte("no certificates"), 0o600))
		for _, caFile := range []string{filepath.Join(t.TempDir(), "missing.pem"), empty} {
			_, err := LoadConfig(lookupFrom(map[string]string{
				env.APIAccessRouterURL: "https://localhost:3000",
				env.APIAccessCAFile:    caFile,
			}))
			require.ErrorContains(t, err, env.APIAccessCAFile, caFile)
			require.False(t, errors.Is(err, ErrNotConfigured))
		}
	})
}

func TestLoadConfigAmbiguous(t *testing.T) {
	for name, tc := range map[string]struct {
		vars map[string]string
		msg  string
	}{
		"a provider URL without a type": {
			vars: map[string]string{env.OpenFeatureProviderURL: "http://localhost:3000"},
			msg:  env.OpenFeatureProviderType,
		},
		"a provider type without a URL": {
			vars: map[string]string{env.OpenFeatureProviderType: "ofrep", env.APIAccessRouterURL: "http://localhost:3000"},
			msg:  env.OpenFeatureProviderURL,
		},
		"a provider URL and a toggle list": {
			vars: map[string]string{
				env.OpenFeatureProviderType: "ofrep",
				env.OpenFeatureProviderURL:  "http://localhost:3000",
				env.FeatureTogglesEnable:    "a",
			},
			msg: env.FeatureTogglesEnable,
		},
		"a provider URL and an empty toggle list": {
			vars: map[string]string{
				env.OpenFeatureProviderType: "ofrep",
				env.OpenFeatureProviderURL:  "http://localhost:3000",
				env.FeatureTogglesEnable:    "",
			},
			msg: env.FeatureTogglesEnable,
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := LoadConfig(lookupFrom(tc.vars))
			require.ErrorContains(t, err, tc.msg)
			require.False(t, errors.Is(err, ErrNotConfigured), "ambiguous configuration is not absent configuration")
			require.Zero(t, cfg)

			_, err = New(WithLookup(lookupFrom(tc.vars)), WithDomain(t.Name()))
			require.ErrorContains(t, err, tc.msg, "New must fail at startup")
		})
	}
}
