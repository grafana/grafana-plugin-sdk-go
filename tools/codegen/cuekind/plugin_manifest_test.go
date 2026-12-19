package cuekind

import (
	"bytes"
	"strings"
	"testing"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"

	"cuelang.org/go/cue/cuecontext"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
)

const samplePlugin = `plugin: {
	id: "sample"
	server: true
	apis: {"sample.ext.grafana.app": {v1: kinds: []}}
	runnable: [{target: "watcher", description: "Observe upstream changes."}]
}`

func pluginParser(t *testing.T, source string) *Parser {
	t.Helper()
	c, err := FromCueValue(cuecontext.New().CompileString(source))
	require.NoError(t, err)
	p, err := NewParser(c, true)
	require.NoError(t, err)
	return p
}

func TestPluginManifestGeneration(t *testing.T) {
	p := pluginParser(t, samplePlugin)
	apis, err := p.PluginManifestParser().Parse()
	require.NoError(t, err)
	require.Len(t, apis, 1)
	raw, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, "sample", manifest.ID)
	require.True(t, manifest.Server)
	require.Equal(t, []sdkapp.Runnable{{Target: "watcher", Description: "Observe upstream changes."}}, manifest.Runnables)
	require.Len(t, manifest.APIs, 1)
	require.Equal(t, "sample.ext.grafana.app", manifest.APIs[0].Group)
	require.Contains(t, string(raw), `"kind": "PluginManifest"`)
	require.Contains(t, string(raw), `"apiVersion": "app.grafana.app/v1alpha1"`)
	require.Contains(t, string(raw), `"kind": "GroupDefinition"`)
	require.Contains(t, string(raw), `"apiVersion": "app.grafana.app/v1alpha1"`)
}

func TestPluginManifestRejectsInvalidRoots(t *testing.T) {
	tests := map[string]string{
		"array":              strings.Replace(samplePlugin, `apis: {"sample.ext.grafana.app": {v1: kinds: []}}`, `apis: [{appName: "sample", versions: v1: kinds: []}]`, 1),
		"group conflict":     strings.Replace(samplePlugin, `{v1: kinds: []}`, `{appName: "sample", groupOverride: "other.ext.grafana.app", versions: v1: kinds: []}`, 1),
		"old root":           `plugin: {appName: "sample", versions: v1: kinds: []}`,
		"wire envelope":      `plugin: {apiVersion: "app.grafana.app/v1alpha1", kind: "PluginManifest", spec: {id: "sample", server: true, apis: []}}`,
		"missing server":     strings.Replace(samplePlugin, "server: true", "", 1),
		"missing APIs":       strings.Replace(samplePlugin, `apis: {"sample.ext.grafana.app": {v1: kinds: []}}`, "", 1),
		"unknown property":   strings.Replace(samplePlugin, "server: true", "server: true, typo: true", 1),
		"invalid runnable":   strings.Replace(samplePlugin, "watcher", "../watcher", 1),
		"duplicate runnable": strings.Replace(samplePlugin, `target: "watcher", description: "Observe upstream changes."`, `target: "watcher"}, {target: "watcher"`, 1),
		"unsafe API":         strings.Replace(samplePlugin, "sample.ext.grafana.app", "../sample.ext.grafana.app", 1),
		"unowned API":        strings.Replace(samplePlugin, "sample.ext.grafana.app", "foreign.example.com", 1),
	}
	for name, source := range tests {
		t.Run(name, func(t *testing.T) {
			p := pluginParser(t, source)
			_, err := p.PluginManifestParser().Parse()
			require.Error(t, err)
			_, err = p.PluginManifestJSON("plugin", true)
			require.Error(t, err)
		})
	}
}

func TestPluginAPIMapOrdering(t *testing.T) {
	first := `plugin: {id: "sample", server: true, apis: {
		"zulu.ext.grafana.app": {v1: kinds: []}
		"alpha.ext.grafana.app": {v1: kinds: []}
	}}`
	second := `plugin: {id: "sample", server: true, apis: {
		"alpha.ext.grafana.app": {v1: kinds: []}
		"zulu.ext.grafana.app": {v1: kinds: []}
	}}`
	raw, err := pluginParser(t, first).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	reordered, err := pluginParser(t, second).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	require.Equal(t, string(raw), string(reordered))
	manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Len(t, manifest.APIs, 2)
	require.Equal(t, "alpha.ext.grafana.app", manifest.APIs[0].Group)
	require.Equal(t, "zulu.ext.grafana.app", manifest.APIs[1].Group)
}

func TestPluginIDAPIMapKey(t *testing.T) {
	p := pluginParser(t, strings.Replace(samplePlugin, "sample.ext.grafana.app", "sample", 1))
	raw, err := p.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, "sample", manifest.APIs[0].Group)
}

func TestPreferredVersionMarker(t *testing.T) {
	for _, tc := range []struct {
		name, versions, want, errorText string
	}{
		{name: "marked", versions: "v1: {kinds: []} & preferredVersion, v2: {kinds: []}", want: "v1"},
		{name: "fallback", versions: "v1: {kinds: []}, v2: {kinds: []}", want: "v2"},
		{name: "false", versions: "v1: {kinds: [], preferred: false}, v2: {kinds: []}", want: "v2"},
		{name: "multiple", versions: "v2: {kinds: []} & preferredVersion, v1: {kinds: []} & preferredVersion", errorText: "multiple versions marked preferred: v1, v2"},
		{name: "invalid", versions: `v1: {kinds: [], preferred: "yes"}`, errorText: "preferred marker must be a concrete boolean"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := `preferredVersion: {preferred: true}
			plugin: {id: "sample", server: true, apis: {
				"sample.ext.grafana.app": {` + tc.versions + `}
			}}`
			p := pluginParser(t, source)
			parsed, err := p.PluginManifestParser().Parse()
			if tc.errorText != "" {
				require.ErrorContains(t, err, tc.errorText)
				_, err = p.PluginManifestJSON("plugin", true)
				require.ErrorContains(t, err, tc.errorText)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, parsed[0].Properties().PreferredVersion)
			raw, err := p.PluginManifestJSON("plugin", true)
			require.NoError(t, err)
			manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
			require.NoError(t, err)
			require.Equal(t, tc.want, manifest.APIs[0].PreferredVersion)
			require.NotContains(t, string(raw), `"preferred":`)
		})
	}
}

