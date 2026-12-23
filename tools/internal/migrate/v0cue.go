package migrate

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go/ast"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"cuelang.org/go/cue/format"
	"golang.org/x/mod/modfile"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"
	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

// v0KindsDir is the CUE package that migrate writes for a plugin without CUE sources.
const v0KindsDir = "kinds"

// v0Plugin is what writeV0Kinds reads from plugin.json.
type v0Plugin struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Backend bool   `json:"backend"`
	Info    struct {
		Description string `json:"description"`
		Version     string `json:"version"`
	} `json:"info"`
}

// group is the API group of the plugin's settings: its ID for an app, and
// <id>.datasource.grafana.app for a data source.
func (pj v0Plugin) group() string {
	if pj.Type == "datasource" {
		return pj.ID + ".datasource.grafana.app"
	}
	return pj.ID
}

// v0KindsTarget is a kinds package that writeV0Kinds writes for one plugin.json.
type v0KindsTarget struct {
	pj      v0Plugin
	raw     []byte
	file    string // the plugin.json, relative to the module root
	dir     string // the CUE package, relative to the module root
	goGen   string // goGenPath, or "" when the project has no Go module
	primary bool   // the plugin that the module's Go code serves
}

// readV0Plugin reads a plugin.json. It reports false unless it declares an app or a data source
// with an ID.
func readV0Plugin(root, rel string) (v0Plugin, []byte, bool) {
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) // #nosec G304 -- a plugin.json of the project
	if err != nil {
		return v0Plugin{}, nil, false
	}
	var pj v0Plugin
	if json.Unmarshal(raw, &pj) != nil || pj.ID == "" || (pj.Type != "app" && pj.Type != "datasource") {
		return v0Plugin{}, nil, false
	}
	return pj, raw, true
}

// v0KindsTargets returns the kinds packages that writeV0Kinds writes: one for each app or data
// source plugin.json of the project without a plugin.api.json or app-sdk manifest beside it,
// which the manifest command converts instead. The plugin that the Go code serves (p.pluginJSON)
// gets kinds/ when the project has no CUE sources; rewriteCUE writes its plugin.cue otherwise.
// Every other plugin, such as a data source that an app includes, gets a CUE module of its own in
// <CUE directory>/<id>/, and generates Go code into pkg/apis/<id>/. A project without a Go module
// generates plugin.api.json alone.
func v0KindsTargets(root string, p *project) []v0KindsTarget {
	hasGo := fileExists(filepath.Join(root, "go.mod"))
	base := v0KindsDir
	if p.config != nil {
		base = path.Dir(p.config.File)
	} else if len(p.cue) > 0 {
		base = path.Dir(p.cue[0])
	}
	files := slices.Clone(p.pluginJSONs)
	if i := slices.Index(files, p.pluginJSON); i > 0 {
		files = append([]string{p.pluginJSON}, slices.Delete(files, i, i+1)...)
	}
	declared, primaryID := cuePluginIDs(root, p), ""
	// The plugin the Go code serves is declared in kinds/ or in the plugin.cue that rewriteCUE
	// writes; another plugin.json with its ID is a copy of it.
	if pj, _, ok := readV0Plugin(root, p.pluginJSON); ok && p.pluginJSON != "" {
		primaryID = pj.ID
	}
	var targets []v0KindsTarget
	for _, rel := range files {
		dir := filepath.Join(root, filepath.FromSlash(path.Dir(rel)))
		if fileExists(filepath.Join(dir, "plugin.api.json")) || fileExists(filepath.Join(dir, "app-sdk-manifest.json")) {
			continue
		}
		pj, raw, ok := readV0Plugin(root, rel)
		if !ok || declared[pj.ID] || (rel != p.pluginJSON && pj.ID == primaryID) {
			continue
		}
		declared[pj.ID] = true
		t := v0KindsTarget{pj: pj, raw: raw, file: rel}
		if rel == p.pluginJSON {
			if len(p.cue) > 0 {
				continue
			}
			t.dir, t.goGen, t.primary = v0KindsDir, "pkg/apis/", true
		} else {
			t.dir, t.goGen = path.Join(base, pj.ID), "pkg/apis/"+pj.ID+"/"
		}
		if fileExists(filepath.Join(root, filepath.FromSlash(t.dir))) {
			continue
		}
		if !hasGo {
			t.goGen = ""
		}
		targets = append(targets, t)
	}
	return targets
}

