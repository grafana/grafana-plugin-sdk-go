package migrate

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"cuelang.org/go/cue/format"
	"golang.org/x/mod/modfile"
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

// v0KindsPlugin returns the plugin.json of a plugin that gets the kinds package from
// writeV0Kinds: an app or data source with a Go module and no CUE sources, no kinds directory
// yet, and no plugin.api.json or app-sdk manifest beside plugin.json, which the manifest command
// converts instead.
func v0KindsPlugin(root string, p *project) (v0Plugin, []byte, bool) {
	if p.pluginJSON == "" || len(p.cue) > 0 || !fileExists(filepath.Join(root, "go.mod")) || fileExists(filepath.Join(root, v0KindsDir)) {
		return v0Plugin{}, nil, false
	}
	dir := filepath.Join(root, filepath.Dir(p.pluginJSON))
	if fileExists(filepath.Join(dir, "plugin.api.json")) || fileExists(filepath.Join(dir, "app-sdk-manifest.json")) {
		return v0Plugin{}, nil, false
	}
	raw, err := os.ReadFile(filepath.Join(root, p.pluginJSON)) // #nosec G304 -- the project's plugin.json
	if err != nil {
		return v0Plugin{}, nil, false
	}
	var pj v0Plugin
	if json.Unmarshal(raw, &pj) != nil || pj.ID == "" || (pj.Type != "app" && pj.Type != "datasource") {
		return v0Plugin{}, nil, false
	}
	return pj, raw, true
}

// writeV0Kinds writes the CUE package that v3 generates from, for a plugin that has none: a
// plugin.cue with the plugin's settings kind, a Settings kind for an app or a DataSource kind for a
// data source, and the routes its plugin.json declares; a config.cue; and cue.mod. It updates p
// so that the Go rewrite finds the packages that v3 generates. It returns the files it wrote and
// the number of TODO(v3) comments in them.
func writeV0Kinds(root string, p *project) ([]string, int, error) {
	pj, raw, ok := v0KindsPlugin(root, p)
	if !ok {
		return nil, 0, nil
	}
	gomod, err := os.ReadFile(filepath.Join(root, "go.mod")) // #nosec G304 -- the project's go.mod
	if err != nil {
		return nil, 0, err
	}
	module := modfile.ModulePath(gomod)
	if module == "" {
		return nil, 0, nil
	}
	pluginCUE, marked := v0PluginCUE(pj, raw)
	manifestPath := path.Join(path.Dir(p.pluginJSON), "plugin.api.json")
	files := []struct{ name, text string }{
		{"cue.mod/module.cue", fmt.Sprintf("module: %s\nlanguage: version: \"v0.11.0\"\n", strconv.Quote(module+"/"+v0KindsDir))},
		{"config.cue", "package kinds\n\n// Generation settings. Paths are relative to the module root: generate with\n" +
			"// go tool grafana-plugin-sdk generate --source kinds\nconfig: {\n" +
			"codegen: goGenPath: \"pkg/apis/\"\n" +
			"definitions: pluginManifestPath: " + strconv.Quote(manifestPath) + "\n}\n"},
		{"plugin.cue", pluginCUE},
	}
	var written []string
	for _, f := range files {
		out := []byte(f.text)
		if strings.HasSuffix(f.name, ".cue") {
			if out, err = format.Source(out); err != nil {
				return nil, 0, fmt.Errorf("%s: %w", f.name, err)
			}
		}
		rel := path.Join(v0KindsDir, f.name)
		file := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			return nil, 0, err
		}
		if err := os.WriteFile(file, out, 0o600); err != nil { // #nosec G703 -- a new directory in the project
			return nil, 0, err
		}
		written = append(written, rel)
	}
	p.cue = append(p.cue, path.Join(v0KindsDir, "config.cue"), path.Join(v0KindsDir, "plugin.cue"))
	p.config = &Pos{File: path.Join(v0KindsDir, "config.cue"), Line: 6} // its codegen field
	p.goGenPath = "pkg/apis/"
	return written, marked, nil
}

