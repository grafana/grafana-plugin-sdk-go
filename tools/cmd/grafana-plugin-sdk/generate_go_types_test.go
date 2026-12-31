package main

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"cuelang.org/go/cue/cuecontext"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/config"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/gotypes"
)

const sampleModule = "github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/gotypes"

// generateSample generates a group whose kinds the gotypes test package declares.
func generateSample(t *testing.T, group string, change func(*config.Config)) (map[string]string, error) {
	t.Helper()
	if wd, err := os.Getwd(); err != nil || filepath.Base(wd) != "gotypes" {
		t.Chdir("../../codegen/gotypes")
	}
	t.Setenv("GOWORK", "off")
	c, err := cuekind.FromCueValue(cuecontext.New().CompileString(`plugin: apis: ` + group))
	require.NoError(t, err)
	parser, err := cuekind.NewParser(c)
	require.NoError(t, err)
	parser.GoTypes = gotypes.Loader(t.Context())
	cfg := testConfig(true)
	cfg.Codegen.BuiltIn = true
	cfg.Codegen.GoModule = sampleModule
	cfg.Codegen.GoModGenPath, cfg.Codegen.GoGenPath = "", "generated"
	if change != nil {
		change(cfg)
	}
	files, err := generateKindsCue(parser, cfg)
	out := make(map[string]string, len(files))
	for _, f := range files {
		out[path.Clean(f.RelativePath)] = string(f.Data)
	}
	return out, err
}

func TestGenerateGoTypesInAnotherPackage(t *testing.T) {
	_, err := generateSample(t, `"sample.grafana.app": {
		versions: v1: goTypes: "./testdata/sample"
		kinds: Gadget: versions: v1: {}
	}`, nil)
	require.ErrorContains(t, err, "testdata/sample does not declare Gadget.DeepCopyObject", "methods cannot be added to another package")
}

// TestGenerateGoTypesTypeScript covers the generators that read a schema as CUE.
func TestGenerateGoTypesTypeScript(t *testing.T) {
	files, err := generateSample(t, `"sample.grafana.app": {
		versions: v1: goTypes: "./testdata/sample"
		kinds: Gadget: versions: v1: searchFields: [{name: "owner", path: "spec.owner", type: "string"}]
	}`, func(cfg *config.Config) { cfg.Codegen.GoEnabled = false })
	require.NoError(t, err)
	spec := files["plugin/src/generated/gadget/v1/types.spec.gen.ts"]
	require.Contains(t, spec, "owner: string;")
	require.Contains(t, spec, `mode?: "fast" | "slow";`)
	require.Contains(t, spec, "parent?: Link;")
	require.Contains(t, files["plugin/src/generated/gadget/v1/types.status.gen.ts"], "conditions?: Condition[];")
}

func TestGenerateGoTypesErrors(t *testing.T) {
	for _, tc := range []struct{ name, group, want string }{
		{"unused", `{versions: v1: goTypes: "./testdata/sample", kinds: Gadget: versions: v1: schema: spec: a: string}`, "every kind has a schema in CUE"},
		{"operator state", `{versions: v1: goTypes: "./testdata/sample", kinds: Gadget: {operatorState: true, versions: v1: {}}}`, "declare the fields in the Go status"},
		{"secure keys", `{versions: v1: goTypes: "./testdata/sample", kinds: Gadget: versions: v1: secure: [{key: "password"}]}`, "secure declares [password] and the Go field Secure has [token]"},
		{"selectable field", `{versions: v1: goTypes: "./testdata/sample", kinds: Gadget: versions: v1: selectableFields: ["spec.parent"]}`, "is not a string, bool, integer or time"},
		{"search field", `{versions: v1: goTypes: "./testdata/sample", kinds: Gadget: versions: v1: searchFields: [{name: "x", path: "spec.missing", type: "string"}]}`, "spec.missing"},
		{"missing", `{versions: v1: goTypes: "./testdata/sample", kinds: Gizmo: versions: v1: {}}`, "declares neither Gizmo nor GizmoSpec"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := generateSample(t, `"sample.grafana.app": `+tc.group, func(cfg *config.Config) {
				if tc.name != "selectable field" {
					cfg.Codegen.GoEnabled = false
				}
			})
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// TestGenerateBuiltIn covers a group that Grafana serves: it has no plugin ID or server, and gets a
// Go manifest with schemas and no plugin.api.json.
func TestGenerateBuiltIn(t *testing.T) {
	const group = `"sample.grafana.app": {versions: v1: {}, kinds: Widget: versions: v1: schema: spec: title: string}`
	files, err := generateSample(t, group, func(cfg *config.Config) { cfg.Codegen.TsEnabled = false })
	require.NoError(t, err)
	require.Contains(t, files["generated/manifestdata/sample_manifest_gen.go"], "rawSchemaWidgetv1")
	require.Contains(t, files, "generated/sample/v1/widget_object_gen.go")
	for name := range files {
		require.False(t, strings.HasSuffix(name, ".json"), name)
		require.NotContains(t, name, "plugin_manifest_gen.go")
	}

	_, err = generateSample(t, group, func(cfg *config.Config) { cfg.Codegen.TypesOnly = true })
	require.ErrorContains(t, err, "set one")
	_, err = generateSample(t, group, func(cfg *config.Config) { cfg.Codegen.BuiltIn = false })
	require.Error(t, err, "a plugin needs an ID")
}
