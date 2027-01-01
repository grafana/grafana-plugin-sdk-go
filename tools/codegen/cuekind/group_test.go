package cuekind

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
)

// TestKindGroupAndResource checks the names Grafana stores a kind's objects under. A kind's group
// is a DNS subdomain of at most 128 characters, and its resource has 3 to 40 lowercase letters,
// digits or hyphens and starts with a letter. A data source's group is
// <plugin id>.datasource.grafana.app, and plugin IDs are often longer than a kind and its group
// once allowed together (65 characters).
func TestKindGroupAndResource(t *testing.T) {
	label := strings.Repeat("a", 63)
	widget := func(fields string) string {
		return `kinds: Widget: {` + fields + ` versions: v1: schema: spec: {}}`
	}
	for _, tc := range []struct {
		name, id, group, kinds string
		valid                  bool
	}{
		{name: "long data source", id: "example-very-long-knowledge-graph-datasource", valid: true},
		{name: "longest data source ID", id: strings.Repeat("a", 52) + "-datasource", valid: true},
		// 128 characters: a label of 63, a label of 48, and .ext.grafana.app.
		{name: "longest group", group: label + "." + strings.Repeat("a", 48) + ".ext.grafana.app", kinds: widget(""), valid: true},
		{name: "group too long", group: label + "." + strings.Repeat("a", 49) + ".ext.grafana.app", kinds: widget("")},
		{name: "starts with a digit", group: "1example.ext.grafana.app", kinds: widget(""), valid: true},
		{name: "upper case", group: "Example.ext.grafana.app", kinds: widget("")},
		{name: "empty label", group: "example..ext.grafana.app", kinds: widget("")},
		{name: "leading hyphen", group: "-example.ext.grafana.app", kinds: widget("")},
		{name: "shortest resource", kinds: widget(`resource: "abc",`), valid: true},
		{name: "longest resource", kinds: widget(`resource: "` + strings.Repeat("a", 40) + `",`), valid: true},
		{name: "resource too short", kinds: widget(`resource: "ab",`)},
		{name: "resource too long", kinds: widget(`resource: "` + strings.Repeat("a", 41) + `",`)},
		{name: "resource starts with a digit", kinds: widget(`resource: "1widgets",`)},
		{name: "default resource too long", kinds: `kinds: W` + strings.Repeat("a", 39) + `: versions: v1: schema: spec: {}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var source string
			if tc.id != "" {
				source = fmt.Sprintf(`plugin: {id: %q, server: true, apis: {%q: {versions: v0alpha1: {}, kinds: DataSource: versions: v0alpha1: {query: {}, health: {}}}}}`,
					tc.id, tc.id+".datasource.grafana.app")
			} else {
				group := tc.group
				if group == "" {
					group = "example.ext.grafana.app"
				}
				source = fmt.Sprintf(`plugin: {id: "sample-app", server: true, apis: {%q: {versions: v1: {}, %s}, %s}}`, group, tc.kinds, settingsAPICue("sample-app"))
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
			_, err = ResourceGenerator("example.com/plugin", "pkg/apis", false).Generate(apis...)
			require.NoError(t, err)
		})
	}
}
