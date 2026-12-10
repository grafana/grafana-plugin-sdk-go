package env

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLookup(t *testing.T) {
	t.Run("a set variable is returned", func(t *testing.T) {
		t.Setenv(LogLevel, "info")
		v, ok := Lookup(LogLevel)
		require.True(t, ok)
		require.Equal(t, "info", v)
		require.Equal(t, "info", Get(LogLevel))
	})

	t.Run("an unset variable is not found", func(t *testing.T) {
		v, ok := Lookup("GF_PLUGIN_SDK_ENV_TEST_UNSET")
		require.False(t, ok)
		require.Empty(t, v)
	})

	t.Run("a set empty variable is found", func(t *testing.T) {
		t.Setenv(LogLevel, "")
		v, ok := Lookup(LogLevel)
		require.True(t, ok)
		require.Empty(t, v)
	})

	t.Run("the new name wins over the legacy name", func(t *testing.T) {
		t.Setenv(JWKSURL, "https://new.example/jwks")
		t.Setenv("GRAFANA_JWKS_URL", "https://old.example/jwks")
		require.Equal(t, "https://new.example/jwks", Get(JWKSURL))
	})

	t.Run("the legacy name is read when the new one is empty or unset", func(t *testing.T) {
		t.Setenv("GRAFANA_JWKS_URL", "https://old.example/jwks")
		t.Setenv(JWKSURL, "")
		v, ok := Lookup(JWKSURL)
		require.True(t, ok)
		require.Equal(t, "https://old.example/jwks", v)
	})

	t.Run("names without a legacy name do not fall back", func(t *testing.T) {
		t.Setenv(LogLevel, "")
		require.Empty(t, Get(LogLevel))
	})
}

func TestStandaloneAddress(t *testing.T) {
	require.Equal(t, "GF_PLUGIN_GRPC_ADDRESS_GRAFANA_TEST_DATASOURCE", StandaloneAddress("grafana-test-datasource"))
}
