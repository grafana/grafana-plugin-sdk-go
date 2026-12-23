package migrate

import (
	"cmp"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Verdict sums up a check.
type Verdict string

const (
	// VerdictReady means the plugin can be ported now. Some uses may need changes by hand.
	VerdictReady Verdict = "ready"
	// VerdictDecide means the app can be ported only if it can do without what v3
	// does not have yet, such as its watchers and reconcilers.
	VerdictDecide Verdict = "decide"
	// VerdictBlocked means modules the plugin depends on must move to v3 first, or the plugin
	// uses what v3 does not support yet.
	VerdictBlocked Verdict = "blocked"
	// VerdictStay means the plugin uses what v3 does not have, and should stay on the source SDK.
	VerdictStay Verdict = "stay"
)

// Options configures a check.
type Options struct {
	// Dir is the directory to load packages from. Empty means the current directory.
	Dir string
	// Env is the environment of the go command. Nil means the current environment.
	Env []string
	// Patterns are the packages to check. Empty means ./...
	Patterns []string
}

// Pos is a place in the plugin's code.
type Pos struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

func (p Pos) String() string { return p.File + ":" + strconv.Itoa(p.Line) }

// Finding is a package or name of the source SDK and where the plugin uses it.
type Finding struct {
	// Name is the import path or the name, such as
	// github.com/grafana/grafana-app-sdk/simple.AppManagedKind.Watcher.
	Name   string `json:"name"`
	Action Action `json:"action"`
	// To is the v3 import path or name, for the move action.
	To    string `json:"to,omitempty"`
	Note  string `json:"note,omitempty"`
	Guide string `json:"guide,omitempty"`
	Uses  []Pos  `json:"uses"`
}

// loaded is a plugin's packages, loaded with type information.
type loaded struct {
	src      *source
	dir      string // the directory the packages were loaded from
	root     string // the main module's directory
	patterns []string
	pkgs     []*packages.Package
	// noGo is set for a frontend-only plugin: a directory with CUE sources or a plugin.json, and
	// no Go module.
	noGo bool
	// noCUE is set for a frontend-only plugin without CUE sources.
	noCUE bool
}

func load(opts Options) (*loaded, error) {
	src := rules
	patterns := opts.Patterns
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	dir, err := filepath.Abs(cmp.Or(opts.Dir, "."))
	if err != nil {
		return nil, err
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedImports | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedModule,
		Dir:   dir,
		Env:   opts.Env,
		Tests: true,
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(pkgs, func(p *packages.Package) bool { return len(p.GoFiles) > 0 }) {
		// A frontend-only plugin has no Go module: only its CUE sources, or the APIs its
		// plugin.json declares, move.
		if !fileExists(filepath.Join(dir, "go.mod")) && (hasCUE(dir) || hasPluginJSON(dir)) {
			return &loaded{src: src, dir: dir, root: dir, patterns: patterns, noGo: true, noCUE: !hasCUE(dir)}, nil
		}
		msg := fmt.Sprintf("no Go packages match %s in %s", strings.Join(patterns, " "), dir)
		if len(pkgs) > 0 && len(pkgs[0].Errors) > 0 {
			msg += ": " + pkgs[0].Errors[0].Msg
		}
		return nil, errors.New(msg)
	}
	// Paths are reported from the module root, where the codegen config and go.mod are.
	root := dir
	for _, pkg := range pkgs {
		if pkg.Module != nil && pkg.Module.Main && pkg.Module.Dir != "" {
			root = pkg.Module.Dir
			break
		}
	}
	return &loaded{src: src, dir: dir, root: root, patterns: patterns, pkgs: pkgs}, nil
}

// Dependency is a module the plugin depends on that imports grafana-app-sdk or plugin SDK v0.
// It must move to v3 first, or be replaced.
type Dependency struct {
	Module  string   `json:"module"`
	Version string   `json:"version,omitempty"`
	Imports []string `json:"imports"`
	// UsedAt are the plugin's own imports of the module's packages.
	UsedAt []Pos `json:"usedAt,omitempty"`
	// Replace says how the plugin can do without the module. Empty means the module has to move
	// to v3 first.
	Replace string `json:"replace,omitempty"`

	onlyMain bool // only the plugin's own packages import the module
}

// grafanaApps is the path of Grafana's app modules, which hold the kinds of Grafana's own APIs.
const grafanaApps = "github.com/grafana/grafana/apps/"

// Report is the result of a check.
type Report struct {
	// From are the SDKs the plugin uses: "v0" for plugin SDK v0, "app-sdk" for grafana-app-sdk.
	From    []string `json:"from"`
	Title   string   `json:"title"`
	Guide   string   `json:"guide"`
	Verdict Verdict  `json:"verdict"`
	// Imports are the packages of the source SDK, plugin SDK v0 and Kubernetes that
	// the plugin's own code imports.
	Imports []Finding `json:"imports"`
	// Symbols are uses of names that need more than a new import path.
	Symbols []Finding `json:"symbols"`
	// Dependencies are modules that still import grafana-app-sdk or plugin SDK v0.
	Dependencies []Dependency `json:"dependencies"`
	// Generated are generated files that use the source SDK. Regenerating them with
	// the v3 CLI replaces them, so their uses are not listed.
	Generated []string `json:"generated"`
	// Copied are generated files that use the source SDK, outside the codegen config's
	// goGenPath: code generated from kinds the plugin does not define, such as a copy of one of
	// Grafana's kinds. A plugin generates code only for the kinds it hosts.
	Copied []string `json:"copied"`
	// Stale are generated files that v3 codegen no longer writes. Delete them after regenerating.
	Stale []string `json:"stale"`
	// Project are changes to files other than the Go packages: the codegen config, build
	// scripts and go.mod.
	Project []Finding `json:"project"`
	// LoadErrors are errors from loading the packages. A plugin that does not build
	// is checked only in part.
	LoadErrors []string `json:"loadErrors,omitempty"`
	// NoGoModule is set for a frontend-only app, with CUE sources and no Go module: only the
	// CUE sources and the build scripts move.
	NoGoModule bool `json:"noGoModule,omitempty"`
	// NoCUE is set for a frontend-only plugin without CUE sources either: only the APIs its
	// plugin.json declares move, to plugin.api.json.
	NoCUE bool `json:"noCUE,omitempty"`
}

// Check reports what a plugin uses of the source SDK and where each use goes in v3.
// It changes nothing.
func Check(opts Options) (*Report, error) {
	l, err := load(opts)
	if err != nil {
		return nil, err
	}
	src, dir, root, pkgs, patterns := l.src, l.dir, l.root, l.pkgs, l.patterns
	proj, err := scanProject(root, appSDKGuide)
	if err != nil {
		return nil, err
	}
	proj.pickPluginJSON(root, v0ManageType(pkgs))
	proj.noteV0Kinds(root)

	c := &checker{
		src:        src,
		dir:        root,
		goGenPath:  proj.goGenPath,
		findings:   make(map[string]*Finding),
		seen:       make(map[string]bool),
		generated:  make(map[string]bool),
		copied:     make(map[string]bool),
		stale:      make(map[string]bool),
		importUses: make(map[string]map[Pos]bool),
		chained:    make(map[token.Position]bool),
		errors:     make(map[string]bool),
	}
	for _, s := range proj.stale {
		c.stale[s] = true
	}
	for _, pkg := range pkgs {
		for _, e := range pkg.Errors {
			c.errors[e.Error()] = true
		}
		c.checkPackage(pkg)
	}
	// Mage files have a build tag, so packages.Load leaves them out. Only their imports matter.
	fset := token.NewFileSet()
	for _, name := range proj.mage {
		file, err := parseImports(fset, name)
		if err != nil {
			c.errors[err.Error()] = true
			continue
		}
		c.checkImports(fset, nil, file, false)
	}

	var deps []Dependency
	if !l.noGo {
		if deps, err = dependencies(dir, opts.Env, patterns); err != nil {
			return nil, err
		}
	}
	for i := range deps {
		d := &deps[i]
		d.UsedAt = c.usesOf(d.Module)
		if app, ok := strings.CutPrefix(d.Module, grafanaApps); ok && d.onlyMain && len(d.UsedAt) > 0 {
			d.Replace = fmt.Sprintf("It holds the kinds of Grafana's %s app. A plugin generates code only for the "+
				"kinds it hosts: until the %s app publishes a shared v3 client, call its APIs with "+
				"`resourceclient.NewSchemalessClient` and `resource.UntypedObject`, and drop the module.", app, app)
		}
	}
	r := c.report(deps)
	r.Project = proj.findings
	r.NoGoModule = l.noGo
	r.Title, r.Guide = describeSources(r.From)
	switch {
	case l.noCUE:
		r.NoCUE = true
		r.Title = "a frontend plugin"
	case l.noGo:
		r.From = []string{sourceAppSDK} // a frontend-only app has only app-sdk's CUE kinds
		r.Title, r.Guide = describeSources(r.From)
	}
	return r, nil
}

type checker struct {
	src        *source
	dir        string
	goGenPath  string              // the codegen config's goGenPath, or empty if unknown
	findings   map[string]*Finding // by kind ("import" or "symbol") and name
	seen       map[string]bool     // finding name and position, to drop the duplicates that test variants load
	generated  map[string]bool
	copied     map[string]bool
	stale      map[string]bool
	importUses map[string]map[Pos]bool // every import of the plugin's own files, by path
	chained    map[token.Position]bool // methods whose use is part of a chain with a rule of its own
	errors     map[string]bool
}

func (c *checker) checkPackage(pkg *packages.Package) {
	if pkg.Module != nil && !pkg.Module.Main {
		return
	}
	gen := generatedFiles(pkg)
	for _, file := range pkg.Syntax {
		name := c.rel(pkg.Fset.Position(file.Package).Filename)
		generated := gen[file]
		usesSDK := c.checkImports(pkg.Fset, pkg.TypesInfo, file, generated)
		if generated {
			switch {
			case staleGenerated(name):
				c.stale[name] = true
			case !usesSDK:
			case c.goGenPath != "" && !strings.HasPrefix(name, c.goGenPath):
				c.copied[name] = true
			default:
				c.generated[name] = true
			}
			continue
		}
		if pkg.TypesInfo == nil {
			continue
		}
		// A variable that holds obj.GetStaticMetadata() and is only read for fields with a
		// rewrite rule is rewritten as those fields' reads.
		for _, m := range metadataVars(c.src, pkg.TypesInfo, file) {
			pos := pkg.Fset.Position(m.method.Sel.Pos())
			c.chained[pos] = true
			for _, read := range m.reads {
				r, _ := metadataRule(c.src, read.Sel.Name)
				c.add("symbol", r, pos)
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				c.checkChain(pkg, x)
				c.checkSelector(pkg, x)
			case *ast.CompositeLit:
				c.checkCompositeLit(pkg, x)
			case *ast.BasicLit:
				pos := pkg.Fset.Position(x.Pos())
				if r, ok := literalRule(pos.Filename, x.Value); ok && x.Kind == token.STRING {
					c.add("literal", r, pos)
				}
			}
			return true
		})
	}
}

// checkImports records file's imports, and adds those the rules cover unless the file is
// generated. It reports whether the file imports a package the rules cover.
func (c *checker) checkImports(fset *token.FileSet, info *types.Info, file *ast.File, generated bool) bool {
	covered := false
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		pos := fset.Position(spec.Pos())
		if c.importUses[path] == nil {
			c.importUses[path] = make(map[Pos]bool)
		}
		c.importUses[path][Pos{File: c.rel(pos.Filename), Line: pos.Line}] = true
		r, ok := c.src.packageRule(path)
		if !ok {
			continue
		}
		covered = true
		if r.Action == ActionMove && info != nil && !c.followsPackage(info, file, spec, path) {
			// The import stays: each name the file uses from it is kept or moves to another
			// package, and the names are listed on their own.
			continue
		}
		if !generated {
			r.Name = path
			c.add("import", r, pos)
		}
	}
	return covered
}

