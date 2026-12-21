package cuekind

import (
	"bytes"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/conversion"
	"github.com/grafana/grafana-plugin-sdk-go/v3/conversion/conversiontest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
)

func TestConnectionConversions(t *testing.T) {
	source, err := os.ReadFile("testdata/conversions/plugin.cue")
	require.NoError(t, err)
	raw, err := pluginParser(t, string(source)).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	manifest, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	c, err := conversion.New(manifest.APIs[0], nil)
	require.NoError(t, err)

	alpha := conversiontest.Load(t, "testdata/conversions/v1alpha1.json")
	beta := conversiontest.Load(t, "testdata/conversions/v1beta1.json")
	stable := conversiontest.Load(t, "testdata/conversions/v1.json")
	conversiontest.RoundTrip(t, c, alpha, beta, stable)
	// No direct alpha-to-stable rule. Resolve both paths through beta.
	conversiontest.RoundTrip(t, c, alpha, stable)

	next := conversiontest.Load(t, "testdata/conversions/v2.json")
	downgraded := conversiontest.Load(t, "testdata/conversions/v2.json")
	downgraded["apiVersion"] = "example-app/v1"
	conversiontest.Check(t, c, stable, next, downgraded)
	conversiontest.Check(t, c, alpha, next)
	// Zero is an explicit choice. Only an absent retry count gets a default.
	stable["spec"].(map[string]any)["retries"] = int64(0)
	next["spec"].(map[string]any)["retries"] = int64(0)
	conversiontest.Check(t, c, stable, next)

	// Omitting the secure section must not create an empty section on return.
	for _, fixture := range []map[string]any{alpha, beta, stable} {
		delete(fixture, "secure")
	}
	delete(stable["spec"].(map[string]any), "retries")
	conversiontest.RoundTrip(t, c, alpha, beta, stable)
}
