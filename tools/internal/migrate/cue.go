package migrate

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/format"
	"cuelang.org/go/cue/parser"
)

// cueChange is one change that moves an app-sdk CUE declaration to v3.
type cueChange struct {
	line  int
	name  string // what the report calls it
	note  string
	edits []edit // empty if the change is made by hand
	guide string // the guide section, if not Kinds and code generation
}

// section is the anchor of the guide section that describes the change.
func (c cueChange) section() string {
	if c.guide != "" {
		return c.guide
	}
	return "#kinds-and-code-generation"
}

// httpMethods are the operation keys of an OpenAPI path item.
var httpMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// goGenPathChange is the report's name for a codegen config that does not set goGenPath.
const goGenPathChange = "`goGenPath` in the codegen config"

// removedDefinitions are the codegen config fields v3 does not have.
var removedDefinitions = []string{"encoding", "manifestVersion", "genCRDs", "crdEncoding", "crdPath"}

// cueChanges finds the app-sdk declarations in a CUE file that v3 spells differently:
// a kind's `scope`, a route operation's `name`, and the codegen config fields v3 removed.
func cueChanges(name string, data []byte) ([]cueChange, error) {
	f, err := parser.ParseFile(name, data, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	var changes []cueChange
	var labels []string
	ast.Walk(f, func(n ast.Node) bool {
		field, ok := n.(*ast.Field)
		if !ok {
			return true
		}
		label, _, _ := ast.LabelName(field.Label)
		if c, ok := cueFieldChange(data, labels, label, field); ok {
			changes = append(changes, c)
		}
		if c, ok := tsEnabledChange(data, labels, label, field); ok {
			changes = append(changes, c)
		}
		labels = append(labels, label)
		return true
	}, func(n ast.Node) {
		if _, ok := n.(*ast.Field); ok {
			labels = labels[:len(labels)-1]
		}
	})
	return changes, nil
}

func (c cueChange) guidance() string {
	if len(c.edits) == 0 {
		return c.note
	}
	return c.note + " migrate without --check does this."
}

func conversionChange(parents []string, value *ast.BasicLit, line int) (cueChange, bool) {
	if value == nil || (value.Value != "true" && value.Value != "false") || slices.Contains(parents, "schema") || slices.Contains(parents, "config") {
		return cueChange{}, false
	}
	note := "Remove the kind's conversion flag. Multi-version kinds require conversion paths in both directions."
	if value.Value == "true" {
		note += " For each direction the app's converter handles, declare a rule such as " +
			"`plugin: apis: \"my-app\": kinds: Widget: hooks: conversions: source: v1: target: v2: engine: \"risor\"` with a script, " +
			"or `engine: \"noop\"` when only the version changes. Grafana runs these rules without calling the plugin. " +
			"`default: engine: \"plugin\"` calls the plugin for every converted object, each item of a list included: " +
			"keep it for conversions a script cannot express."
	}
	return cueChange{line: line, name: "Kind `conversion`", note: note, guide: "#conversions"}, true
}

func scopeChange(data []byte, field *ast.Field, s string) (cueChange, bool) {
	line := field.Pos().Line()
	if s == "Namespaced" {
		end := field.End().Offset()
		if end < len(data) && data[end] == ',' {
			end++
		}
		start, end := lineSpan(data, field.Pos().Offset(), end)
		return cueChange{line: line, name: "`scope` in a kind", note: "Omit scope for a namespaced kind.", edits: []edit{{start: start, end: end}}}, true
	}
	return cueChange{line: line, name: "`scope` in a kind", note: "Replace it with `clusterScoped: {}`.", edits: []edit{
		relabel(data, field, "clusterScoped"),
		{start: field.Value.Pos().Offset(), end: field.Value.End().Offset(), text: "{}"},
	}}, true
}

func cueFieldChange(data []byte, parents []string, label string, field *ast.Field) (cueChange, bool) {
	line := field.Pos().Line()
	value, _ := field.Value.(*ast.BasicLit)
	str := func() (string, bool) {
		if value == nil {
			return "", false
		}
		s, err := strconv.Unquote(value.Value)
		return s, err == nil
	}
	switch {
	case label == "query" && len(parents) > 0 && parents[len(parents)-1] == "request" &&
		slices.Contains(parents, "routes") && !slices.Contains(parents, "schema"):
		return cueChange{line: line, name: "Route `request.query`", note: "Declare each query parameter in `request.parameters` with `in: \"query\"`."}, true
	case label == "enableOperatorStatusGeneration" && slices.Equal(parents, []string{"config", "codegen"}):
		return cueChange{line: line, name: "Global operator status generation",
			note: "Remove `config.codegen.enableOperatorStatusGeneration`: grafana-app-sdk added `status.operatorStates` to every kind unless it was false. " +
				"Set `operatorState: true` on each kind that needs the field.", guide: "#operator-state",
			edits: []edit{removeField(data, field)}}, true
	case label == "subresource" && len(parents) > 0 && parents[len(parents)-1] == "authz" && slices.Contains(parents, "routes"):
		return cueChange{line: line, name: "Route `authz.subresource`",
			note:  "Remove it: v3 checks a declared route by its resource and verb only, and its CUE schema rejects the field.",
			guide: "#routes-and-admission", edits: []edit{removeStructField(data, field)}}, true
	case label == "conversion":
		return conversionChange(parents, value, line)
	case label == "scope":
		s, ok := str()
		if !ok || (s != "Namespaced" && s != "Cluster") {
			return cueChange{}, false
		}
		return scopeChange(data, field, s)
	case label == "name" && len(parents) > 1 && slices.Contains(parents, "routes") &&
		slices.Contains(httpMethods, strings.ToLower(parents[len(parents)-1])):
		if _, ok := str(); !ok {
			return cueChange{}, false
		}
		return cueChange{line: line, name: "Route `name`", note: "Rename it to `operationId`.",
			edits: []edit{relabel(data, field, "operationId")}}, true
	}
	return cueConfigChange(data, parents, label, field)
}

func cueConfigChange(data []byte, parents []string, label string, field *ast.Field) (cueChange, bool) {
	line := field.Pos().Line()
	value, _ := field.Value.(*ast.BasicLit)
	inConfig := len(parents) == 2 && parents[0] == "config" && parents[1] == "definitions"
	switch {
	case label == "manifestSelectors" && slices.Equal(parents, []string{"config"}):
		c := cueChange{line: line, name: "Plugin roots", note: "Remove `config.manifestSelectors`. Generate each plugin from a separate CUE package with one `plugin` root.", guide: "#kinds-and-code-generation"}
		// One selector names the manifest root that plugin.cue refers to: the field just goes.
		if list, ok := field.Value.(*ast.ListLit); ok && len(list.Elts) <= 1 {
			c.edits = []edit{removeField(data, field)}
		}
		return c, true
	case label == "kinds" && slices.Equal(parents, []string{"config"}):
		return cueChange{line: line, name: "Go package grouping",
			note: "Remove `config.kinds`: v3 generates one Go package per API group and version. Update the Go imports of generated kinds.", guide: "#kinds-and-code-generation",
			edits: []edit{removeField(data, field)}}, true
	case inConfig && slices.Contains(removedDefinitions, label) && value != nil,
		label == "enableK8sPostProcessing" && slices.Equal(parents, []string{"config", "codegen"}) && value != nil:
		return cueChange{line: line, name: "`" + label + "` in the codegen config",
			note:  "Remove it: v3's codegen config is closed, so the field is an error.",
			edits: []edit{removeField(data, field)}}, true
	case label == "codegen" && slices.Equal(parents, []string{"config"}):
		st, ok := field.Value.(*ast.StructLit)
		if !ok || !st.Lbrace.IsValid() || structHas(st, "goGenPath") || structIs(st, "goEnabled", "false") {
			return cueChange{}, false
		}
		return cueChange{line: line, name: goGenPathChange,
			note: "Not set: v3 writes Go code to `pkg/apis/` by default, where grafana-app-sdk wrote to `pkg/generated/`. " +
				"Set `goGenPath: \"pkg/generated/\"` to keep the layout.",
			edits: []edit{{start: st.Lbrace.Offset() + 1, end: st.Lbrace.Offset() + 1,
				text: "\n" + fieldIndent(data, st) + "goGenPath: " + strconv.Quote(appSDKGoGenPath)}}}, true
	case inConfig && label == "manifestFileName" && value != nil:
		return cueChange{line: line, name: "`manifestFileName` in the codegen config",
			note: "Replace it with `pluginManifestPath`, the path of plugin.api.json. Use `manifest --export-app-manifest` only for hosts that need app-sdk-manifest.json.",
			edits: []edit{{start: field.Label.Pos().Offset(), end: value.End().Offset(),
				text: "pluginManifestPath: " + strconv.Quote(path.Join(configPath(data), "plugin.api.json"))}}}, true
	}
	return cueChange{}, false
}

// removeField deletes a field with its doc comment and the lines they take.
func removeField(data []byte, field *ast.Field) edit {
	start := field.Pos().Offset()
	for _, cg := range ast.Comments(field) {
		if cg.Doc && cg.Pos().Offset() < start {
			start = cg.Pos().Offset()
		}
	}
	start, end := lineSpan(data, start, field.End().Offset())
	return edit{start: start, end: dropBlankLine(data, start, end)}
}

// removeStructField deletes a field and the comma after it. A field alone on its lines takes them
// with it; the last field of a struct on one line takes the comma before it.
func removeStructField(data []byte, field *ast.Field) edit {
	return removeListElement(data, field.Pos().Offset(), field.End().Offset())
}

// removeListElement deletes the element of a struct or list at [start, end) and the comma after
// it. An element alone on its lines takes them with it; the last element on a line takes the
// comma before it.
func removeListElement(data []byte, start, end int) edit {
	elemEnd := end
	if i := skipBlanks(data, end); i < len(data) && data[i] == ',' {
		end = i + 1
	}
	if ls, le := lineSpan(data, start, end); ls != start || le != end {
		return edit{start: ls, end: dropBlankLine(data, ls, le)}
	}
	if end > elemEnd {
		return edit{start: start, end: skipBlanks(data, end)}
	}
	i := start
	for i > 0 && (data[i-1] == ' ' || data[i-1] == '\t') {
		i--
	}
	if i > 0 && data[i-1] == ',' {
		start = i - 1
	}
	return edit{start: start, end: end}
}

// skipBlanks returns the offset of the first byte at or after i that is not a space or a tab.
func skipBlanks(data []byte, i int) int {
	for i < len(data) && (data[i] == ' ' || data[i] == '\t') {
		i++
	}
	return i
}

// tsEnabledChange keeps the TypeScript types that grafana-app-sdk generated for every kind:
// v3 generates them only when the codegen config sets tsEnabled.
func tsEnabledChange(data []byte, parents []string, label string, field *ast.Field) (cueChange, bool) {
	if label != "codegen" || !slices.Equal(parents, []string{"config"}) {
		return cueChange{}, false
	}
	st, ok := field.Value.(*ast.StructLit)
	if !ok || !st.Lbrace.IsValid() || structHas(st, "tsEnabled") {
		return cueChange{}, false
	}
	return cueChange{line: field.Pos().Line(), name: "TypeScript types in the codegen config",
		note: "Not set: grafana-app-sdk generated TypeScript types for each kind, and v3 generates them only with `tsEnabled: true`. " +
			"With the Settings group, they go under a folder per group: update imports such as `generated/<kind>/<version>/` " +
			"to `generated/<group>/<kind>/<version>/`. Set `tsEnabled: true` to keep the frontend's types.",
		guide: "#kinds-and-code-generation",
		edits: []edit{{start: st.Lbrace.Offset() + 1, end: st.Lbrace.Offset() + 1,
			text: "\n" + fieldIndent(data, st) + "tsEnabled: true"}}}, true
}

// relabel renames a field. When only a colon and spaces separate the label from the value,
// it rewrites the padding too, so the value stays in its column, aligned with the fields
// around it, as long as the new label fits.
func relabel(data []byte, field *ast.Field, label string) edit {
	start, end := field.Label.Pos().Offset(), field.Label.End().Offset()
	if field.Value == nil || !field.Value.Pos().IsValid() {
		return edit{start: start, end: end, text: label}
	}
	value := field.Value.Pos().Offset()
	sep := data[end:value]
	if len(sep) == 0 || sep[0] != ':' || strings.Trim(string(sep[1:]), " ") != "" {
		return edit{start: start, end: end, text: label}
	}
	pad := max(1, value-start-len(label)-1)
	return edit{start: start, end: value, text: label + ":" + strings.Repeat(" ", pad)}
}

// fieldIndent is the indentation of a struct's first field, or one tab more than its brace.
func fieldIndent(data []byte, st *ast.StructLit) string {
	indent := func(off int) string {
		line := data[bytes.LastIndexByte(data[:off], '\n')+1 : off]
		return string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
	}
	if len(st.Elts) > 0 && st.Elts[0].Pos().IsValid() {
		return indent(st.Elts[0].Pos().Offset())
	}
	return indent(st.Lbrace.Offset()) + "\t"
}

// structHas reports whether a struct declares the field label.
func structHas(st *ast.StructLit, label string) bool {
	for _, d := range st.Elts {
		if f, ok := d.(*ast.Field); ok {
			if l, _, _ := ast.LabelName(f.Label); l == label {
				return true
			}
		}
	}
	return false
}

// structIs reports whether a struct sets the field label to the literal value.
func structIs(st *ast.StructLit, label, value string) bool {
	for _, d := range st.Elts {
		if f, ok := d.(*ast.Field); ok {
			if l, _, _ := ast.LabelName(f.Label); l == label {
				lit, ok := f.Value.(*ast.BasicLit)
				return ok && lit.Value == value
			}
		}
	}
	return false
}

// configPath is the codegen config's definitions.path, or "src", where create-plugin keeps
// plugin.json.
func configPath(data []byte) string {
	f, err := parser.ParseFile("", data)
	if err != nil {
		return "src"
	}
	p := "src"
	var labels []string
	ast.Walk(f, func(n ast.Node) bool {
		field, ok := n.(*ast.Field)
		if !ok {
			return true
		}
		label, _, _ := ast.LabelName(field.Label)
		if lit, ok := field.Value.(*ast.BasicLit); ok && label == "path" && slices.Equal(labels, []string{"config", "definitions"}) {
			if s, err := strconv.Unquote(lit.Value); err == nil {
				p = s
			}
		}
		labels = append(labels, label)
		return true
	}, func(n ast.Node) {
		if _, ok := n.(*ast.Field); ok {
			labels = labels[:len(labels)-1]
		}
	})
	return p
}

// lineSpan widens [start, end) to whole lines when nothing else is on them.
func lineSpan(data []byte, start, end int) (int, int) {
	ls := bytes.LastIndexByte(data[:start], '\n') + 1
	le := end
	if i := bytes.IndexByte(data[end:], '\n'); i >= 0 {
		le = end + i + 1
	}
	if strings.TrimSpace(string(data[ls:start])) != "" || strings.TrimSpace(string(data[end:le])) != "" {
		return start, end
	}
	return ls, le
}

// dropBlankLine widens a deleted span of whole lines [start, end) over the blank line after it
// when the deletion would leave that line after an opening brace or another blank line.
func dropBlankLine(data []byte, start, end int) int {
	if start == 0 || data[start-1] != '\n' || end >= len(data) || data[end] != '\n' {
		return end
	}
	before := bytes.TrimRight(data[:start-1], " \t")
	if prev := before[bytes.LastIndexByte(before, '\n')+1:]; len(bytes.TrimSpace(prev)) == 0 || bytes.HasSuffix(prev, []byte("{")) {
		return end + 1
	}
	return end
}

// rewriteCUE applies the changes cueChanges finds to the CUE files, and writes plugin.cue
// beside an app-sdk `manifest` root that has no v3 `plugin` root. It returns the number of
// changes, the number of TODO(v3) comments it wrote, the files it wrote, and
// whether it wrote a plugin.cue, which declares the targets of the module's runners.
func rewriteCUE(root string, p *project) (int, int, []string, bool, error) {
	n, marked := 0, 0
	var files []string
	for _, rel := range p.cue {
		file := filepath.Join(root, rel)
		data, err := os.ReadFile(file) // #nosec G304 -- a CUE file of the project being migrated
		if err != nil {
			return 0, 0, nil, false, err
		}
		changes, err := cueChanges(rel, data)
		if err != nil {
			continue // --check reports files that do not parse
		}
		var edits []edit
		for _, c := range changes {
			edits = append(edits, c.edits...)
		}
		grants := p.subs.grantEdits(rel, data)
		for _, e := range grants {
			if strings.Contains(e.text, "TODO(v3)") {
				marked++
			}
		}
		edits = append(edits, grants...)
		if len(edits) == 0 {
			continue
		}
		out := applyEdits(data, edits, 0)
		// Keep the file canonical if it was: cue fmt realigns the fields the edits renamed.
		if canonical, err := format.Source(data); err == nil && bytes.Equal(canonical, data) {
			if formatted, err := format.Source(out); err == nil {
				out = formatted
			}
		}
		if err := os.WriteFile(file, out, 0o600); err != nil { // #nosec G703 -- a file of the project being migrated
			return 0, 0, nil, false, err
		}
		for _, c := range changes {
			if len(c.edits) > 0 {
				n++
			}
		}
		files = append(files, rel)
	}
	written, inPlugin, err := writePluginCUE(root, p)
	if err != nil {
		return 0, 0, nil, false, err
	}
	marked += inPlugin
	if written != "" {
		n++
		files = append(files, written)
	}
	return n, marked, files, written != "", nil
}

// writeAccess writes plugin.cue's access: the app-sdk manifest's extra permissions, and plugin.json's
// iam.permissions as legacy IAM grants. It returns the number of TODO(v3) comments it wrote.
func writeAccess(b *strings.Builder, m appSDKManifest, perms []iamPermission) int {
	access := slices.DeleteFunc([]string{"accessKinds", "delegatedAccessKinds"}, func(f string) bool { return !slices.Contains(m.extra, f) })
	if len(access) == 0 && len(perms) == 0 {
		return 0
	}
	b.WriteString("access: {\n")
	for _, f := range access {
		fmt.Fprintf(b, "%s: manifest.extraPermissions.%s\n", map[string]string{"accessKinds": "kinds", "delegatedAccessKinds": "delegated"}[f], f)
	}
	marked := 0
	if len(perms) > 0 {
		writeIAMPermissions(b, perms)
		marked++
	}
	b.WriteString("}\n")
	return marked
}

// writeRunnables declares the targets of the runners that the app adds.
func writeRunnables(b *strings.Builder, runners []*runner) {
	if len(runners) == 0 {
		return
	}
	b.WriteString("runnable: [\n")
	for _, rn := range runners {
		fmt.Fprintf(b, "{target: %s, description: %s},\n", strconv.Quote(rn.target), strconv.Quote(rn.description()))
	}
	b.WriteString("]\n")
}

// settingsCUE declares the Settings kind that every app plugin has, in the group named by
// its ID: the settings Grafana stores for the app, as plugin.json conversion declares them, with
// routes, the routes field that pluginJSONRoutes returns.
func settingsCUE(id, routes string) string {
	return strconv.Quote(id) + `: {
 versions: v0alpha1: {}
 kinds: Settings: {
	// Settings are the app's settings in Grafana, one object named instance per namespace.
	resource:     "app"
	folderScoped: false
	fixedNames: ["instance"]
	capabilities: search: {endpoint: false, trash: false}
	versions: v0alpha1: {
	health: {}
	secure: [{key: "*"}]
	// TODO(v3): describe the app's settings (plugin.json jsonData) in spec.
	schema: spec: {...}` + routes + `
}
}
}
`
}

// appSDKManifest is what writePluginCUE needs to know about an app-sdk `manifest` root.
type appSDKManifest struct {
	pkg, dir string
	fields   []string // its top-level fields
	extra    []string // the fields of its extraPermissions
	appName  string
	group    string // groupOverride
}

// findAppSDKManifest returns the `manifest` root in the CUE package of the codegen config,
// or ok false if there is none or the package already has a `plugin` root.
func findAppSDKManifest(root string, p *project) (m appSDKManifest, ok bool) {
	if p.config == nil {
		return m, false
	}
	m.dir = path.Dir(p.config.File)
	found := false
	for _, rel := range p.cue {
		if path.Dir(rel) != m.dir {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, rel)) // #nosec G304 -- a CUE file of the project being migrated
		if err != nil {
			continue
		}
		f, err := parser.ParseFile(rel, data)
		if err != nil {
			continue
		}
		m.pkg = f.PackageName()
		for _, decl := range f.Decls {
			field, ok := decl.(*ast.Field)
			if !ok {
				continue
			}
			label, _, _ := ast.LabelName(field.Label)
			if label == "plugin" {
				return m, false
			}
			st, ok := field.Value.(*ast.StructLit)
			if label != "manifest" || !ok {
				continue
			}
			found = true
			for _, el := range st.Elts {
				f, ok := el.(*ast.Field)
				if !ok {
					continue
				}
				name, _, _ := ast.LabelName(f.Label)
				m.fields = append(m.fields, name)
				lit, _ := f.Value.(*ast.BasicLit)
				s := ""
				if lit != nil {
					s, _ = strconv.Unquote(lit.Value)
				}
				switch name {
				case "appName":
					m.appName = s
				case "groupOverride":
					m.group = s
				case "extraPermissions":
					if st, ok := f.Value.(*ast.StructLit); ok {
						for _, el := range st.Elts {
							if f, ok := el.(*ast.Field); ok {
								name, _, _ := ast.LabelName(f.Label)
								m.extra = append(m.extra, name)
							}
						}
					}
				}
			}
		}
	}
	return m, found
}