// followsPackage reports whether file uses a name from the import spec that has no rule of
// its own, and so follows the package's. It reports true for an import with no uses it can
// see, such as a blank or dot import.
func (c *checker) followsPackage(info *types.Info, file *ast.File, spec *ast.ImportSpec, path string) bool {
	obj := info.Implicits[spec]
	if spec.Name != nil {
		obj = info.Defs[spec.Name]
	}
	pn, ok := obj.(*types.PkgName)
	if !ok {
		return true
	}
	used, follows := false, false
	ast.Inspect(file, func(n ast.Node) bool {
		x, ok := n.(*ast.SelectorExpr)
		if !ok || follows {
			return !follows
		}
		if id, ok := x.X.(*ast.Ident); ok && info.Uses[id] == pn {
			used = true
			if _, ok := c.src.symbolRule(path+"."+x.Sel.Name, info.Uses[x.Sel]); !ok {
				follows = true
			}
		}
		return true
	})
	return follows || !used
}

// usesOf returns where the plugin imports packages of module.
func (c *checker) usesOf(module string) []Pos {
	var ps []Pos
	for path, uses := range c.importUses {
		if path == module || strings.HasPrefix(path, module+"/") {
			for p := range uses {
				ps = append(ps, p)
			}
		}
	}
	sortPos(ps)
	return ps
}