// pluginIDField is the id of a plugin root, on a line of its own as cue fmt writes it.
var pluginIDField = regexp.MustCompile(`(?m)^\s*id:\s*"([^"]+)"`)

// cuePluginIDs returns the plugin IDs that the project's CUE sources declare, such as the
// kinds packages that an earlier run wrote.
func cuePluginIDs(root string, p *project) map[string]bool {
	ids := make(map[string]bool)
	for _, rel := range p.cue {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) // #nosec G304 -- a CUE file of the project
		if err != nil || !bytes.Contains(data, []byte("plugin:")) {
			continue
		}
		for _, m := range pluginIDField.FindAllSubmatch(data, -1) {
			ids[string(m[1])] = true
		}
	}
	return ids
}

// generateCommand is the command that generates from the CUE package dir.
func generateCommand(root, dir string) string {
	cli := "go tool grafana-plugin-sdk"
	if !fileExists(filepath.Join(root, "go.mod")) {
		cli = "go run github.com/grafana/grafana-plugin-sdk-go/tools/v3/cmd/grafana-plugin-sdk@<version>"
	}
	return cli + " generate --source " + dir
}

// writeV0Kinds writes the CUE packages that v3 generates from, for the plugins that have none
// (see v0KindsTargets): a plugin.cue with the plugin's settings kind, a Settings kind for an app
// or a DataSource kind for a data source, and the routes its plugin.json declares; a config.cue;
// and cue.mod. It updates p so that the Go rewrite finds the packages that v3 generates for the
// plugin the Go code serves. It returns the files it wrote, the number of packages, and the number
// of TODO(v3) comments in them.
func writeV0Kinds(root string, p *project) ([]string, int, int, error) {
	targets := v0KindsTargets(root, p)
	if len(targets) == 0 {
		return nil, 0, 0, nil
	}
	module := ""
	if gomod, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil { // #nosec G304 -- the project's go.mod
		module = modfile.ModulePath(gomod)
	}
	var written []string
	marked := 0
	for _, t := range targets {
		// A CUE module path needs a domain. Without a Go module, the plugin ID names it.
		cueModule := module + "/" + t.dir
		if module == "" {
			cueModule = "grafana.app/plugins/" + t.pj.ID + "/" + t.dir
		}
		codegen := "codegen: goGenPath: " + strconv.Quote(t.goGen)
		if t.goGen == "" {
			codegen = "// The project has no Go module. Generate Go types once it has one.\ncodegen: goEnabled: false"
		}
		pluginCUE, n := v0PluginCUE(t.pj, t.raw)
		marked += n
		files := []struct{ name, text string }{
			{"cue.mod/module.cue", fmt.Sprintf("module: %s\nlanguage: version: \"v0.11.0\"\n", strconv.Quote(cueModule))},
			{"config.cue", "package kinds\n\n// Generation settings. Paths are relative to the module root: generate with\n" +
				"// " + generateCommand(root, t.dir) + "\nconfig: {\n" + codegen + "\n" +
				"definitions: pluginManifestPath: " + strconv.Quote(path.Join(path.Dir(t.file), "plugin.api.json")) + "\n}\n"},
			{"plugin.cue", pluginCUE},
		}
		for _, f := range files {
			out, err := format.Source([]byte(f.text))
			if err != nil {
				return nil, 0, 0, fmt.Errorf("%s: %w", f.name, err)
			}
			rel := path.Join(t.dir, f.name)
			file := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
				return nil, 0, 0, err
			}
			if err := os.WriteFile(file, out, 0o600); err != nil { // #nosec G703 -- a new directory in the project
				return nil, 0, 0, err
			}
			written = append(written, rel)
		}
		if t.primary && t.goGen != "" {
			p.cue = append(p.cue, path.Join(t.dir, "config.cue"), path.Join(t.dir, "plugin.cue"))
			p.config = &Pos{File: path.Join(t.dir, "config.cue"), Line: 6} // its codegen field
			p.goGenPath = t.goGen
		}
	}
	return written, len(targets), marked, nil
}

// iamPermission is a grant in plugin.json's iam.permissions: what v0 gave the plugin's service
// account.
type iamPermission struct {
	Action string `json:"action"`
	Scope  string `json:"scope"`
}

// iamPermissions returns the grants in plugin.json's iam.permissions.
func iamPermissions(raw []byte) []iamPermission {
	var pj struct {
		IAM struct {
			Permissions []iamPermission `json:"permissions"`
		} `json:"iam"`
	}
	if json.Unmarshal(raw, &pj) != nil {
		return nil
	}
	return slices.DeleteFunc(pj.IAM.Permissions, func(p iamPermission) bool { return p.Action == "" })
}