func TestPreferredVersionMarkerScope(t *testing.T) {
	p := pluginParser(t, `preferredVersion: {preferred: true}
	plugin: {id: "sample", server: true, apis: {
		"first.ext.grafana.app": {v1: {kinds: []} & preferredVersion}
		"second.ext.grafana.app": {v2: {kinds: []} & preferredVersion}
	}}`)
	apis, err := p.PluginManifestParser().Parse()
	require.NoError(t, err)
	require.Equal(t, "v1", apis[0].Properties().PreferredVersion)
	require.Equal(t, "v2", apis[1].Properties().PreferredVersion)
}

func TestPreferredVersionMarkerConflict(t *testing.T) {
	for _, explicit := range []string{"v1", "v2"} {
		p := pluginParser(t, `plugin: {id: "sample", server: true, apis: {
			"sample.ext.grafana.app": {
				preferredVersion: "`+explicit+`"
				versions: {
					v1: {kinds: [], preferred: true}
					v2: {kinds: []}
				}
			}
		}}`)
		_, err := p.PluginManifestParser().Parse()
		if explicit == "v1" {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, "preferred version marker conflicts with preferredVersion")
		}
	}
}

func TestVersionRewrite(t *testing.T) {
	for _, target := range []string{"v1alpha1", `"v1alpha1"`} {
		p := pluginParser(t, `plugin: {id: "sample", server: true, apis: {
			"sample.ext.grafana.app": {
				v1alpha1: {kinds: []}
				v0alpha1: {rewrite: `+target+`}
			}
		}}`)
		parsed, err := p.PluginManifestParser().Parse()
		require.NoError(t, err)
		require.Len(t, parsed[0].Versions(), 1, "aliases must not reach type generators")
		raw, err := p.PluginManifestJSON("plugin", true)
		require.NoError(t, err)
		manifest, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
		require.NoError(t, err)
		require.Len(t, manifest.APIs[0].Versions, 2)
		require.Equal(t, "v1alpha1", manifest.APIs[0].Versions[0].Rewrite)
		require.False(t, manifest.APIs[0].Versions[0].Served)
	}
}

func TestInvalidVersionRewrite(t *testing.T) {
	for _, versions := range []string{
		`v1: {kinds: []}, v0: {rewrite: "missing"}`,
		`v1: {kinds: []}, v0: {rewrite: "v0"}`,
		`v1: {kinds: []}, v0: {rewrite: "v1"}, v2: {rewrite: "v0"}`,
		`v0: {rewrite: "v1"}, v1: {rewrite: "v0"}`,
		`v1: {kinds: []}, v0: {rewrite: v1, preferred: true}`,
		`v1: {kinds: []}, v0: {rewrite: v1, kinds: []}`,
		`v1: {kinds: []}, v0: {rewrite: 123}`,
	} {
		t.Run(versions, func(t *testing.T) {
			p := pluginParser(t, `plugin: {id: "sample", server: true, apis: {
				"sample.ext.grafana.app": {`+versions+`}
			}}`)
			_, err := p.PluginManifestParser().Parse()
			require.Error(t, err)
		})
	}
}

func TestPluginAPISharedPrefix(t *testing.T) {
	p := pluginParser(t, `plugin: {id: "sample", server: true, apis: {
  "sample": {v1: kinds: []}
  "sample.extra.ext.grafana.app": {v1: kinds: []}
  "sample.more.ext.grafana.app": {v1: kinds: []}
 }}`)
	apis, err := p.PluginManifestParser().Parse()
	require.NoError(t, err)
	require.Len(t, apis, 3)
	files, err := ManifestGenerator(ManifestGeneratorConfig{Extension: "json"}).Generate(apis...)
	require.NoError(t, err)
	require.Len(t, files, 3)
	names := make(map[string]bool)
	for _, api := range apis {
		require.False(t, names[api.Properties().Group])
		names[api.Properties().Group] = true
	}
}

func TestPluginManifestFieldOrder(t *testing.T) {
	for _, fields := range []string{
		`id: "sample", name: "Example", apis: {"sample": {v1: kinds: []}}, server: true, runnable: [{description: "Watch", target: "watcher"}]`,
		`runnable: [{description: "Watch", target: "watcher"}], server: true, apis: {"sample": {v1: kinds: []}}, name: "Example", id: "sample"`,
	} {
		p := pluginParser(t, "plugin: {"+fields+"}")
		raw, err := p.PluginManifestJSON("plugin", true)
		require.NoError(t, err)
		again, err := p.PluginManifestJSON("plugin", true)
		require.NoError(t, err)
		require.Equal(t, raw, again)
		names := []string{"id", "name", "apis", "server", "runnable"}
		if strings.HasPrefix(fields, "runnable") {
			names = []string{"runnable", "server", "apis", "name", "id"}
		}
		previous := -1
		for _, name := range names {
			index := strings.Index(string(raw), "\n    \""+name+"\":")
			require.Greater(t, index, previous, "%s must follow the preceding CUE field", name)
			previous = index
		}
		require.Less(t, strings.Index(string(raw), `"description":`), strings.Index(string(raw), `"target":`))
	}
}
