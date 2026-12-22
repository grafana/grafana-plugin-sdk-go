package migrate

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
)

// multiVersionApp writes an app-sdk app whose Widget lists different admission operations in
// its two versions, and whose Gizmo lists the same ones, and returns its root.
func multiVersionApp(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"plugin.json":              `{"id": "multi-app", "name": "Multi", "backend": true}`,
		"kinds/cue.mod/module.cue": "module: \"example.com/multi/kinds\"\nlanguage: version: \"v0.11.0\"\n",
		"kinds/config.cue":         "package kinds\n\nconfig: {\n\tcodegen: {\n\t\tgoEnabled: false\n\t}\n}\n",
		"kinds/manifest.cue":       manifestCUE,
	}
	for name, data := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o750))
		require.NoError(t, os.WriteFile(file, []byte(data), 0o600))
	}
	return root
}

const manifestCUE = `package kinds

manifest: {
	appName:       "multi-app"
	groupOverride: "multi.ext.grafana.app"
	versions: {
		"v1": {kinds: [widgetv1, gizmov1]}
		"v2": {kinds: [widgetv2, gizmov2]}
	}
}

widgetv1: {
	kind: "Widget"
	validation: operations: ["create", "update"]
	mutation: operations: ["create"]
	schema: spec: name: string
}

widgetv2: {
	kind: "Widget"
	validation: operations: ["create"]
	mutation: operations: ["*"]
	schema: spec: name: string
}

gizmov1: {
	kind: "Gizmo"
	validation: operations: ["create"]
	schema: spec: size: int
}

gizmov2: {
	kind: "Gizmo"
	validation: operations: ["CREATE"]
	schema: spec: size: int
}
`

// conversionsCUE declares the conversions that a kind with two versions needs.
const conversionsCUE = `package kinds

plugin: apis: "multi.ext.grafana.app": kinds: [_]: hooks: conversions: source: {
	v1: target: v2: engine: "noop"
	v2: target: v1: engine: "noop"
}
`

// TestAdmissionOperationsAcrossVersions checks that a kind's hook declares the operations of
// all its versions, and that a kind whose versions list different ones is flagged.
func TestAdmissionOperationsAcrossVersions(t *testing.T) {
	root := multiVersionApp(t)

	mismatches := admissionMismatches(root, "kinds")
	require.Len(t, mismatches, 2, "Gizmo lists the same operations in each version")
	validation, mutation := mismatches[0], mismatches[1]
	if validation.hook != "validation" {
		validation, mutation = mutation, validation
	}
	require.Equal(t, "Widget", validation.kind)
	require.Equal(t, []string{"CREATE", "UPDATE"}, validation.union)
	require.Equal(t, "v1: CREATE, UPDATE; v2: CREATE", validation.listed())
	require.Equal(t, Pos{File: "kinds/manifest.cue", Line: 14}, validation.versions[0].pos)
	require.Contains(t, validation.note(), "declare a validation rule for each version")
	require.Equal(t, []string{"*"}, mutation.union)
	require.NotContains(t, mutation.note(), "rule for each version")

	p, err := scanProject(root, guideBase)
	require.NoError(t, err)
	var flagged []Finding
	for _, f := range p.findings {
		if f.Name == "Admission operations that differ between versions" {
			flagged = append(flagged, f)
		}
	}
	require.Len(t, flagged, 2)

	written, marked, err := writePluginCUE(root, p)
	require.NoError(t, err)
	require.Equal(t, "kinds/plugin.cue", written)
	// The two hooks, and the settings schema.
	require.Equal(t, 3, marked)
	data, err := os.ReadFile(filepath.Join(root, "kinds", "plugin.cue")) // #nosec G304 -- a file of this test
	require.NoError(t, err)
	require.Equal(t, 2, strings.Count(string(data), todoMarker+"`Widget` lists different"), string(data))
	// The conversions that a kind with two versions needs, which the app adds after migrate.
	require.NoError(t, os.WriteFile(filepath.Join(root, "kinds", "conversions.cue"), []byte(conversionsCUE), 0o600))

	source, err := cuekind.LoadCue(os.DirFS(filepath.Join(root, "kinds")))
	require.NoError(t, err)
	parser, err := cuekind.NewParser(source)
	require.NoError(t, err)
	raw, err := parser.PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	m, err := manifestio.Read(bytes.NewReader(raw))
	require.NoError(t, err)
	var group manifest.GroupDefinition
	for _, api := range m.APIs {
		if api.Group == "multi.ext.grafana.app" {
			group = api
		}
	}
	widget := group.Kinds["Widget"]
	require.Len(t, widget.Hooks.Validation, 1)
	require.ElementsMatch(t, []manifest.AdmissionOperation{"CREATE", "UPDATE"}, widget.Hooks.Validation[0].Operations)
	require.Equal(t, "plugin", widget.Hooks.Validation[0].Versions["v1"].Engine)
	require.Equal(t, "plugin", widget.Hooks.Validation[0].Versions["v2"].Engine)
	require.Equal(t, []manifest.AdmissionOperation{"*"}, widget.Hooks.Mutation.Operations)
	gizmo := group.Kinds["Gizmo"]
	require.Equal(t, []manifest.AdmissionOperation{"CREATE"}, gizmo.Hooks.Validation[0].Operations)
}

func TestOperations(t *testing.T) {
	require.Equal(t, []string{"CREATE", "UPDATE", "DELETE"}, operations([]string{"delete", "update", "create", "UPDATE"}))
	require.Equal(t, []string{"*"}, operations([]string{"create", "*"}))
}
