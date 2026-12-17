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
	// VerdictBlocked means modules the plugin depends on must move to v3 first.
	VerdictBlocked Verdict = "blocked"
	// VerdictStay means the plugin uses what v3 does not have, and should stay on the source SDK.
	VerdictStay Verdict = "stay"
)

// Options configures a check.
type Options struct {
	// From is the source SDK: "app-sdk".
	From string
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

// Dependency is a module the plugin depends on that imports grafana-app-sdk or plugin SDK v0.
// It must move to v3 first, or be replaced.
type Dependency struct {
	Module  string   `json:"module"`
	Version string   `json:"version,omitempty"`
	Imports []string `json:"imports"`
}

// Report is the result of a check.
type Report struct {
	From    string  `json:"from"`
	Title   string  `json:"title"`
	Guide   string  `json:"guide"`
	Verdict Verdict `json:"verdict"`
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
	// LoadErrors are errors from loading the packages. A plugin that does not build
	// is checked only in part.
	LoadErrors []string `json:"loadErrors,omitempty"`
}

// Check reports what a plugin uses of the source SDK and where each use goes in v3.
// It changes nothing.
func Check(opts Options) (*Report, error) {
	var src *source
	switch opts.From {
	case appSDK.name:
		src = appSDK
	default:
		return nil, fmt.Errorf("no migration check for %q", opts.From)
	}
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
		msg := fmt.Sprintf("no Go packages match %s in %s", strings.Join(patterns, " "), dir)
		if len(pkgs) > 0 && len(pkgs[0].Errors) > 0 {
			msg += ": " + pkgs[0].Errors[0].Msg
		}
		return nil, errors.New(msg)
	}

	c := &checker{
		src:       src,
		dir:       dir,
		findings:  make(map[string]*Finding),
		seen:      make(map[string]bool),
		generated: make(map[string]bool),
		errors:    make(map[string]bool),
	}
	for _, pkg := range pkgs {
		for _, e := range pkg.Errors {
			c.errors[e.Error()] = true
		}
		c.checkPackage(pkg)
	}

	deps, err := dependencies(dir, opts.Env, patterns)
	if err != nil {
		return nil, err
	}
	return c.report(deps), nil
}

type checker struct {
	src       *source
	dir       string
	findings  map[string]*Finding // by kind ("import" or "symbol") and name
	seen      map[string]bool     // finding name and position, to drop the duplicates that test variants load
	generated map[string]bool
	errors    map[string]bool
}

func (c *checker) checkPackage(pkg *packages.Package) {
	if pkg.Module != nil && !pkg.Module.Main {
		return
	}
	for _, file := range pkg.Syntax {
		name := c.rel(pkg.Fset.Position(file.Package).Filename)
		generated := ast.IsGenerated(file)
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				continue
			}
			r, ok := c.src.packageRule(path)
			if !ok {
				continue
			}
			if generated {
				c.generated[name] = true
				continue
			}
			r.Name = path
			c.add("import", r, pkg.Fset.Position(spec.Pos()))
		}
		if generated || pkg.TypesInfo == nil {
			continue
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				c.checkSelector(pkg, x)
			case *ast.CompositeLit:
				c.checkCompositeLit(pkg, x)
			}
			return true
		})
	}
}

// checkSelector looks up x.Sel: a package-level name, a method or a field.
func (c *checker) checkSelector(pkg *packages.Package, x *ast.SelectorExpr) {
	info := pkg.TypesInfo
	pos := pkg.Fset.Position(x.Sel.Pos())
	sel, ok := info.Selections[x]
	if !ok {
		// A qualified identifier, pkg.Name.
		if obj := info.Uses[x.Sel]; obj != nil && obj.Pkg() != nil {
			c.addSymbol(obj.Pkg().Path()+"."+obj.Name(), pos)
		}
		return
	}
	obj := sel.Obj()
	if fn, ok := obj.(*types.Func); ok {
		c.addSymbol("*."+fn.Name(), pos)
		if recv := fn.Signature().Recv(); recv != nil {
			if path, typ, ok := namedType(recv.Type()); ok {
				c.addSymbol(path+"."+typ+"."+fn.Name(), pos)
			}
		}
		return
	}
	if len(sel.Index()) == 1 { // a field of the type itself, not a promoted one
		if path, typ, ok := namedType(sel.Recv()); ok {
			c.addSymbol(path+"."+typ+"."+obj.Name(), pos)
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
			c.addSymbol(path+"."+typ+"."+key.Name, pkg.Fset.Position(key.Pos()))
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

func (c *checker) addSymbol(name string, pos token.Position) {
	r, ok := c.src.symbols[name]
	if !ok {
		return
	}
	if method, ok := strings.CutPrefix(r.Name, "*."); ok {
		r.Name = method + " (any type)"
	}
	c.add("symbol", r, pos)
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
		if r.Guide != "" {
			f.Guide = c.src.guide + r.Guide
		} else if r.Action != ActionUnmapped && isV0(r.Name) {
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
		From:         c.src.name,
		Title:        c.src.title,
		Guide:        c.src.guide,
		Imports:      []Finding{},
		Symbols:      []Finding{},
		Dependencies: deps,
		Generated:    sortedKeys(c.generated),
		LoadErrors:   sortedKeys(c.errors),
	}
	for key, f := range c.findings {
		slices.SortFunc(f.Uses, func(a, b Pos) int {
			return cmp.Or(strings.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
		})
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
	case len(deps) > 0:
		r.Verdict = VerdictBlocked
	case has(ActionDrop):
		r.Verdict = VerdictDecide
	default:
		r.Verdict = VerdictReady
	}
	return r
}

// actionOrder sorts findings with the most serious first.
func actionOrder(a Action) int {
	return slices.Index([]Action{ActionStay, ActionDrop, ActionMissing, ActionUnmapped, ActionManual, ActionMove}, a)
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
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		m := p.Module
		if m == nil || m.Main || isSDKModule(m.Path) {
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
		deps = append(deps, *d)
	}
	slices.SortFunc(deps, func(a, b Dependency) int { return strings.Compare(a.Module, b.Module) })
	return deps, nil
}
