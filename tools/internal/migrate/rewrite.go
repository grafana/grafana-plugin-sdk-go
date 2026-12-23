package migrate

import (
	"bytes"
	"cmp"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ast/astutil"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/imports"
)

// RewriteResult is what Rewrite changed.
type RewriteResult struct {
	// Files are the files it wrote, relative to the module root.
	Files []string `json:"files"`
	// Uses is the number of uses it replaced: import paths, names and expressions.
	Uses int `json:"uses"`
	// Marked is the number of TODO(v3) comments it wrote, at uses to change by hand.
	Marked int `json:"marked"`
	// Removed are the files app-sdk generated in a package per kind, which v3 replaces with a
	// package per group and version, relative to the module root.
	Removed []string `json:"removed,omitempty"`
	// LoadErrors are errors from loading the packages. Files of packages that did not
	// type-check are rewritten only where the type information allows.
	LoadErrors []string `json:"loadErrors,omitempty"`
	// NoGoModule is set for a frontend-only app, with CUE sources and no Go module: Rewrite
	// rewrote only the CUE sources.
	NoGoModule bool `json:"noGoModule,omitempty"`
	// NoCUE is set for a frontend-only plugin without CUE sources: nothing is rewritten, and its
	// plugin.json APIs move with the manifest command.
	NoCUE bool `json:"noCUE,omitempty"`
}

// todoMarker starts the comment Rewrite writes above a use to change by hand.
const todoMarker = "// TODO(v3): "

// Rewrite applies the one-to-one replacements that Check reports to the plugin's own files, and
// writes them in place: import paths that move, names that move to another package, and
// expressions such as obj.GetStaticMetadata().Name, also where a variable holds
// obj.GetStaticMetadata() (see metadataVars). Above each use to change by hand in a file
// it rewrites, it writes a TODO(v3) comment that says what to do. It leaves generated files,
// which the v3 CLI regenerates.
func Rewrite(opts Options) (*RewriteResult, error) {
	l, err := load(opts)
	if err != nil {
		return nil, err
	}
	proj, err := scanProject(l.root, appSDKGuide)
	if err != nil {
		return nil, err
	}
	proj.pickPluginJSON(l.root, v0ManageType(l.pkgs))
	res := &RewriteResult{Files: []string{}, NoGoModule: l.noGo, NoCUE: l.noCUE}
	proj.runners = findRunners(l.pkgs)
	// The CUE goes first: the Go rewrite reads the plugin.cue it writes to find the packages
	// v3 generates.
	n, marked, cueFiles, declared, err := rewriteCUE(l.root, proj)
	if err != nil {
		return nil, err
	}
	res.Uses += n
	res.Marked += marked
	res.Files = append(res.Files, cueFiles...)
	kindsFiles, kindsPackages, kindsMarked, err := writeV0Kinds(l.root, proj)
	if err != nil {
		return nil, err
	}
	res.Uses += kindsPackages
	res.Marked += kindsMarked
	res.Files = append(res.Files, kindsFiles...)
	groups := loadGroupPackages(l.root, proj, mainModule(l.pkgs))
	errs := make(map[string]bool)
	done := make(map[string]bool)
	// A foreign kind's constructor is rewritten only where it is given a registry, which in turn
	// depends on which constructors take one.
	foreign := foreignClients(l.pkgs, proj.goGenPath)
	registry := registryVars(l.pkgs, proj.goGenPath, foreign)
	for foreign.prune(l.pkgs, proj.goGenPath, registry) {
		registry = registryVars(l.pkgs, proj.goGenPath, foreign)
	}
	sh := newShared(l.pkgs, foreign)
	sh.pluginID = proj.pluginID(l.root)
	for _, rn := range proj.runners {
		sh.runners[rn.run] = rn
	}
	sh.runnablesDeclared = declared
	// main packages go last: rewriting a provider elsewhere lets main call v3's plugin.Run.
	pkgs := slices.Clone(l.pkgs)
	slices.SortStableFunc(pkgs, func(a, b *packages.Package) int {
		return cmp.Compare(boolInt(a.Name == "main"), boolInt(b.Name == "main"))
	})
	for _, pkg := range pkgs {
		for _, e := range pkg.Errors {
			errs[e.Error()] = true
		}
		if pkg.Module == nil || !pkg.Module.Main || pkg.TypesInfo == nil {
			continue
		}
		gen := generatedFiles(pkg)
		for _, file := range pkg.Syntax {
			name := pkg.Fset.Position(file.Package).Filename
			if done[name] || gen[file] {
				continue
			}
			done[name] = true
			uses, marked, err := rewriteFile(l.src, pkg, file, name, generatedPrefix(pkg.Module.Path, proj.goGenPath), registry, groups, sh)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", relPath(l.root, name), err)
			}
			if uses+marked > 0 {
				res.Uses += uses
				res.Marked += marked
				res.Files = append(res.Files, relPath(l.root, name))
			}
		}
	}
	// Mage files are not type-checked: move only the imports whose package keeps its name.
	for _, name := range proj.mage {
		n, err := rewriteMageFile(l.src, name)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			res.Uses += n
			res.Files = append(res.Files, relPath(l.root, name))
		}
	}
	if groups != nil {
		if res.Removed, err = groups.removeOld(l.root); err != nil {
			return nil, err
		}
	}
	slices.Sort(res.Files)
	res.LoadErrors = sortedKeys(errs)
	return res, nil
}

