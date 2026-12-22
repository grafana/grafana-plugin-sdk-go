package cuekind

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
)

// TestKindGroupIsDNSSubdomain checks that a kind's group may be any DNS subdomain, as Kubernetes
// requires. A data source's group is <plugin id>.datasource.grafana.app, and plugin IDs are often
// longer than a kind and its group once allowed together (65 characters).
func TestKindGroupIsDNSSubdomain(t *testing.T) {
	label := strings.Repeat("a", 63)
	const widget = `kinds: Widget: versions: v1: schema: spec: {}`
	for _, tc := range []struct {
		name, id, group, kinds string
		valid                  bool
	}{
		{name: "long data source", id: "example-very-long-knowledge-graph-datasource", valid: true},
		{name: "longest data source ID", id: strings.Repeat("a", 52) + "-datasource", valid: true},
		// 253 characters: three labels of 63, a label of 45, and .ext.grafana.app.
		{name: "longest group", group: strings.Repeat(label+".", 3) + strings.Repeat("a", 45) + ".ext.grafana.app", kinds: widget, valid: true},
		{name: "group too long", group: strings.Repeat(label+".", 3) + strings.Repeat("a", 46) + ".ext.grafana.app", kinds: widget},
		{name: "starts with a digit", group: "1example.ext.grafana.app", kinds: widget, valid: true},
		{name: "upper case", group: "Example.ext.grafana.app", kinds: widget},
		{name: "empty label", group: "example..ext.grafana.app", kinds: widget},
		{name: "leading hyphen", group: "-example.ext.grafana.app", kinds: widget},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var source string
			if tc.id != "" {
				source = fmt.Sprintf(`plugin: {id: %q, server: true, apis: {%q: {versions: v0alpha1: {}, kinds: DataSource: versions: v0alpha1: {query: {}, health: {}}}}}`,
					tc.id, tc.id+".datasource.grafana.app")
			} else {
				source = fmt.Sprintf(`plugin: {id: "sample-app", server: true, apis: {%q: {versions: v1: {}, %s}, %s}}`, tc.group, tc.kinds, settingsAPICue("sample-app"))
			}
			p := pluginParser(t, source)
			apis, _, err := p.ParsePlugin(true)
			if !tc.valid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			raw, err := p.PluginManifestJSON("plugin", true)
			require.NoError(t, err)
			_, err = manifestio.Read(bytes.NewReader(raw))
			require.NoError(t, err)
			_, err = ManifestGoGenerator(ManifestGoGeneratorConfig{Package: "manifestdata", IncludeSchemas: true, SkipImportsProcess: true}).Generate(apis...)
			require.NoError(t, err)
			_, err = ResourceGenerator("example.com/plugin", "pkg/apis").Generate(apis...)
			require.NoError(t, err)
		})
	}
}
