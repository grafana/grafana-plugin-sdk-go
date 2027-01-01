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

	runGenerated(t, files, dir, completeProgram)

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

const routesGroup = `"thing.ext.grafana.app": {
	versions: {
		v1: {
			goTypes: true
			routes: namespaced: {
				"/find": GET: {operationId: "findNotes", request: parameters: [{name: "X-Trace", in: "header"}]}
				"/save/{name}": POST: operationId: "saveNote"
				"/latest": GET: operationId: "latestNote"
				"/inline": GET: {operationId: "inline", response: ok: bool}
			}
		}
		v2: {
			goTypes: "./testdata/routes/thing/v1"
			routes: cluster: "/find": GET: operationId: "findNotes"
		}
	}
	kinds: {
		Note: versions: {
			v1: routes: "/links": GET: operationId: "noteLinks"
			v2: {}
		}
		Widget: versions: [string]: schema: spec: title: string
		Widget: versions: {v1: {}, v2: {}}
		[string]: hooks: conversions: default: engine: "plugin"
	}
}`

const routesProgram = `package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"io"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1 "` + sampleModule + `/testdata/routes/thing/v1"
	v2 "` + sampleModule + `/testdata/routes/thing/v2"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

type server struct{}

func (server) FindNotes(_ context.Context, _ string, r v1.FindNotesRequest) (*v1.FindNotesResponse, error) {
	note := v1.Note{Spec: v1.NoteSpec{Text: fmt.Sprint(r.Params.Text, r.Params.Mode, r.Params.Tags, *r.Params.Limit)}}
	return &v1.FindResults{Items: []v1.Note{note}}, nil
}

func (server) SaveNote(_ context.Context, _ string, r v1.SaveNoteRequest) (*v1.SaveNoteResponse, error) {
	return &metav1.Status{Message: r.Path.Name + r.Body.Link.URL}, nil
}

func (server) LatestNote(context.Context, string, v1.LatestNoteRequest) (*v1.LatestNoteResponse, error) {
	return &v1.Note{Spec: v1.NoteSpec{Text: "latest"}}, nil
}

func (server) Inline(context.Context, string, v1.InlineRequest) (*v1.InlineResponse, error) {
	return &v1.InlineResponse{Ok: true}, nil
}

// client sends requests to the server.
type client struct {
	resource.CustomRouteClient
	mux *http.ServeMux
}

func (c client) NamespacedRequest(_ context.Context, namespace string, o resource.CustomRouteRequestOptions) ([]byte, error) {
	p := o.Path
	if o.PathParams != nil {
		p = "/save/" + o.PathParams["name"]
	}
	r := httptest.NewRequest(o.Verb, "/apis/thing.ext.grafana.app/v1/namespaces/"+namespace+p+"?"+o.Query.Encode(), o.Body)
	w := httptest.NewRecorder()
	c.mux.ServeHTTP(w, r)
	data, err := io.ReadAll(w.Body)
	if w.Code != 200 {
		return nil, fmt.Errorf("%d: %s", w.Code, data)
	}
	return data, err
}

func equal(got, want any) {
	if got != want {
		panic(fmt.Sprintf("got %v, want %v", got, want))
	}
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func main() {
	mux := http.NewServeMux()
	v1.RegisterRoutes(mux, server{})
	c := v1.NewCustomRouteClient(client{mux: mux})
	ctx := context.Background()
	found := must(c.FindNotes(ctx, "default", v1.FindNotesRequest{Params: v1.FindNotesRequestParams{Text: "a b", Mode: v1.ModeFuzzy, Tags: []string{"x", "y"}, Limit: new(int32(3))}}))
	equal(found.Items[0].Spec.Text, "a bfuzzy[x y] 3")
	equal(must(c.SaveNote(ctx, "default", v1.SaveNoteRequest{Path: v1.SaveNoteRequestPath{Name: "n"}, Body: v1.SaveNoteRequestBody{Link: v1.Link{URL: "/u"}}})).Message, "n/u")
	equal(must(c.LatestNote(ctx, "default", v1.LatestNoteRequest{})).Spec.Text, "latest")
	equal(must(c.Inline(ctx, "default", v1.InlineRequest{})).Ok, true)
	var _ *v2.FindNotesResponse = found
	var _ v2.FindNotesRequestParams = v1.FindNotesRequestParams{}

	// The types hold kinds that generate writes, and are copied with them.
	found.Items[0].Spec.Tags = []string{"a"}
	found.Widgets = []v1.Widget{{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"a": "b"}}}}
	copied := found.DeepCopy()
	copied.Items[0].Spec.Tags[0] = "c"
	copied.Widgets[0].Labels["a"] = "c"
	equal(found.Items[0].Spec.Tags[0], "a")
	equal(found.Widgets[0].Labels["a"], "b")
}
`