// noteIAMPermissions is the TODO(v3) comment above the IAM grants that migrate copies to plugin.cue.
const noteIAMPermissions = "plugin.json's iam.permissions, kept as legacy IAM grants of the plugin's identity. " +
	"Replace each with a grant in `kinds`, for an API the plugin calls as itself, or in `delegated`, for one it calls " +
	"for its caller, such as `{group: \"folder.grafana.app\", resource: \"folders\", actions: [\"get\", \"list\"]}`."

// writeIAMPermissions writes the permissions field of plugin.cue's access from plugin.json's
// iam.permissions, with a TODO(v3) comment.
func writeIAMPermissions(b *strings.Builder, perms []iamPermission) {
	b.WriteString(todoMarker + noteIAMPermissions + "\n")
	b.WriteString("permissions: [\n")
	for _, p := range perms {
		if p.Scope == "" {
			fmt.Fprintf(b, "{action: %s},\n", strconv.Quote(p.Action))
		} else {
			fmt.Fprintf(b, "{action: %s, scope: %s},\n", strconv.Quote(p.Action), strconv.Quote(p.Scope))
		}
	}
	b.WriteString("]\n")
}

// iamFinding reports plugin.json's iam.permissions, which migrate copies to the access of the
// plugin.cue it writes in dir.
func iamFinding(file string, raw []byte, dir, guide string) (Finding, bool) {
	perms := iamPermissions(raw)
	if len(perms) == 0 {
		return Finding{}, false
	}
	line := 1
	if before, _, ok := bytes.Cut(raw, []byte(`"iam"`)); ok {
		line += bytes.Count(before, []byte("\n"))
	}
	return Finding{
		Name: "`iam.permissions` in plugin.json", Action: ActionManual, Guide: guide,
		Note: "v3 declares what the plugin may call in its manifest's `access`. Without `--check`, migrate copies them " +
			"to `access.permissions` in `" + path.Join(dir, "plugin.cue") + "`, as legacy IAM grants. " +
			"Replace each with a grant in `access.kinds`, for an API the plugin calls as itself with `grafanaclient`, " +
			"or in `access.delegated`, for one it calls for its caller.",
		Uses: []Pos{{File: file, Line: line}},
	}, true
}

// v0PluginCUE returns the plugin.cue that writeV0Kinds writes.
func v0PluginCUE(pj v0Plugin, raw []byte) (string, int) {
	routes, marked := pluginJSONRoutes(raw)
	marked++ // the settings schema
	var b strings.Builder
	b.WriteString("package kinds\n\n")
	b.WriteString("// plugin is the root that the v3 CLI generates from: the plugin's properties, and its\n")
	b.WriteString("// settings as a kind. Written by migrate from plugin.json.\n")
	b.WriteString("plugin: {\n")
	fmt.Fprintf(&b, "id: %s\n", strconv.Quote(pj.ID))
	// generate --plugin-dir checks these against plugin.json.
	for _, f := range []struct{ name, value string }{{"title", pj.Name}, {"description", pj.Info.Description}, {"version", pj.Info.Version}} {
		if f.value != "" {
			fmt.Fprintf(&b, "%s: %s\n", f.name, strconv.Quote(f.value))
		}
	}
	fmt.Fprintf(&b, "server: %t\n", pj.Backend)
	b.WriteString("apis: {\n")
	if pj.Type == "app" {
		b.WriteString(settingsCUE(pj.ID, routes))
	} else {
		b.WriteString(dataSourceCUE(pj.group(), routes))
	}
	b.WriteString("}\n")
	if perms := iamPermissions(raw); len(perms) > 0 {
		b.WriteString("access: {\n")
		writeIAMPermissions(&b, perms)
		b.WriteString("}\n")
		marked++
	}
	b.WriteString("}\n")
	return b.String(), marked
}

// dataSourceCUE declares a data source's DataSource kind in its group. Generation supplies the
// shared data source spec; the plugin declares its jsonData.
func dataSourceCUE(group, routes string) string {
	return strconv.Quote(group) + `: {
 versions: v0alpha1: {}
 kinds: DataSource: versions: v0alpha1: {
	// TODO(v3): describe the data source's settings (plugin.json jsonData) in spec.jsonData.
	schema: spec: jsonData: {...}
	secure: [{key: "*"}]
	query: {}
	health: {}` + routes + `
}
}
`
}

