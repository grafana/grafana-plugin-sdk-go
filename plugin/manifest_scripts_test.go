package plugin

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck"
)

type scriptLogger struct {
	logging.NoOpLogger
	warnings int
}

func (l *scriptLogger) Warn(string, ...any) { l.warnings++ }

func TestManifestScriptDiagnostics(t *testing.T) {
	m := appManifest("example-app")
	g := &m.APIs[0]
	next := g.Versions[0]
	next.Name = "v1"
	g.Versions = append(g.Versions, next)
	k := g.Kinds["Settings"]
	k.Versions[next.Name] = settingsKind()
	script := func(source string) manifest.HookHandler { return manifest.HookHandler{Engine: "risor", Script: source} }
	k.Hooks = manifest.KindHooks{
		Mutation: &manifest.AdmissionHook{Operations: []manifest.AdmissionOperation{"CREATE"}, Default: new(script("bad(")), Versions: map[string]manifest.HookHandler{"v1": script("object")}},
		Validation: []manifest.AdmissionHook{
			{Operations: []manifest.AdmissionOperation{"UPDATE"}, Default: new(script("oldObject.spec.title == object.spec.title"))},
			{Operations: []manifest.AdmissionOperation{"CREATE"}, Versions: map[string]manifest.HookHandler{"v1": script("object")}},
		},
		Conversions: []manifest.ObjectConversion{
			{Engine: "risor", Source: "v0alpha1", Target: "v1", Script: "false"},
			{Engine: "risor", Source: "v1", Target: "v0alpha1", Script: "object"},
		},
	}
	g.Kinds["Settings"] = k
	var raw bytes.Buffer
	require.NoError(t, WritePluginManifest(m, &raw))
	file := filepath.Join(t.TempDir(), "plugin.api.json")
	require.NoError(t, os.WriteFile(file, raw.Bytes(), 0600))

	logger := &scriptLogger{}
	prev := logging.DefaultLogger
	logging.DefaultLogger = logger
	t.Cleanup(func() { logging.DefaultLogger = prev })
	loaded, err := LoadPluginManifest(file)
	require.NoError(t, err)
	require.Zero(t, logger.warnings)
	require.Equal(t, k.Hooks, loaded.APIs[0].Kinds["Settings"].Hooks)
	loaded, err = LoadPluginManifest(file, WithScriptWarnings(manifestcheck.Scripts, nil))
	require.NoError(t, err)
	require.Equal(t, 3, logger.warnings)
	require.Equal(t, k.Hooks, loaded.APIs[0].Kinds["Settings"].Hooks)

	var warnings []error
	report := WithScriptWarnings(manifestcheck.Scripts, func(err error) { warnings = append(warnings, err) })
	loaded, err = ReadPluginManifest(bytes.NewReader(raw.Bytes()), report)
	require.NoError(t, err)
	require.Equal(t, k.Hooks, loaded.APIs[0].Kinds["Settings"].Hooks)
	require.Len(t, warnings, 3)
	for i, path := range []string{"mutation.default", "validation[1].versions.v1", "conversions[0]"} {
		require.ErrorContains(t, warnings[i], `group "example-app" kind "Settings" hooks.`+path+".script")
	}

	strict, err := LoadPluginManifest(file, WithStrictScripts(manifestcheck.Scripts), report, WithPartialRoutes(func(ManifestRouteProblem) { t.Error("unexpected route problem") }))
	require.Empty(t, strict)
	require.ErrorContains(t, err, file)
	for _, problem := range warnings {
		require.ErrorContains(t, err, problem.Error())
	}
	require.Len(t, warnings, 3)
	require.Equal(t, 3, logger.warnings)
}