// edit replaces the source between two offsets.
type edit struct {
	start, end int
	text       string
}

// fileRewriter rewrites one type-checked file.
type fileRewriter struct {
	src  *source
	fset *token.FileSet
	info *types.Info
	file *ast.File
	data []byte // the file's source
	base int    // the file's base position in fset

	edits  []edit
	uses   int
	todos  map[int][]todo // TODO(v3) notes, by the offset of the declaration to write them above
	docs   map[int]bool   // the offsets in todos that start a doc comment
	marked int

	// imports are the file's imports, by their path after rewriting.
	imports map[string]*importSpec
	// adds are the imports to add, by path, with their name if it is not the package's own.
	adds map[string]string
	// qualifiers are the packages whose qualifier changes, because the package moved to a
	// path with another name.
	qualifiers map[*types.PkgName]string
	// split are the packages that move but whose import stays, because the file uses names
	// from them that do not move: the other names move to the new path, by package.
	split map[*types.PkgName]string
	// fills are the names of app-sdk types whose literals fill a field of an app-sdk type that
	// stays: they stay on app-sdk with it (see appSDKFills).
	fills map[*ast.Ident]bool
	// declared are the names the file declares, which a new import must not take.
	declared map[string]bool
	// registry are the resource.ClientGenerator variables that become client registries.
	registry map[types.Object]bool
	// redirected are the uses of a generator that take the registry buildRegistries adds.
	redirected map[*ast.Ident]bool
	// locals are the names of the variables the rewrite adds to each block.
	locals map[*ast.BlockStmt]map[string]bool
	// errReturns are the edits that return the zero values of their function's results with
	// an error, which rewriteAppWiring writes again when it changes the results.
	errReturns []errReturn
	// skip are the nodes another pass rewrote, which collect and markManual leave.
	skip map[ast.Node]bool
	// groups maps app-sdk's per-kind generated packages to v3's per-group ones, or is nil.
	groups *groupPackages
	// sh is what the rewrites of the module's files share.
	sh      *shared
	pkgPath string
	// wired are the app factories rewriteAppWiring rewrote, by their function.
	wired map[types.Object]*appWiring
	// litTodos are the TODO(v3) notes of the v0 factory literals, which rewriteV0Manage writes
	// where the literal goes.
	litTodos map[*ast.FuncLit][]todo
	// syntax are the files of the package.
	syntax []*ast.File
	// fieldsOfRoutes are the backend.CallResourceHandler fields that become
	// pluginproto.RouteServiceServer, and routeCalls the httpadapter.New calls that set them.
	fieldsOfRoutes map[types.Object]bool
	routeCalls     map[*ast.CallExpr]bool
}

// shared is what the rewrite of one file reads from the module's other packages, or leaves
// for them.
type shared struct {
	// funcs are the function and method declarations of the main module's packages.
	funcs map[types.Object]funcSource
	// providers are the functions rewritten from an app-sdk app.Provider to a configure function
	// for v3's plugin.Run, by package path and name.
	providers map[string]bool
	// foreign are the kinds whose app-sdk generated clients become v3 typed clients.
	foreign foreignKinds
	// helpers are the constructors written for foreign kinds, by the app's package path and the
	// kind, separated by a NUL.
	helpers map[string]*foreignHelper
	// pluginID is the ID in the plugin.json of the plugin that the Go code serves, if any.
	pluginID string
	// runners are the runners that completeRunners completes, by their Run method, and
	// runnablesDeclared says whether the plugin.cue that migrate wrote declares their targets.
	runners           map[types.Object]*runner
	runnablesDeclared bool
}