// legacySettingsRoot is the path of the settings object that manifestio.SettingsFromPluginJSON
// declares an app's plugin.json routes under.
const legacySettingsRoot = "/namespaces/{namespace}/app/{name}"

// cueMethods are the methods a CUE route can declare, besides "*".
var cueMethods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

// pluginJSONRoutes returns the routes field of a settings kind version for the routes that
// plugin.json declares, as manifestio converts them, so that generate --plugin-dir finds them
// compatible: the resources routes of a plugin with a backend, which answer
// every method, and the proxy routes. It returns "" if there are none. A route that CUE cannot
// declare, a route with no url, and plugin.json routes that do not convert, get a TODO(v3)
// comment, which it counts.
func pluginJSONRoutes(raw []byte) (string, int) {
	var fields map[string]jsontext.Value
	if json.Unmarshal(raw, &fields) != nil {
		return "", 0
	}
	paths, mismatch, err := convertPluginJSONRoutes(fields)
	if err != nil {
		return "\n" + todoMarker + "declare the routes of plugin.json: " + err.Error() + "\n", 1
	}
	if len(paths) == 0 {
		return "", 0
	}
	var b strings.Builder
	marked := 0
	b.WriteString("\n")
	if _, ok := paths["/resources"]; ok {
		b.WriteString("// The backend serves every method below resources, as plugin.json declares it.\n")
		b.WriteString("// Declare the routes it serves in their place once they are known, here or as\n")
		b.WriteString("// go-restful services named by goRestful on v0alpha1.\n")
	}
	if mismatch != "" {
		fmt.Fprintf(&b, "%sGrafana and these routes do not match %s alike: Grafana takes the first plugin.json route that matches, "+
			"with what follows a final * as the forwarded path. Each route below is converted on its own: check the ones that match it.\n", todoMarker, mismatch)
		marked++
	}
	noURL := make(map[string]bool)
	b.WriteString("routes: {\n")
	for _, rel := range slices.Sorted(maps.Keys(paths)) {
		props := paths[rel]
		for _, slot := range operationSlots(&props) {
			if target, ok := proxyTarget(*slot); ok && target.URL == "" {
				noURL[strings.TrimSuffix(strings.TrimPrefix(rel, "/proxy"), "/")] = true
				*slot = nil
			}
		}
		ops := map[string]*spec3.Operation{
			http.MethodGet: props.Get, http.MethodPost: props.Post, http.MethodPut: props.Put,
			http.MethodPatch: props.Patch, http.MethodDelete: props.Delete,
		}
		other := map[string]*spec3.Operation{http.MethodHead: props.Head, http.MethodOptions: props.Options, http.MethodTrace: props.Trace}
		narrower := hasNarrower(paths, rel)
		if anyMethod(props) && !narrower {
			// One operation answers every method, as plugin.json forwards them all.
			fmt.Fprintf(&b, "%s: \"*\": %s\n", strconv.Quote(rel), cueRoute(props.Get))
			continue
		}
		for _, m := range cueMethods {
			if op := ops[m]; op != nil {
				fmt.Fprintf(&b, "%s: %s: %s\n", strconv.Quote(rel), m, cueRoute(op))
			}
		}
		for _, m := range []string{http.MethodHead, http.MethodOptions, http.MethodTrace} {
			if other[m] != nil {
				if narrower {
					fmt.Fprintf(&b, "%splugin.json forwards %s %s, which only \"*\" declares, and \"*\" here would take HEAD requests from the routes below it.\n", todoMarker, m, rel)
				} else {
					fmt.Fprintf(&b, "%splugin.json forwards %s %s, which a CUE route cannot declare. The path declares each of its methods, "+
						"not \"*\", which would forward every method with one route.\n", todoMarker, m, rel)
				}
				marked++
			}
		}
	}
	for _, path := range slices.Sorted(maps.Keys(noURL)) {
		fmt.Fprintf(&b, "%splugin.json declares the route %s with no url: Grafana forwards it nowhere, and checks its role and action "+
			"for no other call. Declare the route it stands for here, or remove it from plugin.json.\n", todoMarker, path)
		marked++
	}
	b.WriteString("}")
	return b.String(), marked
}

