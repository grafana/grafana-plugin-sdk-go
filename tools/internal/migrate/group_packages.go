package migrate

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/grafana/codejen"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/config"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/jennies"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// groupPackages maps the Go packages grafana-app-sdk generated with `grouping: "kind"`, one per
// kind and version (<goGenPath>/<kind>/<version>), and the per-group package it wrote for custom
// routes, to the package v3 generates for each group and version. It also maps the names in
// them: v3 prefixes a kind's schema types with the kind's name, so Spec becomes TodoSpec.
type groupPackages struct {
	moved map[string]string          // app-sdk package path to v3 package path
	kinds map[string]string          // app-sdk per-kind package path to the kind's Go name
	names map[string]map[string]bool // the exported names of each v3 package, by path
	dirs  []string                   // the app-sdk package directories that exist, relative to the module root
	gen   string                     // goGenPath, relative to the module root
	// group is the API group of each app-sdk and v3 generated package, by path.
	group map[string]string
	// version is the API version of each app-sdk per-kind and v3 generated package, by path.
	version map[string]string
	// hooks are the admission hooks the CUE declares, by API group and kind.
	hooks map[string]map[string]sdkmanifest.KindHooks
	// manifest is the path of the generated manifestdata package, whose PluginManifest()
	// declares the plugin and its API groups.
	manifest string
}

// kindOf returns the API group and kind of a call to a generated kind function: app-sdk's
// Kind() in a per-kind package, or v3's <Kind>Kind().
func (g *groupPackages) kindOf(pkgPath, name string) (group, kind string, ok bool) {
	if g == nil || g.group[pkgPath] == "" {
		return "", "", false
	}
	if k := g.kinds[pkgPath]; k != "" && name == "Kind" {
		return g.group[pkgPath], k, true
	}
	if k, found := strings.CutSuffix(name, "Kind"); found && k != "" && g.names[pkgPath][name] {
		return g.group[pkgPath], k, true
	}
	return "", "", false
}

// emptyOpenAPI stands in for the routes of a goRestful package: only the package names and
// versions matter here, and migrate runs no Go code.
var emptyOpenAPI = []byte(`{"openapi":"3.0.0","info":{"title":"migrate","version":"0"},"paths":{}}`)

// loadGroupPackages reads the CUE sources that rewriteCUE wrote, as generate does, and
// generates the Go types, kinds and clients in memory to learn the names v3 writes. It returns
// nil if the project has no codegen config, generates no Go, or its CUE does not parse yet.
func loadGroupPackages(root string, p *project, module string) *groupPackages {
	if p.config == nil {
		return nil
	}
	source, err := cuekind.LoadCue(os.DirFS(filepath.Join(root, filepath.Dir(p.config.File))))
	if err != nil {
		return nil
	}
	cfg, err := config.Load(source, "config")
	if err != nil || !cfg.Codegen.GoEnabled {
		return nil
	}
	cueParser, err := cuekind.NewParser(source)
	if err != nil {
		return nil
	}
	cueParser.GoRestful = func(string, string, string) ([]byte, error) { return emptyOpenAPI, nil }
	apis, err := cueParser.ParseGroups()
	if err != nil {
		return nil
	}
	if cfg.Codegen.GoModule != "" {
		module = cfg.Codegen.GoModule
	}
	genPath := cfg.Codegen.GoModGenPath
	if genPath == "" {
		genPath = cfg.Codegen.GoGenPath
	}
	prefix := generatedPrefix(module, genPath)
	names, err := generatedExports(apis, module, genPath, prefix)
	if err != nil {
		return nil
	}
	g := &groupPackages{moved: map[string]string{}, kinds: map[string]string{}, names: names, gen: strings.Trim(cfg.Codegen.GoGenPath, "/"),
		group: map[string]string{}, version: map[string]string{}, hooks: map[string]map[string]sdkmanifest.KindHooks{}, manifest: prefix + "/manifestdata"}
	var fullGroup, version string
	move := func(old, to, kind string) {
		g.group[to] = fullGroup
		g.version[to] = version
		if kind != "" {
			g.version[old] = version
		}
		if old == to || names[old] != nil {
			return // v3 writes a package at the same path
		}
		g.moved[old] = to
		g.group[old] = fullGroup
		if kind != "" {
			g.kinds[old] = kind
		}
	}
	for _, api := range apis {
		fullGroup = api.FullGroup
		g.hooks[api.FullGroup] = api.Hooks
		short := strings.NewReplacer(".", "", "-", "").Replace(
			strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(api.FullGroup, ".ext.grafana.app"), ".ext.grafana.com"), ".grafana.app"))
		for _, v := range api.SortedVersions() {
			version = v.Name
			to := prefix + "/" + filepath.ToSlash(jennies.GetGeneratedGoTypePath(api.Group, v.Name))
			move(prefix+"/"+jennies.ToPackageName(short)+"/"+jennies.ToPackageName(v.Name), to, "")
			for _, k := range v.Kinds {
				move(prefix+"/"+jennies.ToPackageName(strings.ToLower(k.Kind))+"/"+jennies.ToPackageName(v.Name), to, k.Kind)
			}
		}
	}
	for _, old := range sortedKeys(keys(g.moved)) {
		dir := filepath.Join(g.gen, filepath.FromSlash(strings.TrimPrefix(old, prefix+"/")))
		if fi, err := os.Stat(filepath.Join(root, dir)); err == nil && fi.IsDir() {
			g.dirs = append(g.dirs, dir)
		}
	}
	return g
}