// funcSource is a function's declaration and the type information of its package.
type funcSource struct {
	decl *ast.FuncDecl
	info *types.Info
}

func newShared(pkgs []*packages.Package, foreign foreignKinds) *shared {
	sh := &shared{funcs: make(map[types.Object]funcSource), providers: make(map[string]bool),
		foreign: foreign, helpers: make(map[string]*foreignHelper), runners: make(map[types.Object]*runner)}
	for _, pkg := range pkgs {
		if pkg.Module == nil || !pkg.Module.Main || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			for _, d := range file.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
					if obj := pkg.TypesInfo.Defs[fd.Name]; obj != nil {
						sh.funcs[obj] = funcSource{fd, pkg.TypesInfo}
					}
				}
			}
		}
	}
	return sh
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type importSpec struct {
	spec *ast.ImportSpec
	path string // the path after rewriting
	name string // the name the file uses for the package
	had  int    // the uses of the name before rewriting
	refs int    // the uses of the name that are left
}

// rewriteFile rewrites a file in place, and returns the number of uses it replaced and of
// TODO(v3) comments it wrote.
func rewriteFile(src *source, pkg *packages.Package, file *ast.File, name, generated string, regs registries, groups *groupPackages, sh *shared) (int, int, error) {
	data, err := os.ReadFile(name) // #nosec G304 -- a file of the module being rewritten
	if err != nil {
		return 0, 0, err
	}
	tf := pkg.Fset.File(file.Pos())
	if tf == nil || tf.Size() != len(data) {
		return 0, 0, nil // changed since it was loaded
	}
	r := &fileRewriter{
		src: src, fset: pkg.Fset, info: pkg.TypesInfo, file: file, data: data, base: tf.Base(),
		todos:      make(map[int][]todo),
		docs:       make(map[int]bool),
		imports:    make(map[string]*importSpec),
		adds:       make(map[string]string),
		qualifiers: make(map[*types.PkgName]string),
		split:      make(map[*types.PkgName]string),
		declared:   make(map[string]bool),
		registry:   make(map[types.Object]bool),
		redirected: make(map[*ast.Ident]bool),
		locals:     make(map[*ast.BlockStmt]map[string]bool),
		groups:     groups,
		sh:         sh,
		pkgPath:    pkg.PkgPath,
		wired:      make(map[types.Object]*appWiring),
		syntax:     pkg.Syntax,
	}
	if bytes.Contains(data, []byte(todoMarker)) {
		return 0, 0, nil // rewritten before
	}
	for id, obj := range r.info.Defs {
		if obj != nil && r.inFile(id) {
			if _, isPkg := obj.(*types.PkgName); !isPkg {
				r.declared[id.Name] = true
			}
		}
	}
	r.readImports()
	r.fills = r.appSDKFills()
	r.moveImports()
	r.moveGeneratedImports()
	r.skip = r.registryTypes(regs.vars)
	r.buildRegistries(regs, r.skip)
	r.helperRegistries(regs)
	r.buildInlineRegistries(regs)
	r.inlineMetadata()
	r.edits = append(r.edits, r.collect(file)...)
	r.rewriteKindLiterals()
	r.rewriteForeignClients()
	r.generatedNames(pkg.PkgPath, generated)
	r.rewriteAdmissionFuncs()
	r.rewriteAppWiring(generated)
	r.completeRunners()
	r.rewriteProviders()
	// The factories first: a factory literal that moves to configure takes their edits along.
	r.rewriteV0Factories()
	r.rewriteV0Handlers()
	r.rewriteV0Manage()
	r.restoreLitTodos()
	r.markV0Changes()
	r.markObjectParams()
	r.markAppSDKFields()
	r.markTestGenerators(regs)
	r.markManual()
	if r.uses == 0 && len(r.todos) == 0 {
		return 0, 0, nil
	}
	out, err := r.output()
	if err != nil {
		return 0, 0, err
	}
	return r.uses, r.marked, writeFile(name, out)
}

func (r *fileRewriter) inFile(n ast.Node) bool {
	return n.Pos() >= r.file.Pos() && n.Pos() < r.file.End()
}