// manifestGroup is the API group of the app-sdk manifest: from app-sdk-manifest.json beside
// plugin.json, then the manifest's groupOverride, then app-sdk's default for its appName.
func manifestGroup(root string, p *project, m appSDKManifest) string {
	if appManifest, err := os.ReadFile(filepath.Join(root, path.Dir(p.pluginJSON), "app-sdk-manifest.json")); err == nil { // #nosec G304 -- beside plugin.json
		var doc struct {
			Spec struct {
				Group string `json:"group"`
			} `json:"spec"`
		}
		if json.Unmarshal(appManifest, &doc) == nil && doc.Spec.Group != "" {
			return doc.Spec.Group
		}
	}
	if m.group == "" && m.appName != "" {
		return strings.ReplaceAll(m.appName, "-", "") + ".ext.grafana.app" // app-sdk's default
	}
	return m.group
}

// writeVersionedKinds groups legacy version declarations by kind.
func writeVersionedKinds(b *strings.Builder, hasEmbed bool) {
	b.WriteString(`// A kind's mutation or validation hook has one operations list for all its versions: the
// operations of each version whose app-sdk kind declared the hook.
let admissionOps = {
    for v, version in manifest.versions if version.kinds != _|_ for k in version.kinds {
        (k.kind): {
            if k.mutation != _|_ {mutation: {for op in k.mutation.operations {(strings.ToUpper(op)): true}}}
            if k.validation != _|_ {validation: {for op in k.validation.operations {(strings.ToUpper(op)): true}}}
        }
    }
}
// "*" stands alone: it covers the named operations.
let hookOps = {
    for kind, hooks in admissionOps {
        (kind): {for hook, ops in hooks {(hook): ([if ops["*"] != _|_ {["*"]}, [for op, _ in ops {op}]])[0]}}
    }
}
for v, version in manifest.versions {
    versions: (v): {for key, value in version if key != "kinds" {(key): value}}
    if version.kinds != _|_ {
        for k in version.kinds {
			kinds: (k.kind): {
				if k.clusterScoped != _|_ {
					clusterScoped: k.clusterScoped
					if k.userReadable != _|_ {clusterScoped: userReadable: k.userReadable}
				}
				let shared = "^(folderScoped|fixedNames|namingStrategy)$"
				for key, value in k if key =~ shared {(key): value}
				let resourceName = ([if k.resource != _|_ {k.resource}, if k.pluralName != _|_ {strings.ToLower(k.pluralName)}, if k.plural != _|_ {strings.ToLower(k.plural)}, strings.ToLower(k.kind) + "s"])[0]
				resource: resourceName
				if k.search != _|_ {capabilities: search: k.search}
				if k.listKeys != _|_ {capabilities: storage: listKeys: k.listKeys}
				if k.extensions != _|_ {capabilities: k.extensions}
`)
	if hasEmbed {
		b.WriteString(`				if manifest.embed[resourceName] != _|_ {capabilities: embed: manifest.embed[resourceName]}
`)
	}
	b.WriteString(`				// The app-sdk validator and mutator stay plugin callbacks, called on each write.
				// TODO(v3): move checks and defaults that depend only on the object to Risor rules.
				// app-sdk accepts lower-case operations; v3 names them as Kubernetes does.
				if k.mutation != _|_ {hooks: mutation: {
					operations: hookOps[k.kind].mutation
					versions: (v): engine: "plugin"
				}}
				if k.validation != _|_ {hooks: validation: [{
					operations: hookOps[k.kind].validation
					versions: (v): engine: "plugin"
				}]}
				// A kind's conversion flag has no callback here: the plugin would be called for every
				// converted object, each item of a list included. TODO(v3): declare a Risor or noop rule
				// for each direction in hooks: conversions. generate names each direction without one.
				versions: (v): {
					for key, value in k if key !~ shared && key !~ "^(kind|resource|pluralName|plural|pluralMachineName|apiResource|clusterScoped|userReadable|search|listKeys|extensions|conversion|mutation|validation)$" {
						(key): value
					}
				}
			}
		}
    }
}
`)
}

