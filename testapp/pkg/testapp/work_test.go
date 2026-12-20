package testapp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

func TestCheckHealthSpans(t *testing.T) {
	spans := recordSpans(t)
	res, err := (&handlers{}).CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: appSettingsObject(`{"endpoint": "https://example.com"}`)}.Build())
	require.NoError(t, err)
	require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, res.GetStatus(), res.GetMessage())
	tree := spanTree(spans.Ended())
	require.Contains(t, tree, "read settings")
	require.Contains(t, tree, "self test")
	require.ElementsMatch(t, []string{"  checksum", "  spectrum"}, tree[len(tree)-2:], "the self test's steps, which run at the same time")

	t.Run("invalid settings skip the self test", func(t *testing.T) {
		spans := recordSpans(t)
		res, err := (&handlers{}).CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: appSettingsObject(`{"retries": -1}`)}.Build())
		require.NoError(t, err)
		require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_ERROR, res.GetStatus())
		require.Equal(t, []string{"read settings"}, spanTree(spans.Ended()))
		require.Equal(t, "settings: endpoint is required", spans.Ended()[0].Status().Description)
	})
}