func (r *fileRewriter) offset(p token.Pos) int { return int(p) - r.base }

// readImports records each import and how many times the file uses its name.
func (r *fileRewriter) readImports() {
	byName := make(map[*types.PkgName]*importSpec)
	for _, spec := range r.file.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		is := &importSpec{spec: spec, path: p}
		if pn := r.pkgName(spec); pn != nil {
			is.name = pn.Name()
			byName[pn] = is
		}
		r.imports[p] = is
	}
	for id, obj := range r.info.Uses {
		if pn, ok := obj.(*types.PkgName); ok && r.inFile(id) {
			if is := byName[pn]; is != nil {
				is.had++
				is.refs++
			}
		}
	}
}

func (r *fileRewriter) pkgName(spec *ast.ImportSpec) *types.PkgName {
	var obj types.Object
	if spec.Name != nil {
		obj = r.info.Defs[spec.Name]
	} else {
		obj = r.info.Implicits[spec]
	}
	pn, _ := obj.(*types.PkgName)
	return pn
}

// moveImports changes the paths of imports whose package moves. Where the package's name
// changes, the file's uses of the old name change too, unless the new name is taken: then the
// import keeps the old name.
func (r *fileRewriter) moveImports() {
	for _, old := range sortedKeys(keys(r.imports)) {
		is := r.imports[old]
		rule, ok := r.src.packageRule(old)
		if !ok || rule.Action != ActionMove || rule.To == "" {
			continue
		}
		if _, taken := r.imports[rule.To]; taken {
			// The file imports the new path already: move each name to that import.
			if pn := r.pkgName(is.spec); pn != nil {
				r.split[pn] = rule.To
			}
			continue
		}
		if pn := r.pkgName(is.spec); pn != nil && r.usesNamesThatStay(pn) {
			r.split[pn] = rule.To
			continue
		}
		r.edits = append(r.edits, edit{r.offset(is.spec.Path.Pos()), r.offset(is.spec.Path.End()), strconv.Quote(rule.To)})
		delete(r.imports, old)
		is.path = rule.To
		r.imports[rule.To] = is
		r.uses++
		newName := packageName(rule.To)
		if is.spec.Name != nil || is.name == newName || is.name == "" {
			continue
		}
		if r.nameTaken(newName) {
			r.edits = append(r.edits, edit{r.offset(is.spec.Path.Pos()), r.offset(is.spec.Path.Pos()), is.name + " "})
			continue
		}
		if pn := r.pkgName(is.spec); pn != nil {
			r.qualifiers[pn] = newName
		}
		is.name = newName
	}
}

// collect returns the edits within n: names that move to another package, expressions with
// a rewrite rule, and renamed qualifiers.
func (r *fileRewriter) collect(n ast.Node) []edit {
	var edits []edit
	ast.Inspect(n, func(n ast.Node) bool {
		if r.skip[n] {
			return false
		}
		// A rule for a chain that ends in a call, such as obj.GetStaticMetadata().Identifier(),
		// replaces the call.
		if call, ok := n.(*ast.CallExpr); ok && len(call.Args) == 0 {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				// A method that is a field in v3, such as kind.Plural(): read the field.
				if to, ok := r.fieldRule(sel); ok {
					edits = append(edits, edit{r.offset(sel.Sel.Pos()), r.offset(call.End()), to})
					edits = append(edits, r.collect(sel.X)...)
					r.uses++
					return false
				}
				if e, ok, isCall := r.rewriteChain(sel); ok && isCall {
					e.end = r.offset(call.End())
					edits = append(edits, e)
					r.uses++
					return false
				}
			}
			return true
		}
		x, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if e, ok, isCall := r.rewriteChain(x); ok && !isCall {
			edits = append(edits, e)
			r.uses++
			return false
		}
		if e, ok := r.renameMember(x); ok {
			edits = append(edits, e)
			r.uses++
			return true // the receiver can have uses to rewrite, too
		}
		id, ok := x.X.(*ast.Ident)
		if !ok {
			return true
		}
		pn, ok := r.info.Uses[id].(*types.PkgName)
		if !ok {
			return true
		}
		if rule, ok := r.src.symbolRule(pn.Imported().Path()+"."+x.Sel.Name, r.info.Uses[x.Sel]); ok && rule.Action == ActionMove {
			if i := strings.LastIndex(rule.To, "."); i > 0 {
				qual := r.ensureImport(rule.To[:i])
				edits = append(edits, edit{r.offset(x.Pos()), r.offset(x.End()), qual + "." + rule.To[i+1:]})
				if is := r.importOf(pn); is != nil {
					is.refs--
				}
				r.uses++
				return false
			}
		}
		if name, ok := r.qualifiers[pn]; ok {
			edits = append(edits, edit{r.offset(id.Pos()), r.offset(id.End()), name})
		}
		if to, ok := r.split[pn]; ok && !r.stays(pn, x.Sel) {
			edits = append(edits, edit{r.offset(x.Pos()), r.offset(x.End()), r.ensureImport(to) + "." + x.Sel.Name})
			if is := r.importOf(pn); is != nil {
				is.refs--
			}
			r.uses++
			return false
		}
		return true
	})
	return edits
}

