package app

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPluginID(t *testing.T) {
	for _, id := range []string{"example-app", "example-datasource", "org.example-app", strings.Repeat("a", 249) + "-app"} {
		require.NoError(t, (PluginManifest{ID: id}).Validate(), id)
	}
	for _, id := range []string{"", "example", "example-panel", "app.grafana.app", "Example-app", "-app", "org..example-app", strings.Repeat("a", 250) + "-app"} {
		require.Error(t, (PluginManifest{ID: id}).Validate(), id)
	}
}