func sortPos(ps []Pos) {
	slices.SortFunc(ps, func(a, b Pos) int {
		return cmp.Or(strings.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
	})
}

// checkSelector looks up x.Sel: a package-level name, a method or a field.
func (c *checker) checkSelector(pkg *packages.Package, x *ast.SelectorExpr) {
	info := pkg.TypesInfo
	pos := pkg.Fset.Position(x.Sel.Pos())
	sel, ok := info.Selections[x]
	if !ok {
		// A qualified identifier, pkg.Name.
		if obj := info.Uses[x.Sel]; obj != nil && obj.Pkg() != nil {
			c.addSymbol(obj.Pkg().Path()+"."+obj.Name(), obj, pos)
		}
		return
	}
	obj := sel.Obj()
	if fn, ok := obj.(*types.Func); ok {
		c.addSymbol("*."+fn.Name(), nil, pos)
		if recv := fn.Signature().Recv(); recv != nil {
			if path, typ, ok := namedType(recv.Type()); ok {
				c.addSymbol(path+"."+typ+"."+fn.Name(), nil, pos)
			}
		}
		return
	}
	if len(sel.Index()) == 1 { // a field of the type itself, not a promoted one
		if path, typ, ok := namedType(sel.Recv()); ok {
			c.addSymbol(path+"."+typ+"."+obj.Name(), nil, pos)
		}
	}
}

// checkCompositeLit looks up the fields set in a struct literal, such as Watcher in
// simple.AppManagedKind{Watcher: w}.
func (c *checker) checkCompositeLit(pkg *packages.Package, x *ast.CompositeLit) {
	tv, ok := pkg.TypesInfo.Types[x]
	if !ok {
		return
	}
	path, typ, ok := namedType(tv.Type)
	if !ok {
		return
	}
	for _, elt := range x.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if key, ok := kv.Key.(*ast.Ident); ok {
			c.addSymbol(path+"."+typ+"."+key.Name, nil, pkg.Fset.Position(key.Pos()))
		}
	}
}