// fieldRule returns the v3 field that replaces the method sel names, from a rewrite rule for
// "<path>.<Type>.<Method>" whose To is a field selector, such as ".Resource".
func (r *fileRewriter) fieldRule(sel *ast.SelectorExpr) (string, bool) {
	if s, ok := r.info.Selections[sel]; !ok || s.Kind() != types.MethodVal {
		return "", false
	}
	for _, key := range r.symbolKeys(sel) {
		rule, ok := r.src.symbolRule(key, nil)
		if ok && rule.Action == ActionRewrite && strings.HasPrefix(rule.To, ".") && token.IsIdentifier(rule.To[1:]) {
			return rule.To[1:], true
		}
	}
	return "", false
}

// renameMember renames a field or method of a source SDK type that v3 keeps under another
// name. It uses a move rule for "<path>.<Type>.<Member>"
// whose To is a plain name.
func (r *fileRewriter) renameMember(x *ast.SelectorExpr) (edit, bool) {
	if _, ok := r.info.Selections[x]; !ok {
		return edit{}, false
	}
	for _, key := range r.symbolKeys(x) {
		rule, ok := r.src.symbolRule(key, nil)
		if ok && rule.Action == ActionMove && token.IsIdentifier(rule.To) {
			return edit{r.offset(x.Sel.Pos()), r.offset(x.Sel.End()), rule.To}, true
		}
	}
	return edit{}, false
}

// stays reports whether the name sel, from package pn, does not move with its package: a rule
// says so, or it is the type of a literal that fills a field of an app-sdk type that stays.
func (r *fileRewriter) stays(pn *types.PkgName, sel *ast.Ident) bool {
	if r.fills[sel] {
		return true
	}
	rule, ok := r.src.symbolRule(pn.Imported().Path()+"."+sel.Name, r.info.Uses[sel])
	return ok && rule.Action != ActionMove
}

// usesNamesThatStay reports whether the file uses a name from pn that does not move with
// the package.
func (r *fileRewriter) usesNamesThatStay(pn *types.PkgName) bool {
	found := false
	ast.Inspect(r.file, func(n ast.Node) bool {
		if x, ok := n.(*ast.SelectorExpr); ok && !found {
			if id, ok := x.X.(*ast.Ident); ok && r.info.Uses[id] == pn && r.stays(pn, x.Sel) {
				found = true
			}
		}
		return !found
	})
	return found
}

// rewriteChain returns the edit for x if it ends a chain with a rewrite rule, such as
// obj.GetStaticMetadata().Name. Rules write the receiver as obj, and v3's resource package as
// resource. isCall reports whether x.Sel is a method, whose call the rule replaces too.
func (r *fileRewriter) rewriteChain(x *ast.SelectorExpr) (e edit, ok, isCall bool) {
	names := []string{x.Sel.Name}
	if sel, ok := r.info.Selections[x]; ok && sel.Kind() == types.MethodVal {
		names[0] += "()"
		isCall = true
	}
	var recvs []ast.Expr // the receiver of each call, from the outermost
	for e := x.X; ; {
		call, ok := e.(*ast.CallExpr)
		if !ok || len(call.Args) > 0 {
			break
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			break
		}
		if _, isMethod := r.info.Selections[sel]; !isMethod {
			break
		}
		names = append(names, sel.Sel.Name+"()")
		recvs = append(recvs, sel.X)
		e = sel.X
	}
	slices.Reverse(names)
	for i := range recvs {
		rule, ok := r.src.symbolRule("*."+strings.Join(names[i:], "."), nil)
		if !ok || rule.Action != ActionRewrite {
			continue
		}
		recv := recvs[len(recvs)-1-i]
		// The receiver can use names that move, too.
		recvText := applyEdits(r.data[r.offset(recv.Pos()):r.offset(recv.End())], r.collect(recv), r.offset(recv.Pos()))
		return edit{r.offset(x.Pos()), r.offset(x.End()), r.ruleText(rule.To, recvText)}, true, isCall
	}
	return edit{}, false, false
}