// convertPluginJSONRoutes converts the routes of a plugin.json as manifestio does, and returns
// them relative to the settings object: a data source's with manifestio.FromPluginJSON, which
// declares them on its DataSource kind, and any other's as an app's, with
// manifestio.SettingsFromPluginJSON, which also reads app IDs without -app. When Grafana would
// match a request to a different route than the converted routes do, or forward a different path,
// the conversion fails. It then converts each route alone and keeps the first declaration of each
// path and method, as plugin.json does, and returns the request that matches differently.
func convertPluginJSONRoutes(fields map[string]jsontext.Value) (map[string]spec3.PathProps, string, error) {
	var pluginType string
	_ = json.Unmarshal(fields["type"], &pluginType) // the caller has read plugin.json
	convert := func(fields map[string]jsontext.Value) (map[string]spec3.PathProps, error) {
		if pluginType != "datasource" {
			fields["type"] = jsontext.Value(`"app"`)
		}
		raw, err := json.Marshal(fields, json.Deterministic(true))
		if err != nil {
			return nil, err
		}
		if pluginType == "datasource" {
			m, err := manifestio.FromPluginJSON(bytes.NewReader(raw))
			if err != nil {
				return nil, err
			}
			return m.APIs[0].Kinds["DataSource"].Versions["v0alpha1"].Routes, nil
		}
		group, err := manifestio.SettingsFromPluginJSON(bytes.NewReader(raw), nil)
		if err != nil {
			return nil, err
		}
		paths := make(map[string]spec3.PathProps)
		for _, v := range group.Versions {
			for key, props := range v.OpenAPI.Paths {
				if rel, ok := strings.CutPrefix(key, legacySettingsRoot); ok {
					paths[rel] = props
				}
			}
		}
		return paths, nil
	}
	paths, err := convert(maps.Clone(fields))
	const legacyMatching = " changes legacy matching or the forwarded wildcard path"
	if err == nil || !strings.HasSuffix(err.Error(), legacyMatching) {
		return paths, "", err
	}
	mismatch := strings.TrimSuffix(strings.TrimPrefix(err.Error(), "plugin.json proxy routes: "), legacyMatching)
	var list []jsontext.Value
	if err := json.Unmarshal(fields["routes"], &list); err != nil {
		return nil, "", err
	}
	merged := make(map[string]spec3.PathProps)
	for _, route := range list {
		one := maps.Clone(fields)
		one["routes"] = jsontext.Value("[" + string(route) + "]")
		paths, err := convert(one)
		if err != nil {
			return nil, "", err
		}
		for key, props := range paths {
			m := merged[key]
			to := operationSlots(&m)
			for method, from := range operationSlots(&props) {
				if *to[method] == nil {
					*to[method] = *from
				}
			}
			merged[key] = m
		}
	}
	return merged, mismatch, nil
}

// hasNarrower reports whether another path lies below a path that ends in a wildcard, such as
// /proxy/api/v1 below /proxy/api/{path:*}. Its GET answers HEAD requests, so the wildcard's
// operations cannot be "*", which declares HEAD too: ServeMux would find both patterns equally
// specific.
func hasNarrower(paths map[string]spec3.PathProps, key string) bool {
	base, ok := strings.CutSuffix(key, "/{path:*}")
	if !ok {
		return false
	}
	for other := range paths {
		if other != key && strings.HasPrefix(other, base+"/") {
			return true
		}
	}
	return false
}

// operationSlots returns the operations of a path item by method.
func operationSlots(props *spec3.PathProps) map[string]**spec3.Operation {
	return map[string]**spec3.Operation{
		http.MethodGet: &props.Get, http.MethodPut: &props.Put, http.MethodPost: &props.Post, http.MethodDelete: &props.Delete,
		http.MethodOptions: &props.Options, http.MethodHead: &props.Head, http.MethodPatch: &props.Patch, http.MethodTrace: &props.Trace,
	}
}

// proxyTarget returns the proxy configuration of an operation that plugin.json conversion
// declares, if it has one.
func proxyTarget(op *spec3.Operation) (routes.ProxyTarget, bool) {
	if op == nil {
		return routes.ProxyTarget{}, false
	}
	target, ok := op.Extensions[routes.ExtensionProxy].(routes.ProxyTarget)
	return target, ok
}

// anyMethod reports whether one operation of props answers every method: a GET that declares
// routes.ExtensionAnyMethod, or the same proxy target for GET, POST, PUT, PATCH, DELETE and
// OPTIONS, as plugin.json declares a route without a method.
func anyMethod(props spec3.PathProps) bool {
	if props.Get != nil && routes.IsAnyMethod(props.Get) {
		return true
	}
	ops := []*spec3.Operation{props.Get, props.Post, props.Put, props.Patch, props.Delete, props.Options}
	for _, op := range ops {
		if op == nil || !reflect.DeepEqual(op.Extensions[routes.ExtensionProxy], props.Get.Extensions[routes.ExtensionProxy]) {
			return false
		}
	}
	return props.Head == nil && props.Trace == nil
}