// generatedExports returns the exported top-level names of each Go package that generate
// writes for apis, by import path.
func generatedExports(apis []*codegen.GroupDefinition, module, genPath, prefix string) (map[string]map[string]bool, error) {
	routes := codejen.JennyListWithNamer(func(g *codegen.GroupDefinition) string { return g.FullGroup })
	routes.Append(
		&jennies.CustomRouteGoTypesJenny{AnyAsInterface: true, SkipImportsProcess: true},
		&jennies.ClientJenny{SkipImportsProcess: true},
	)
	var files codejen.Files
	for _, gen := range []*codejen.JennyList[*codegen.GroupDefinition]{cuekind.ResourceGenerator(module, genPath, false), routes} {
		f, err := gen.Generate(apis...)
		if err != nil {
			return nil, err
		}
		files = append(files, f...)
	}
	names := make(map[string]map[string]bool)
	fset := token.NewFileSet()
	for _, f := range files {
		if path.Ext(f.RelativePath) != ".go" {
			continue
		}
		file, err := parser.ParseFile(fset, f.RelativePath, f.Data, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		pkg := prefix + "/" + path.Dir(filepath.ToSlash(f.RelativePath))
		if names[pkg] == nil {
			names[pkg] = make(map[string]bool)
		}
		for _, d := range file.Decls {
			for _, n := range declNames(d) {
				if ast.IsExported(n) {
					names[pkg][n] = true
				}
			}
		}
	}
	return names, nil
}

// declNames returns the top-level names a declaration declares; methods have none.
func declNames(d ast.Decl) []string {
	var out []string
	switch d := d.(type) {
	case *ast.FuncDecl:
		if d.Recv == nil {
			out = append(out, d.Name.Name)
		}
	case *ast.GenDecl:
		for _, s := range d.Specs {
			switch s := s.(type) {
			case *ast.TypeSpec:
				out = append(out, s.Name.Name)
			case *ast.ValueSpec:
				for _, n := range s.Names {
					out = append(out, n.Name)
				}
			}
		}
	}
	return out
}

// rename returns the name v3 writes for name, a name of the app-sdk package old, and whether
// v3 writes one. A name of a package that does not move is kept.
func (g *groupPackages) rename(old, name string) (string, bool) {
	to, ok := g.moved[old]
	if !ok {
		return name, true
	}
	candidates := []string{name}
	if kind := g.kinds[old]; kind != "" {
		switch name {
		case "Kind", "Schema":
			candidates = []string{kind + "Kind"}
		default:
			candidates = append(candidates, kind+name)
			if rest, ok := strings.CutPrefix(name, "New"); ok {
				candidates = append(candidates, "New"+kind+rest)
			}
		}
	}
	for _, c := range candidates {
		if g.names[to][c] {
			return c, true
		}
	}
	return name, false
}

// removeOld deletes the files app-sdk generated in the package directories that moved, and the
// directories left empty, and app-sdk's manifest in manifestdata, which imports those packages.
// It keeps other files, and returns the files it deleted.
func (g *groupPackages) removeOld(root string) ([]string, error) {
	var removed []string
	if len(g.dirs) == 0 {
		return nil, nil
	}
	manifests := filepath.Join(g.gen, "manifestdata")
	if entries, err := os.ReadDir(filepath.Join(root, manifests)); err == nil {
		for _, e := range entries {
			rel := filepath.Join(manifests, e.Name())
			if !staleGenerated(filepath.ToSlash(rel)) || !strings.HasSuffix(e.Name(), "_manifest.go") || !appSDKGenerated(filepath.Join(root, rel)) {
				continue
			}
			if err := os.Remove(filepath.Join(root, rel)); err != nil {
				return nil, err
			}
			removed = append(removed, filepath.ToSlash(rel))
		}
	}
	for _, dir := range g.dirs {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			rel := filepath.Join(dir, e.Name())
			if e.IsDir() || !appSDKGenerated(filepath.Join(root, rel)) {
				continue
			}
			if err := os.Remove(filepath.Join(root, rel)); err != nil {
				return nil, err
			}
			removed = append(removed, filepath.ToSlash(rel))
		}
		// Remove the version directory and then the kind directory, if nothing is left in them.
		if os.Remove(filepath.Join(root, dir)) == nil {
			_ = os.Remove(filepath.Join(root, filepath.Dir(dir)))
		}
	}
	slices.Sort(removed)
	return removed, nil
}

// appSDKGenerated reports whether a file in an app-sdk generated package was written by its
// generator: a _gen.go file, a file with a generated-code header, or the constants.go that
// declares the package's GroupVersion.
func appSDKGenerated(name string) bool {
	base := filepath.Base(name)
	if strings.HasSuffix(base, "_gen.go") || strings.HasSuffix(base, ".gen.go") {
		return true
	}
	if filepath.Ext(base) != ".go" {
		return false
	}
	file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ParseComments|parser.PackageClauseOnly)
	if err != nil {
		return false
	}
	if ast.IsGenerated(file) || generatedHeader(file) {
		return true
	}
	if base != "constants.go" {
		return false
	}
	full, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
	if err != nil {
		return false
	}
	for _, d := range full.Decls {
		if slices.Contains(declNames(d), "GroupVersion") {
			return true
		}
	}
	return false
}