// ruleText returns the text of a rewrite rule's replacement, with recv for the receiver and
// the file's name for v3's resource package.
func (r *fileRewriter) ruleText(to string, recv []byte) string {
	if strings.HasPrefix(to, "resource.") {
		to = r.ensureImport(v3Path+"/resource") + strings.TrimPrefix(to, "resource")
	}
	return receiver.ReplaceAllLiteralString(to, string(recv))
}

// receiver is how rewrite rules write the receiver of the chain they replace.
var receiver = regexp.MustCompile(`\bobj\b`)

// todo is a TODO(v3) note: the names a rule matched on a line, and what to do.
type todo struct {
	names []string
	note  string
}

// markManual writes TODO(v3) comments for the uses that the rules say to change by hand,
// unless an edit already replaced them: one for each note, above the top-level declaration
// with the uses.
func (r *fileRewriter) markManual() {
	note := func(pos token.Pos, name string, rule Rule) {
		switch rule.Action {
		case ActionManual, ActionMissing, ActionDrop, ActionStay, ActionBlocked:
		default:
			return
		}
		at := r.offset(pos)
		for _, e := range r.edits {
			if at >= e.start && at < e.end && e.text != "" {
				return
			}
		}
		r.addTodo(pos, name, rule.Note)
	}
	for _, spec := range r.file.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		if rule, ok := r.src.packageRule(p); ok && !r.allUsesGo(spec) {
			note(spec.Pos(), p, rule)
		}
	}
	ast.Inspect(r.file, func(n ast.Node) bool {
		if r.skip[n] {
			return false
		}
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if rule, ok := literalRule(r.fset.Position(lit.Pos()).Filename, lit.Value); ok {
				note(lit.Pos(), rule.Name, rule)
			}
			return true
		}
		x, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		for _, key := range r.symbolKeys(x) {
			if rule, ok := r.src.symbolRule(key, r.info.Uses[x.Sel]); ok {
				note(x.Sel.Pos(), key, rule)
				break
			}
		}
		return true
	})
}

// addTodo writes a TODO(v3) note for the use of name at pos, above its top-level declaration.
// Names with the same note on one declaration share the comment.
func (r *fileRewriter) addTodo(pos token.Pos, name, note string) {
	line := r.declStart(pos)
	name = shortName(name)
	todos := r.todos[line]
	for i, t := range todos {
		if t.note == note {
			if !slices.Contains(t.names, name) {
				todos[i].names = append(todos[i].names, name)
			}
			return
		}
	}
	r.todos[line] = append(todos, todo{[]string{name}, note})
}

// declStart returns the offset to write the TODO(v3) comments for a use at pos: the start of
// the top-level declaration's doc comment, or of the declaration. It records whether the
// declaration has a doc comment, which the TODO comments must not join.
func (r *fileRewriter) declStart(pos token.Pos) int {
	start := pos
	for _, d := range r.file.Decls {
		if pos < d.Pos() || pos >= d.End() {
			continue
		}
		start = d.Pos()
		var doc *ast.CommentGroup
		switch d := d.(type) {
		case *ast.FuncDecl:
			doc = d.Doc
		case *ast.GenDecl:
			doc = d.Doc
		}
		if doc != nil {
			start = doc.Pos()
			r.docs[r.offset(start)] = true
		}
		break
	}
	return r.offset(start)
}

// symbolKeys returns the rule names that x.Sel can match, as Check looks them up.
func (r *fileRewriter) symbolKeys(x *ast.SelectorExpr) []string {
	sel, ok := r.info.Selections[x]
	if !ok {
		if obj := r.info.Uses[x.Sel]; obj != nil && obj.Pkg() != nil {
			return []string{obj.Pkg().Path() + "." + obj.Name()}
		}
		return nil
	}
	var ks []string
	if fn, ok := sel.Obj().(*types.Func); ok {
		if recv := fn.Signature().Recv(); recv != nil {
			if p, typ, ok := namedType(recv.Type()); ok {
				ks = append(ks, p+"."+typ+"."+fn.Name())
			}
		}
		return append(ks, "*."+fn.Name())
	}
	if p, typ, ok := namedType(sel.Recv()); ok && len(sel.Index()) == 1 {
		ks = append(ks, p+"."+typ+"."+sel.Obj().Name())
	}
	return ks
}