// namedType returns the package path and name of t's named type, through pointers
// and aliases, and of the generic type an instance comes from.
func namedType(t types.Type) (path, name string, ok bool) {
	t = types.Unalias(t)
	if p, isPtr := t.(*types.Pointer); isPtr {
		t = types.Unalias(p.Elem())
	}
	n, isNamed := t.(*types.Named)
	if !isNamed || n.Obj().Pkg() == nil {
		return "", "", false
	}
	obj := n.Origin().Obj()
	return obj.Pkg().Path(), obj.Name(), true
}

func (c *checker) addSymbol(name string, obj types.Object, pos token.Position) {
	r, ok := c.src.symbolRule(name, obj)
	if !ok || c.chained[pos] {
		return
	}
	c.add("symbol", r, pos)
}

// checkChain looks up a field or method of what a method returns, such as
// obj.GetStaticMetadata().Name, which has a one-to-one replacement where the method alone does
// not. Rules for chains are named "*.<Method>().<Name>" or "*.<Method>().<Method>().<Name>".
// The method's own use is then not listed again.
func (c *checker) checkChain(pkg *packages.Package, x *ast.SelectorExpr) {
	// The calls x.Sel is chained to, from the outermost: in a.B().C().D, the calls C() and B().
	names := []string{x.Sel.Name}
	if sel, ok := pkg.TypesInfo.Selections[x]; ok && sel.Kind() == types.MethodVal {
		names[0] += "()"
	}
	var methods []token.Position
	for e := x.X; ; {
		call, ok := e.(*ast.CallExpr)
		if !ok || len(call.Args) > 0 {
			break
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			break
		}
		if _, isMethod := pkg.TypesInfo.Selections[sel]; !isMethod {
			break
		}
		pos := pkg.Fset.Position(sel.Sel.Pos())
		if c.chained[pos] {
			return // part of a longer chain that has a rule
		}
		names = append(names, sel.Sel.Name+"()")
		methods = append(methods, pos)
		e = sel.X
	}
	// The longest chain that ends at x.Sel and has a rule.
	slices.Reverse(names) // from the innermost call to x.Sel
	for i := range methods {
		if r, ok := c.src.symbolRule("*."+strings.Join(names[i:], "."), nil); ok {
			c.chained[methods[len(methods)-1-i]] = true
			c.add("symbol", r, methods[len(methods)-1-i])
			return
		}
	}
}