// cueRoute returns the CUE route of a converted plugin.json operation, with its proxy target.
func cueRoute(op *spec3.Operation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "{\noperationId: %s\n", strconv.Quote(op.OperationId))
	if target, ok := op.Extensions[routes.ExtensionProxy]; ok {
		if data, err := json.Marshal(target, json.Deterministic(true)); err == nil {
			fmt.Fprintf(&b, "extensions: %s: %s\n", strconv.Quote(routes.ExtensionProxy), data)
		}
	}
	b.WriteString("request: {}\nresponse: {[string]: _}\n}")
	return b.String()
}

// noteV0Kinds replaces the plugin.json findings of each plugin that writeV0Kinds writes a kinds
// package for: migrate declares its settings and routes in CUE, and generate writes
// plugin.api.json.
func (p *project) noteV0Kinds(root string) {
	for _, t := range v0KindsTargets(root, p) {
		what := "the app's `Settings` kind, in the group named by its ID"
		if t.pj.Type == "datasource" {
			what = "the data source's `DataSource` kind, in `" + t.pj.group() + "`"
		}
		writes := "`" + path.Join(path.Dir(t.file), "plugin.api.json") + "`"
		if t.goGen != "" {
			writes = "`" + t.goGen + "` and " + writes
		}
		f := Finding{
			Name: "Plugin kinds", Action: ActionManual, Guide: v0Guide + "#plugin-kinds",
			Note: "Without `--check`, migrate writes `" + t.dir + "/plugin.cue` with " + what + ", and the routes plugin.json declares. " +
				"Describe the settings in its schema, then run `" + generateCommand(root, t.dir) + "`, which writes " + writes + ".",
			Uses: []Pos{{File: t.file, Line: 1}},
		}
		i := slices.IndexFunc(p.findings, func(old Finding) bool {
			return (old.Name == "Plugin API manifest" || old.Name == "Included data source") && len(old.Uses) > 0 && old.Uses[0].File == t.file
		})
		if i >= 0 {
			p.findings[i] = f
		} else {
			p.findings = append(p.findings, f)
		}
		if f, ok := iamFinding(t.file, t.raw, t.dir, v0Guide+"#plugin-kinds"); ok {
			p.findings = append(p.findings, f)
		}
	}
}

// v0ManageType returns the type of plugin that the main module's v0 Manage calls serve: "app"
// for app.Manage and "datasource" for datasource.Manage. It returns "" for neither or both.
func v0ManageType(pkgs []*packages.Package) string {
	found := make(map[string]bool)
	for _, pkg := range pkgs {
		if pkg.Module == nil || !pkg.Module.Main || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					if fn := typeutil.Callee(pkg.TypesInfo, call); fn != nil && fn.Pkg() != nil {
						switch fn.Pkg().Path() + "." + fn.Name() {
						case v0AppManage:
							found["app"] = true
						case v0DatasourceManage:
							found["datasource"] = true
						}
					}
				}
				return true
			})
		}
	}
	if len(found) != 1 {
		return ""
	}
	for t := range found {
		return t
	}
	return ""
}

// pickPluginJSON chooses the plugin.json of the plugin that the Go code serves, when the project
// has several, such as an app that includes a data source: the one of the type its v0 Manage call
// serves, with a backend if one has. Otherwise it keeps scanProject's choice.
func (p *project) pickPluginJSON(root, manage string) {
	if manage == "" || len(p.pluginJSONs) < 2 {
		return
	}
	best, score := "", -1
	for _, rel := range p.pluginJSONs {
		pj, _, ok := readV0Plugin(root, rel)
		if !ok || pj.Type != manage {
			continue
		}
		s := 0
		if pj.Backend {
			s += 2
		}
		if rel == p.pluginJSON {
			s++
		}
		if s > score {
			best, score = rel, s
		}
	}
	if best != "" {
		p.pluginJSON = best
	}
}

// pluginID returns the ID in the plugin.json of the plugin that the Go code serves, or "".
func (p *project) pluginID(root string) string {
	if p.pluginJSON == "" {
		return ""
	}
	pj, _, _ := readV0Plugin(root, p.pluginJSON)
	return pj.ID
}