// output applies the edits and TODO comments, adds and drops imports, and formats the file.
func (r *fileRewriter) output() ([]byte, error) {
	edits := r.edits
	for _, at := range slices.Sorted(mapKeys(r.todos)) {
		var b strings.Builder
		for _, t := range r.todos[at] {
			b.WriteString(todoMarker + strings.Join(t.names, ", ") + ": " + t.note + "\n")
			r.marked++
		}
		if r.docs[at] {
			b.WriteString("\n")
		}
		edits = append(edits, edit{at, at, b.String()})
	}
	src := applyEdits(r.data, edits, 0)

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	for _, p := range sortedKeys(keys(r.adds)) {
		astutil.AddNamedImport(fset, file, r.adds[p], p)
	}
	for _, is := range r.imports {
		if is.spec != nil && is.had > 0 && is.refs == 0 {
			name := ""
			if is.spec.Name != nil {
				name = is.spec.Name.Name
			}
			astutil.DeleteNamedImport(fset, file, name, is.path)
		}
	}
	r.deleteUnusedImports(fset, file)
	ast.SortImports(fset, file)
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, file); err != nil {
		return nil, err
	}
	// goimports' formatting puts an added standard library import in its own group.
	return imports.Process("", buf.Bytes(), &imports.Options{FormatOnly: true, Comments: true, TabIndent: true, TabWidth: 8})
}

// applyEdits applies edits, whose offsets start at base, to src. Edits must not overlap.
func applyEdits(src []byte, edits []edit, base int) []byte {
	edits = slices.Clone(edits)
	slices.SortStableFunc(edits, func(a, b edit) int { return cmp.Compare(a.start, b.start) })
	var out []byte
	at := 0
	for _, e := range edits {
		start, end := e.start-base, e.end-base
		if start < at || end > len(src) {
			continue // overlaps an earlier edit
		}
		out = append(out, src[at:start]...)
		out = append(out, e.text...)
		at = end
	}
	return append(out, src[at:]...)
}

// ensureImport imports p if the file does not yet, and returns the name the file uses for it.
func (r *fileRewriter) ensureImport(p string) string {
	if is, ok := r.imports[p]; ok {
		is.refs++
		return is.name
	}
	name, alias := packageName(p), ""
	if name != path.Base(p) {
		alias = name // such as pluginproto for genproto/v3/plugin
	}
	for n := 1; r.nameTaken(name); n++ {
		name = packageName(p) + "v3"
		if n > 1 {
			name += strconv.Itoa(n)
		}
		alias = name
	}
	r.adds[p] = alias
	r.imports[p] = &importSpec{path: p, name: name, refs: 1}
	return name
}

// nameTaken reports whether the file declares name or imports another package under it.
func (r *fileRewriter) nameTaken(name string) bool {
	if r.declared[name] {
		return true
	}
	for _, is := range r.imports {
		if is.name == name {
			return true
		}
	}
	return false
}

func (r *fileRewriter) importOf(pn *types.PkgName) *importSpec {
	for _, is := range r.imports {
		if is.spec != nil && r.pkgName(is.spec) == pn {
			return is
		}
	}
	return nil
}

// rewriteMageFile moves the imports of a mage file whose package keeps its name, or that
// have an explicit name.
func rewriteMageFile(src *source, name string) (int, error) {
	data, err := os.ReadFile(name) // #nosec G304 -- a file of the module being rewritten
	if err != nil {
		return 0, err
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, data, parser.ImportsOnly|parser.ParseComments)
	if err != nil {
		return 0, err
	}
	base := fset.File(file.Pos()).Base()
	var edits []edit
	for _, spec := range file.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		rule, ok := src.packageRule(p)
		if !ok || rule.Action != ActionMove || rule.To == "" {
			continue
		}
		if spec.Name == nil && path.Base(p) != packageName(rule.To) {
			continue
		}
		edits = append(edits, edit{int(spec.Path.Pos()) - base, int(spec.Path.End()) - base, strconv.Quote(rule.To)})
	}
	if len(edits) == 0 {
		return 0, nil
	}
	out, err := format.Source(applyEdits(data, edits, 0))
	if err != nil {
		return 0, err
	}
	return len(edits), writeFile(name, out)
}