func (c *checker) add(kind string, r Rule, pos token.Position) {
	p := Pos{File: c.rel(pos.Filename), Line: pos.Line}
	key := kind + " " + r.Name
	if c.seen[key+" "+p.String()] {
		return
	}
	c.seen[key+" "+p.String()] = true
	f := c.findings[key]
	if f == nil {
		f = &Finding{Name: r.Name, Action: r.Action, To: r.To, Note: r.Note}
		switch {
		case r.Guide != "":
			f.Guide = r.Guide
		case r.Action != ActionUnmapped && isV0(r.Name):
			f.Guide = v0Guide
		}
		c.findings[key] = f
	}
	f.Uses = append(f.Uses, p)
}

func (c *checker) rel(file string) string {
	if r, err := filepath.Rel(c.dir, file); err == nil && !strings.HasPrefix(r, "..") {
		return filepath.ToSlash(r)
	}
	return filepath.ToSlash(file)
}

func (c *checker) report(deps []Dependency) *Report {
	r := &Report{
		From:         c.sources(),
		Imports:      []Finding{},
		Symbols:      []Finding{},
		Dependencies: deps,
		Generated:    sortedKeys(c.generated),
		Copied:       sortedKeys(c.copied),
		Stale:        sortedKeys(c.stale),
		Project:      []Finding{},
		LoadErrors:   sortedKeys(c.errors),
	}
	for key, f := range c.findings {
		sortPos(f.Uses)
		if strings.HasPrefix(key, "import ") {
			r.Imports = append(r.Imports, *f)
		} else {
			r.Symbols = append(r.Symbols, *f)
		}
	}
	for _, list := range [][]Finding{r.Imports, r.Symbols} {
		slices.SortFunc(list, func(a, b Finding) int {
			return cmp.Or(cmp.Compare(actionOrder(a.Action), actionOrder(b.Action)), strings.Compare(a.Name, b.Name))
		})
	}
	all := slices.Concat(r.Imports, r.Symbols)
	has := func(a Action) bool {
		return slices.ContainsFunc(all, func(f Finding) bool { return f.Action == a })
	}
	switch {
	case has(ActionStay):
		r.Verdict = VerdictStay
	case has(ActionBlocked), slices.ContainsFunc(deps, func(d Dependency) bool { return d.Replace == "" }):
		r.Verdict = VerdictBlocked
	case has(ActionDrop):
		r.Verdict = VerdictDecide
	default:
		r.Verdict = VerdictReady
	}
	return r
}