// writePluginCUE writes plugin.cue, the v3 root that generate reads, from an app-sdk
// `manifest` root. The new root refers to the old one, so the kinds are declared once. It
// returns the file and the number of TODO(v3) comments in it.
func writePluginCUE(root string, p *project) (string, int, error) {
	m, ok := findAppSDKManifest(root, p)
	if !ok || p.pluginJSON == "" {
		return "", 0, nil
	}
	raw, err := os.ReadFile(filepath.Join(root, p.pluginJSON)) // #nosec G304 -- the project's plugin.json
	if err != nil {
		return "", 0, err
	}
	var pj struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Backend *bool  `json:"backend"`
		Info    struct {
			Description string `json:"description"`
			Version     string `json:"version"`
		} `json:"info"`
	}
	if err := json.Unmarshal(raw, &pj); err != nil || pj.ID == "" {
		return "", 0, nil
	}
	group := manifestGroup(root, p, m)
	if group == "" {
		return "", 0, nil
	}
	marked := 0

	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n\n", m.pkg)
	hasEmbed := slices.Contains(m.fields, "embed") && slices.Contains(m.fields, "versions")
	if slices.Contains(m.fields, "versions") {
		b.WriteString("import \"strings\"\n\n")
	}
	b.WriteString("// plugin is the root that the v3 CLI generates from. It refers to the app-sdk\n")
	b.WriteString("// declarations in manifest, so each kind is declared once. Written by migrate.\n")
	b.WriteString("plugin: {\n")
	fmt.Fprintf(&b, "id: %s\n", strconv.Quote(pj.ID))
	// generate --plugin-dir checks these against plugin.json.
	for _, f := range []struct{ name, value string }{{"title", pj.Name}, {"description", pj.Info.Description}, {"version", pj.Info.Version}} {
		if f.value != "" {
			fmt.Fprintf(&b, "%s: %s\n", f.name, strconv.Quote(f.value))
		}
	}
	fmt.Fprintf(&b, "server: %t\n", pj.Backend != nil && *pj.Backend) // Grafana starts no backend without "backend": true
	writeRunnables(&b, p.runners)
	b.WriteString("apis: {\n")
	if strings.HasSuffix(pj.ID, "-app") && group != pj.ID {
		// The resources routes of a backend and the proxy routes, as plugin.json declares them.
		routes, n := pluginJSONRoutes(raw)
		b.WriteString(settingsCUE(pj.ID, routes))
		marked += n + 1 // and the settings schema
	}
	fmt.Fprintf(&b, "%s: {\n", strconv.Quote(group))
	if slices.Contains(m.fields, "preferredVersion") {
		b.WriteString("preferredVersion: manifest.preferredVersion\n")
	}
	if slices.Contains(m.fields, "versions") {
		for _, mm := range admissionMismatches(root, m.dir) {
			b.WriteString(todoMarker + mm.note() + "\n")
			marked++
		}
		writeVersionedKinds(&b, hasEmbed)
	}
	b.WriteString("}\n}\n")
	marked += writeAccess(&b, m, iamPermissions(raw))
	if slices.Contains(m.fields, "roles") || slices.Contains(m.fields, "roleBindings") {
		b.WriteString("roles: {\n")
		if slices.Contains(m.fields, "roles") {
			b.WriteString("declare: manifest.roles\n")
		}
		if slices.Contains(m.fields, "roleBindings") {
			b.WriteString("bindings: manifest.roleBindings\n")
		}
		b.WriteString("}\n")
	}
	for _, f := range m.fields {
		switch f {
		case "appName", "versions", "embed", "preferredVersion", "groupOverride", "extraPermissions", "roles", "roleBindings":
		case "operatorURL", "operator":
			fmt.Fprintf(&b, "// manifest.%s is not used: v3 has no operator; admission and conversion are plugin handlers.\n", f)
		default:
			fmt.Fprintf(&b, "// TODO(v3): manifest.%s has no place here yet; see docs/plugin-manifest.md.\n", f)
			marked++
		}
	}
	b.WriteString("}\n")
	out, err := format.Source([]byte(b.String()))
	if err != nil {
		return "", 0, err
	}
	rel := path.Join(m.dir, "plugin.cue")
	if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
		return "", 0, nil // never overwrite a file
	}
	if err := os.WriteFile(filepath.Join(root, rel), out, 0o600); err != nil { // #nosec G703 -- in the project's CUE package
		return "", 0, err
	}
	return rel, marked, nil
}