// runGenerated runs a program with the generated files, which an overlay adds to their packages
// without writing them there.
func runGenerated(t *testing.T, files map[string]string, dir, program string) {
	t.Helper()
	tmp := t.TempDir()
	overlay := map[string]map[string]string{"Replace": {}}
	files[dir+"/run/main.go"] = program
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
}

// TestGenerateGoTypesRoutes generates routes whose types are written in Go, and calls the server
// with the client.
func TestGenerateGoTypesRoutes(t *testing.T) {
	const dir = "testdata/routes"
	plugin := func(cfg *config.Config) {
		cfg.Codegen.TsEnabled, cfg.Codegen.CoreApp, cfg.Codegen.GoServerEnabled = false, false, true
		cfg.Codegen.GoGenPath = dir
		cfg.Definitions.PluginManifestPath = "plugin.api.json"
	}
	files, err := generateSample(t, routesGroup+`
		plugin: {id: "thing-app", server: true}
		plugin: apis: "thing-app": {versions: v1: {}, kinds: Settings: {resource: "app", versions: v1: {health: {}, schema: spec: {}}}}`, plugin)
	require.NoError(t, err)
	require.NotContains(t, files[dir+"/thing/v1/routes_gen.go"], "FindNotes")
	require.Contains(t, files[dir+"/thing/v1/routes_gen.go"], "type InlineResponse struct")
	left, err := filepath.Glob(dir + "/thing/v1/gotypes_*")
	require.NoError(t, err)
	require.Empty(t, left)

	var doc struct {
		Spec struct {
			APIs []struct {
				Kinds    map[string]any
				Versions []struct {
					Name    string
					OpenAPI struct {
						Paths      map[string]map[string]any
						Components struct{ Schemas map[string]any }
					}
				}
			}
		}
	}
	require.NoError(t, json.Unmarshal([]byte(files["plugin.api.json"]), &doc, json.MatchCaseInsensitiveNames(true)), files["plugin.api.json"])
	openapi := doc.Spec.APIs[1].Versions[0].OpenAPI
	find := openapi.Paths["/namespaces/{namespace}/find"]["get"].(map[string]any)
	raw, err := json.Marshal(find["parameters"])
	require.NoError(t, err)
	require.JSONEq(t, `[
		{"name": "limit", "in": "query", "description": "Limit is the most notes to return.", "schema": {"type": "integer", "format": "int32", "description": "Limit is the most notes to return."}},
		{"name": "mode", "in": "query", "description": "Possible enum values:\n - `+"`\\\"exact\\\"`\\n - `\\\"fuzzy\\\"`"+`", "schema": {"type": "string", "enum": ["exact", "fuzzy"], "description": "Possible enum values:\n - `+"`\\\"exact\\\"`\\n - `\\\"fuzzy\\\"`"+`"}},
		{"name": "tags", "in": "query", "schema": {"type": "array", "items": {"type": "string"}}},
		{"name": "text", "in": "query", "required": true, "description": "Text is what to look for.", "schema": {"type": "string", "minLength": 2, "description": "Text is what to look for."}},
		{"name": "X-Trace", "in": "header", "schema": {"type": "string"}}
	]`, string(raw))
	raw, err = json.Marshal(openapi.Paths)
	require.NoError(t, err)
	for _, ref := range []string{"FindResults", "SaveNoteRequestBody", "Status", "Note"} {
		require.Contains(t, string(raw), `{"$ref":"#/components/schemas/`+ref+`"}`)
	}
	for _, name := range []string{"FindResults", "Link", "ListMeta", "SaveNoteRequestBody", "Status", "Note", "Note.spec", "Widget", "Widget.spec", "NoteLinksResponse"} {
		require.Contains(t, openapi.Components.Schemas, name)
	}
	require.NotContains(t, openapi.Components.Schemas, "FindNotesRequestParams")
	require.NotContains(t, openapi.Components.Schemas, "NoteSpec", "a kind is described once")
	require.NotContains(t, openapi.Components.Schemas, "ObjectMeta")

	runGenerated(t, files, dir, routesProgram)
}