// The SDKs a plugin migrates from, as Report.From names them.
const (
	sourceV0     = "v0"
	sourceAppSDK = "app-sdk"
)

// sources returns the SDKs whose packages the plugin's own files import.
func (c *checker) sources() []string {
	var v0, app bool
	for path := range c.importUses {
		v0 = v0 || isV0(path)
		app = app || isAppSDK(path)
	}
	var from []string
	if v0 {
		from = append(from, sourceV0)
	}
	if app {
		from = append(from, sourceAppSDK)
	}
	return from
}

// describeSources returns the name of the SDKs a plugin migrates from, for the report's
// title, and the guide to follow.
func describeSources(from []string) (title, guide string) {
	switch {
	case slices.Equal(from, []string{sourceV0}):
		return "plugin SDK v0", v0Guide
	case slices.Equal(from, []string{sourceAppSDK}):
		return "grafana-app-sdk", appSDKGuide
	case len(from) == 0:
		return "plugin SDK v0 or grafana-app-sdk", guideBase + "README.md"
	default:
		return "plugin SDK v0 and grafana-app-sdk", guideBase + "README.md"
	}
}

// actionOrder sorts findings with the most serious first.
func actionOrder(a Action) int {
	return slices.Index([]Action{ActionStay, ActionBlocked, ActionDrop, ActionMissing, ActionUnmapped, ActionManual, ActionRewrite, ActionMove, ActionKeep}, a)
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// dependencies lists the modules outside the plugin's main module, other than the SDKs
// themselves, whose packages import grafana-app-sdk or plugin SDK v0.
func dependencies(dir string, env, patterns []string) ([]Dependency, error) {
	cfg := &packages.Config{
		Mode:  packages.NeedName | packages.NeedImports | packages.NeedDeps | packages.NeedModule,
		Dir:   dir,
		Env:   env,
		Tests: true,
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, err
	}
	byModule := make(map[string]*Dependency)
	imports := make(map[string]map[string]bool)
	importedFrom := make(map[string]map[string]bool) // module path to the modules that import it
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		m := p.Module
		if m == nil {
			return
		}
		for _, q := range p.Imports {
			if q.Module != nil && q.Module.Path != m.Path {
				if importedFrom[q.Module.Path] == nil {
					importedFrom[q.Module.Path] = make(map[string]bool)
				}
				from := m.Path
				if m.Main {
					from = "" // the plugin
				}
				importedFrom[q.Module.Path][from] = true
			}
		}
		if m.Main || isSDKModule(m.Path) {
			return
		}
		for path := range p.Imports {
			if !isAppSDK(path) && !isV0(path) {
				continue
			}
			if byModule[m.Path] == nil {
				byModule[m.Path] = &Dependency{Module: m.Path, Version: m.Version}
				imports[m.Path] = make(map[string]bool)
			}
			imports[m.Path][path] = true
		}
	})
	deps := make([]Dependency, 0, len(byModule))
	for path, d := range byModule {
		d.Imports = sortedKeys(imports[path])
		from := importedFrom[path]
		d.onlyMain = len(from) == 1 && from[""]
		deps = append(deps, *d)
	}
	slices.SortFunc(deps, func(a, b Dependency) int { return strings.Compare(a.Module, b.Module) })
	return deps, nil
}
