package manifest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	validPluginIDs = []string{"example-app", "example-datasource", "org.example-datasource", strings.Repeat("a", 59) + "-app",
		strings.Repeat("a", 52) + "-datasource"}
	invalidPluginIDs = []string{"", "example", "example-panel", "app.grafana.app", "Example-app", "-app", "org..example-app", "org.example-app",
		strings.Repeat("a", 60) + "-app", strings.Repeat("a", 53) + "-datasource"}
)

func TestValidatePluginID(t *testing.T) {
	for _, id := range validPluginIDs {
		require.NoError(t, ValidatePluginID(id), id)
	}
	for _, id := range invalidPluginIDs {
		require.Error(t, ValidatePluginID(id), id)
	}
	require.ErrorContains(t, ValidatePluginID("example-panel"), "must end in -app or -datasource")
	require.ErrorContains(t, ValidatePluginID("Example-app"), "invalid plugin ID")
	require.ErrorContains(t, ValidatePluginID(strings.Repeat("a", 53)+"-datasource"), "longer than 63 characters")
	require.ErrorContains(t, ValidatePluginID("org.example-app"), "must be a DNS label")
}

func TestPluginID(t *testing.T) {
	for _, id := range validPluginIDs {
		require.NoError(t, testPluginManifest(id).Validate(), id)
	}
	for _, id := range invalidPluginIDs {
		require.Error(t, testPluginManifest(id).Validate(), id)
	}
}