func TestGenerateGoTypesRouteErrors(t *testing.T) {
	for _, tc := range []struct{ name, route, want string }{
		{"no response", `operationId: "missing"`, "declare the Go type MissingResponse in"},
		{"response twice", `{operationId: "findNotes", response: a: string}`, "the Go type FindNotesResponse is the response: remove response"},
		{"response kind", `{operationId: "findNotes", responseKind: "Note"}`, "remove response or responseKind"},
		{"metadata", `{operationId: "findNotes", responseMetadata: listMeta: true}`, "remove responseMetadata"},
		{"query twice", `{operationId: "findNotes", request: parameters: [{name: "q", in: "query"}]}`, "the Go type FindNotesRequestParams has the query parameters"},
		{"body twice", `{operationId: "saveNote", request: body: a: string}`, "remove request.body"},
		{"embedded", `operationId: "embedded"`, "it embeds Link"},
		{"nested", `operationId: "nested"`, "field link: a query parameter is"},
		{"list", `operationId: "list"`, "ListResponse is not a struct"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := generateSample(t, `"thing.ext.grafana.app": {
				versions: v1: {goTypes: "./testdata/routes/thing/v1", routes: cluster: "/a": GET: `+tc.route+`}
				kinds: Note: versions: v1: {}
				kinds: Widget: versions: v1: schema: spec: title: string
			}`, func(cfg *config.Config) { cfg.Codegen.GoEnabled = false })
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestGenerateGoTypesFields(t *testing.T) {
	const dir = "testdata/fields"
	files, err := generateSample(t, `"thing.grafana.app": {
		versions: v1: goTypes: true
		kinds: Note: versions: v1: selectableFields: ["spec.owner", "spec.team", "spec.source"]
	}`, func(cfg *config.Config) {
		cfg.Codegen.TsEnabled = false
		cfg.Codegen.GoGenPath = dir
	})
	require.NoError(t, err)
	runGenerated(t, files, dir, `package main

import (
	"`+sampleModule+`/testdata/fields/shared"
	v1 "`+sampleModule+`/testdata/fields/thing/v1"
)

func main() {
	note := v1.NewNote()
	owner := v1.NoteKind().SelectableFields[0].FieldValueFunc
	if value, err := owner(note); err != nil || value != "" {
		panic("a nil embedded pointer should yield an empty selector")
	}
	data := shared.Payload{Details: &shared.Details{Owner: "alice"}, Common: shared.Common{Team: "inner"}, Team: "outer"}
	data.Source = "import"
	if err := note.SetSpec(data); err != nil || note.GetSpec() != data {
		panic("spec accessors did not round-trip Data")
	}
	if value, err := owner(note); err != nil || value != "alice" {
		panic("wrong owner")
	}
	if value, err := v1.NoteKind().SelectableFields[1].FieldValueFunc(note); err != nil || value != "inner" {
		panic("wrong team: " + value)
	}
	if value, err := v1.NoteKind().SelectableFields[2].FieldValueFunc(note); err != nil || value != "import" {
		panic("wrong source: " + value)
	}
}
`)
}
