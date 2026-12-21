package manifest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	validPluginIDs   = []string{"example-app", "example-datasource", "org.example-app", strings.Repeat("a", 249) + "-app"}
	invalidPluginIDs = []string{"", "example", "example-panel", "app.grafana.app", "Example-app", "-app", "org..example-app", strings.Repeat("a", 250) + "-app"}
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
}

func TestPluginID(t *testing.T) {
	for _, id := range validPluginIDs {
		require.NoError(t, testPluginManifest(id).Validate(), id)
	}
	for _, id := range invalidPluginIDs {
		require.Error(t, testPluginManifest(id).Validate(), id)
	}
}