// v0PluginCUE returns the plugin.cue that writeV0Kinds writes.
func v0PluginCUE(pj v0Plugin, raw []byte) (string, int) {
	routes, marked := pluginJSONRoutes(raw)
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
	b.WriteString("}\n}\n")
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
// declares plugin.json routes under.
const legacySettingsRoot = "/namespaces/{namespace}/app/{name}"

// cueMethods are the methods a CUE route can declare, besides "*".
var cueMethods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

// pluginJSONRoutes returns the routes field of a settings kind version for the routes that
// plugin.json declares, as manifestio.SettingsFromPluginJSON converts them, so that generate
// --plugin-dir finds them compatible: the resources routes of a plugin with a backend, which answer
// every method, and the proxy routes. It returns "" if there are none. A route that CUE cannot
// declare, or plugin.json routes that do not convert, get a TODO(v3) comment, which it counts.
func pluginJSONRoutes(raw []byte) (string, int) {
	// The conversion reads apps; the routes of a data source convert the same way.
	var fields map[string]jsontext.Value
	if json.Unmarshal(raw, &fields) != nil {
		return "", 0
	}
	fields["type"] = jsontext.Value(`"app"`)
	app, err := json.Marshal(fields, json.Deterministic(true))
	if err != nil {
		return "", 0
	}
	group, err := manifestio.SettingsFromPluginJSON(bytes.NewReader(app), nil)
	if err != nil {
		return "\n" + todoMarker + "declare the routes of plugin.json: " + err.Error() + "\n", 1
	}
	var paths map[string]spec3.PathProps
	for _, v := range group.Versions {
		paths = v.OpenAPI.Paths
	}
	if len(paths) == 0 {
		return "", 0
	}
	var b strings.Builder
	marked := 0
	b.WriteString("\n")
	if _, ok := paths[legacySettingsRoot+"/resources"]; ok {
		b.WriteString("// The backend serves every method below resources, as plugin.json declares it.\n")
		b.WriteString("// Declare the routes it serves in their place once they are known, here or as\n")
		b.WriteString("// go-restful services named by goRestful on v0alpha1.\n")
	}
	b.WriteString("routes: {\n")
	for _, key := range slices.Sorted(maps.Keys(paths)) {
		rel, ok := strings.CutPrefix(key, legacySettingsRoot)
		if !ok {
			continue
		}
		props := paths[key]
		ops := map[string]*spec3.Operation{
			http.MethodGet: props.Get, http.MethodPost: props.Post, http.MethodPut: props.Put,
			http.MethodPatch: props.Patch, http.MethodDelete: props.Delete,
		}
		other := map[string]*spec3.Operation{http.MethodHead: props.Head, http.MethodOptions: props.Options, http.MethodTrace: props.Trace}
		if anyMethod(props) {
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
				fmt.Fprintf(&b, "%splugin.json forwards %s %s, which a CUE route cannot declare: declare it with \"*\".\n", todoMarker, m, rel)
				marked++
			}
		}
	}
	b.WriteString("}")
	return b.String(), marked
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

// noteV0Kinds replaces the plugin.json manifest finding of a plugin that writeV0Kinds writes
// kinds for: migrate declares its settings and routes in CUE, and generate writes plugin.api.json.
func (p *project) noteV0Kinds(pj v0Plugin) {
	what := "the app's `Settings` kind, in the group named by its ID"
	if pj.Type == "datasource" {
		what = "the data source's `DataSource` kind, in `" + pj.group() + "`"
	}
	f := Finding{
		Name: "Plugin kinds", Action: ActionManual, Guide: v0Guide + "#plugin-kinds",
		Note: "Without `--check`, migrate writes `" + v0KindsDir + "/plugin.cue` with " + what + ", and the routes plugin.json declares. " +
			"Describe the settings in its schema, then run `go tool grafana-plugin-sdk generate --source " + v0KindsDir + "`, " +
			"which writes `pkg/apis/` and `" + path.Join(path.Dir(p.pluginJSON), "plugin.api.json") + "`.",
		Uses: []Pos{{File: p.pluginJSON, Line: 1}},
	}
	for i, old := range p.findings {
		if old.Name == "Plugin API manifest" && len(old.Uses) > 0 && old.Uses[0].File == p.pluginJSON {
			p.findings[i] = f
			return
		}
	}
	p.findings = append(p.findings, f)
}
