package settings

import (
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"

	"github.com/stretchr/testify/require"
)

func TestLookup(t *testing.T) {
	t.Run("a set variable is returned", func(t *testing.T) {
		t.Setenv(env.LogLevel, "info")
		v, ok := Lookup(env.LogLevel)
		require.True(t, ok)
		require.Equal(t, "info", v)
		require.Equal(t, "info", Get(env.LogLevel))
	})

	t.Run("an unset variable is not found", func(t *testing.T) {
		v, ok := Lookup("GF_PLUGIN_SDK_ENV_TEST_UNSET")
		require.False(t, ok)
		require.Empty(t, v)
	})

	t.Run("a set empty variable is found", func(t *testing.T) {
		t.Setenv(env.LogLevel, "")
		v, ok := Lookup(env.LogLevel)
		require.True(t, ok)
		require.Empty(t, v)
	})

	t.Run("the new name wins over the legacy name", func(t *testing.T) {
		t.Setenv(env.JWKSURL, "https://new.example/jwks")
		t.Setenv("GRAFANA_JWKS_URL", "https://old.example/jwks")
		require.Equal(t, "https://new.example/jwks", Get(env.JWKSURL))
	})

	t.Run("the legacy name is read when the new one is empty or unset", func(t *testing.T) {
		t.Setenv("GRAFANA_JWKS_URL", "https://old.example/jwks")
		t.Setenv(env.JWKSURL, "")
		v, ok := Lookup(env.JWKSURL)
		require.True(t, ok)
		require.Equal(t, "https://old.example/jwks", v)
	})

	t.Run("names without a legacy name do not fall back", func(t *testing.T) {
		t.Setenv(env.LogLevel, "")
		require.Empty(t, Get(env.LogLevel))
	})
}