// packageName is the name of a v3 package, which is the last element of its path except for
// the generated protocol package.
func packageName(p string) string {
	if strings.HasSuffix(p, "/genproto/v3/plugin") {
		return "pluginproto"
	}
	switch p {
	case "encoding/json/v2":
		return "json"
	case metav1Path:
		return "metav1"
	}
	return path.Base(p)
}

func writeFile(name string, data []byte) error {
	fi, err := os.Stat(name)
	if err != nil {
		return err
	}
	return os.WriteFile(name, data, fi.Mode().Perm()) // #nosec G703 -- a file of the module being rewritten
}

func relPath(root, name string) string {
	c := &checker{dir: root}
	return c.rel(name)
}

func keys[V any](m map[string]V) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}

func mapKeys[V any](m map[int]V) func(yield func(int) bool) {
	return func(yield func(int) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// generatedPrefix is the import path of the packages generated under goGenPath, or empty if
// the codegen config was not found.
func generatedPrefix(module, goGenPath string) string {
	if goGenPath == "" {
		return ""
	}
	return module + "/" + strings.Trim(goGenPath, "/")
}

// deleteUnusedImports deletes the imports whose name the rewritten file no longer uses, such
// as those of the code rewriteAppWiring drops. Blank and dot imports stay.
func (r *fileRewriter) deleteUnusedImports(fset *token.FileSet, file *ast.File) {
	used := make(map[string]bool)
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})
	for _, spec := range slices.Clone(file.Imports) {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		name := ""
		if spec.Name != nil {
			name = spec.Name.Name
		} else if is, ok := r.imports[p]; ok {
			name = is.name
		} else if _, added := r.adds[p]; added {
			name = packageName(p)
		}
		if name == "" || name == "_" || name == "." || used[name] {
			continue
		}
		alias := ""
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		astutil.DeleteNamedImport(fset, file, alias, p)
	}
}

// errReturn is an edit that returns with an error at pos. It is found by its span and text, since
// other passes remove edits.
type errReturn struct {
	edit edit
	pos  token.Pos
	text func(ret []string) string
}

// returnWith rewrites the edit of e to return ret. It does nothing if another pass removed the edit.
func (r *fileRewriter) returnWith(e *errReturn, ret []string) {
	i := slices.Index(r.edits, e.edit)
	if i < 0 {
		return
	}
	r.edits[i].text = e.text(ret)
	e.edit = r.edits[i]
}

// allUsesGo reports whether an edit removes or replaces each use of the import spec, which
// the file then no longer imports. An import the file did not use stays.
func (r *fileRewriter) allUsesGo(spec *ast.ImportSpec) bool {
	pn := r.pkgName(spec)
	if pn == nil {
		return false
	}
	uses := 0
	for id, obj := range r.info.Uses {
		if obj != pn || !r.inFile(id) {
			continue
		}
		uses++
		at := r.offset(id.Pos())
		if !slices.ContainsFunc(r.edits, func(e edit) bool { return at >= e.start && at < e.end }) {
			return false
		}
	}
	return uses > 0
}

// mainModule returns the path of the main module of the loaded packages.
func mainModule(pkgs []*packages.Package) string {
	for _, pkg := range pkgs {
		if pkg.Module != nil && pkg.Module.Main {
			return pkg.Module.Path
		}
	}
	return ""
}

// moveGeneratedImports changes the imports of app-sdk's per-kind generated packages to the
// per-group package v3 generates. Both are named after the version, so qualifiers stay.
func (r *fileRewriter) moveGeneratedImports() {
	if r.groups == nil {
		return
	}
	for _, old := range sortedKeys(keys(r.imports)) {
		to, ok := r.groups.moved[old]
		if !ok {
			continue
		}
		is := r.imports[old]
		r.edits = append(r.edits, edit{r.offset(is.spec.Path.Pos()), r.offset(is.spec.Path.End()), strconv.Quote(to)})
		r.uses++
		// The file keeps the old path as its key: generatedNames looks names up by the
		// package they were loaded from.
	}
}
