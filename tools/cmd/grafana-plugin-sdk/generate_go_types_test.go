package main

import (
	"encoding/json/v2"
	"os"
	"os/exec"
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
	cfg.Codegen.CoreApp = true
	cfg.Codegen.GoModule = sampleModule
	cfg.Codegen.GoModGenPath, cfg.Codegen.GoGenPath = "", "generated"
	if change != nil {
		change(cfg)
	}
	parser.GoGenPath = cfg.Codegen.GoGenPath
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
		{"secure keys", `{versions: v1: goTypes: "./testdata/sample", kinds: Gadget: versions: v1: secure: [{key: "password"}]}`, "the Go field Secure has the secure keys: remove secure"},
		{"selectable field", `{versions: v1: goTypes: "./testdata/sample", kinds: Gadget: versions: v1: selectableFields: ["spec.parent"]}`, "is not a string, bool, integer or time"},
		{"search field", `{versions: v1: goTypes: "./testdata/sample", kinds: Gadget: versions: v1: searchFields: [{name: "x", path: "spec.missing", type: "string"}]}`, "spec.missing"},
		{"no generated package", `{versions: v1: goTypes: true, kinds: Gadget: versions: v1: {}}`, "generated/sample/v1: no such file or directory"},
		{"not true", `{versions: v1: goTypes: false, kinds: Gadget: versions: v1: {}}`, "versions.v1.goTypes"},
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

// TestGenerateCoreApp covers a group that Grafana serves: it has no plugin ID or server, and gets a
// Go manifest with schemas and no plugin.api.json.
func TestGenerateCoreApp(t *testing.T) {
	const group = `"sample.grafana.app": {versions: v1: {}, kinds: Widget: versions: v1: schema: spec: title: string}`
	files, err := generateSample(t, group, func(cfg *config.Config) { cfg.Codegen.TsEnabled = false })
	require.NoError(t, err)
	require.Contains(t, files["generated/manifestdata/sample_manifest_gen.go"], "rawSchemaWidgetv1")
	require.Contains(t, files["generated/manifestdata/sample_manifest_gen.go"], "func Group() sdkmanifest.GroupDefinition")
	require.Contains(t, files, "generated/sample/v1/widget_object_gen.go")
	for name := range files {
		require.False(t, strings.HasSuffix(name, ".json"), name)
		require.NotContains(t, name, "plugin_manifest_gen.go")
	}

	_, err = generateSample(t, group, func(cfg *config.Config) { cfg.Codegen.TypesOnly = true })
	require.ErrorContains(t, err, "set one")
	_, err = generateSample(t, group+`, plugin: {id: "sample-app", roles: {}}`, nil)
	require.ErrorContains(t, err, "plugin declares id, roles, which only plugins have")
	files, err = generateSample(t, group+`, plugin: apis: `+strings.Replace(group, "sample.", "other.", 1), func(cfg *config.Config) { cfg.Codegen.TsEnabled = false })
	require.NoError(t, err)
	require.Contains(t, files["generated/manifestdata/other.grafana.app_manifest_gen.go"], "func GroupOther")
	_, err = generateSample(t, group, func(cfg *config.Config) { cfg.Codegen.CoreApp = false })
	require.Error(t, err, "a plugin needs an ID")
}

const completeGroup = `"gadget.grafana.app": {
	versions: v1: goTypes: true
	kinds: {
		Gadget: versions: v1: {}
		Note: versions: v1: secure: [{key: "token"}]
		Loose: versions: v1: {}
	}
}`

const completeProgram = `package main

import (
	"fmt"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/kube-openapi/pkg/validation/spec"

	v1 "` + sampleModule + `/testdata/complete/gadget/v1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

func check(ok bool, what string) {
	if !ok {
		panic(what)
	}
}

func main() {
	defs := v1.GetOpenAPIDefinitions(func(path string) spec.Ref { return spec.MustCreateRef("#/" + path) })
	for _, name := range []string{
		v1.Gadget{}.OpenAPIModelName(), v1.GadgetList{}.OpenAPIModelName(), v1.GadgetSpec{}.OpenAPIModelName(), v1.GadgetSecure{}.OpenAPIModelName(),
		v1.Note{}.OpenAPIModelName(), v1.NoteList{}.OpenAPIModelName(), v1.NoteSpec{}.OpenAPIModelName(), v1.NoteStatus{}.OpenAPIModelName(),
		v1.Loose{}.OpenAPIModelName(), v1.LooseList{}.OpenAPIModelName(), v1.LooseSpec{}.OpenAPIModelName(), v1.FindOptions{}.OpenAPIModelName(), "custom.Link",
	} {
		_, ok := defs[name]
		check(ok, "no definition of "+name)
	}
	check(len(defs) == 13, fmt.Sprint(len(defs), " definitions"))
	gadgetSpec := defs[v1.GadgetSpec{}.OpenAPIModelName()].Schema
	check(len(gadgetSpec.Required) == 1 && gadgetSpec.Required[0] == "title", "omitzero fields are optional")
	_, hidden := gadgetSpec.Properties["hidden"]
	check(!hidden, "unexported fields are left out")
	secure := defs[v1.Note{}.OpenAPIModelName()].Schema.Properties["secure"]
	check(secure.AdditionalProperties.Schema.Ref.String() == "#/"+resource.InlineSecureValue{}.OpenAPIModelName(), "secure map")

	var gadget runtime.Object = &v1.Gadget{Spec: v1.GadgetSpec{Parent: &v1.Link{}, Labels: map[string]string{"a": "b"}}}
	copied := gadget.DeepCopyObject().(*v1.Gadget)
	copied.Spec.Labels["a"] = "c"
	check(gadget.(*v1.Gadget).Spec.Labels["a"] == "b", "labels are copied")
	check(len(copied.Spec.Parent.IDs) == 1, "the author's DeepCopy is used")

	note := &v1.Note{Spec: v1.NoteSpec{Tags: []string{"a"}}, Secure: resource.InlineSecureValues{"token": {Name: "x"}}}
	list := (&v1.NoteList{Items: []v1.Note{*note}}).DeepCopyObject().(*v1.NoteList)
	list.Items[0].Spec.Tags[0] = "b"
	delete(list.Items[0].Secure, "token")
	check(note.Spec.Tags[0] == "a" && len(note.Secure) == 1, "notes are copied")

	loose := &v1.Loose{Spec: v1.LooseSpec{Values: map[string]any{"a": 1}}}
	loose.DeepCopyObject().(*v1.Loose).Spec.Values["a"] = 2
	check(loose.Spec.Values["a"] == 1, "values without a type are copied")
	(&v1.FindOptions{}).DeepCopy()
}
`

// TestGenerateGoTypesComplete builds and runs the code generated beside Go types: the methods and
// definitions that Kubernetes' generators write for them.
func TestGenerateGoTypesComplete(t *testing.T) {
	const dir = "testdata/complete"
	beside := func(cfg *config.Config) {
		cfg.Codegen.TsEnabled = false
		cfg.Codegen.GoGenPath = dir
	}
	files, err := generateSample(t, completeGroup, beside)
	require.NoError(t, err)
	deepCopy := files[dir+"/gadget/v1/deepcopy_gen.go"]
	for name, want := range map[string]bool{
		"(in *Gadget) DeepCopyObject()": true, "(in *NoteList) DeepCopyObject()": true, "(in *FindOptions) DeepCopy()": true,
		"(in *Link) DeepCopyInto(": true, "(in *Link) DeepCopy()": false, "Internal": false, "Loose": false, "Client": false,
	} {
		require.Equal(t, want, strings.Contains(deepCopy, name), name)
	}
	require.Contains(t, files[dir+"/gadget/v1/loose_object_gen.go"], "resource.CopyObjectInto")
	require.NotContains(t, files[dir+"/gadget/v1/note_object_gen.go"], "DeepCopy")

	// An overlay adds the generated files to the package without writing them there.
	tmp := t.TempDir()
	overlay := map[string]map[string]string{"Replace": {}}
	files[dir+"/run/main.go"] = completeProgram
	for name, data := range files {
		if path.Ext(name) != ".go" {
			continue
		}
		source := filepath.Join(tmp, strings.ReplaceAll(name, "/", "_"))
		require.NoError(t, os.WriteFile(source, []byte(data), 0o600))
		abs, err := filepath.Abs(name)
		require.NoError(t, err)
		overlay["Replace"][abs] = source
	}
	raw, err := json.Marshal(overlay)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(tmp, "overlay.json"), raw, 0o600))
	out, err := exec.CommandContext(t.Context(), "go", "run", "-overlay", filepath.Join(tmp, "overlay.json"), "./"+dir+"/run").CombinedOutput() // #nosec G204 -- the go command
	require.NoError(t, err, string(out))

	// Only Grafana's own groups get the function, and only when it covers every kind.
	files, err = generateSample(t, completeGroup, func(cfg *config.Config) {
		beside(cfg)
		cfg.Codegen.CoreApp, cfg.Codegen.TypesOnly, cfg.Definitions.GenManifest = false, true, false
	})
	require.NoError(t, err)
	require.Contains(t, files, dir+"/gadget/v1/deepcopy_gen.go")
	require.NotContains(t, files, dir+"/gadget/v1/openapi_gen.go")
	files, err = generateSample(t, strings.Replace(completeGroup, "Loose: versions: v1: {}", "Loose: versions: v1: schema: spec: a: string", 1), beside)
	require.NoError(t, err)
	require.Contains(t, files, dir+"/gadget/v1/deepcopy_gen.go")
	require.NotContains(t, files, dir+"/gadget/v1/openapi_gen.go")
}
