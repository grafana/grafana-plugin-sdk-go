package migrate

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"
)

// clientGenerator is app-sdk's interface for building clients, which v3 replaces with
// *resourceclient.ClientRegistry.
const clientGenerator = appSDKPath + "/resource.ClientGenerator"

// isClientGenerator reports whether t is app-sdk's resource.ClientGenerator.
func isClientGenerator(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path()+"."+n.Obj().Name() == clientGenerator
}

// registries are the resource.ClientGenerator values that become client registries, by
// position (see declKey).
type registries struct {
	// vars are the variables, parameters and fields whose type becomes
	// *resourceclient.ClientRegistry.
	vars map[string]bool
	// direct are the uses of a generator variable that can take a registry in its place: an
	// argument to a function of the app's own code or its generated clients in another package,
	// or the receiver of ClientFor.
	direct map[string]bool
	// helpers are the test helpers that return a generator for a test API server (see
	// generatorHelpers), by the position of their name: the name of the helper that returns a
	// registry for the calls that can take one.
	helpers map[string]string
	// keptHelpers are the helpers that a call still takes a generator from: the registry
	// helper goes beside them. The others are replaced by it.
	keptHelpers map[string]bool
	// helperCalls are the calls of a helper whose result can be a registry, by the position of
	// the called name: the name of the registry helper to call.
	helperCalls map[string]string
	// inline are the plugin.BuildClientGenerator(…) calls, by position, that are the argument
	// for a parameter that becomes a registry, in a function that returns an error:
	// buildInlineRegistries builds a registry before the statement and passes it instead.
	inline map[string]bool
}

// registryVars finds the variables, parameters and fields of type resource.ClientGenerator in
// pkgs that can become *resourceclient.ClientRegistry, because each use hands the value on within
// module: to a function or field of the app's own code or its generated clients that takes a
// generator, or to ClientFor. Where the value comes from stays marked, except for
// plugin.BuildClientGenerator, which buildRegistries replaces.
//
// Generated code outside goGenPath, such as a client copied from another app, is neither
// rewritten nor regenerated, so what it declares keeps taking a generator, except for the
// client constructors of foreign kinds, which rewriteForeignClients replaces.
//
// A file is in each variant of its package, such as the package and its test variant, so
// the declarations are found by position, and a use in any variant counts: a use is direct
// only if it is in each variant that has it.
func registryVars(pkgs []*packages.Package, goGenPath string, foreign foreignKinds) registries {
	used, bad := make(map[string]bool), make(map[string]bool)
	regs := registries{vars: make(map[string]bool), direct: make(map[string]bool),
		helpers: make(map[string]string), keptHelpers: make(map[string]bool), helperCalls: make(map[string]string),
		inline: make(map[string]bool)}
	var calls []helperCall
	var inline []inlineCall
	kept := keptGenerated(pkgs, goGenPath)
	seen, direct := make(map[string]int), make(map[string]int)
	for _, pkg := range pkgs {
		if pkg.Module == nil || !pkg.Module.Main || pkg.TypesInfo == nil {
			continue
		}
		inModule := func(obj types.Object) bool {
			if obj == nil || obj.Pkg() == nil {
				return false
			}
			if m := fromGenerator.FindStringSubmatch(obj.Name()); m != nil && foreign[obj.Pkg().Path()+"."+m[1]] {
				return true // rewriteForeignClients gives it the registry
			}
			if kept[pkg.Fset.Position(obj.Pos()).Filename] {
				return false
			}
			p, m := obj.Pkg().Path(), pkg.Module.Path
			return p == m || strings.HasPrefix(p, m+"/")
		}
		u, b, d, all, hc, ic := registryUses(pkg, inModule)
		calls = append(calls, hc...)
		inline = append(inline, ic...)
		for v := range u {
			used[declKey(pkg.Fset, v)] = true
		}
		for v := range b {
			bad[declKey(pkg.Fset, v)] = true
		}
		for id := range all {
			seen[declKey(pkg.Fset, id)]++
		}
		for id := range d {
			direct[declKey(pkg.Fset, id)]++
		}
	}
	for k, n := range direct {
		if n == seen[k] {
			regs.direct[k] = true
		}
	}
	for k := range used {
		if !bad[k] {
			regs.vars[k] = true
		}
	}
	regs.helperRegistries(calls, bad)
	for _, c := range inline {
		if !bad[declKey(c.fset, c.param)] {
			regs.inline[declKey(c.fset, c.call)] = true
		}
	}
	return regs
}

// inlineCall is a plugin.BuildClientGenerator(…) call that is the argument for param, in a
// function that returns an error.
type inlineCall struct {
	call  *ast.CallExpr
	param types.Object
	fset  *token.FileSet
}

// isTestFile reports whether the file at pos is a test file.
func isTestFile(fset *token.FileSet, pos token.Pos) bool {
	return strings.HasSuffix(fset.Position(pos).Filename, "_test.go")
}

// helperCall is a call of a generator helper that is the argument for param, a parameter of a
// function in the same package.
type helperCall struct {
	helper *ast.FuncDecl
	call   *ast.Ident // the called name
	param  types.Object
	fset   *token.FileSet
	scope  *types.Scope // the package's
}

// helperRegistries names the registry helper for each generator helper that a call can take a
// registry from, because the parameter it is given to becomes a registry, and records those
// calls.
func (regs registries) helperRegistries(calls []helperCall, bad map[string]bool) {
	names := make(map[string]string)
	for _, c := range calls {
		h := declKey(c.fset, c.helper.Name)
		if c.param == nil || bad[declKey(c.fset, c.param)] {
			regs.keptHelpers[h] = true
			continue
		}
		if _, ok := names[h]; !ok {
			names[h] = registryHelperName(c.helper.Name.Name, c.scope)
		}
		regs.helperCalls[declKey(c.fset, c.call)] = names[h]
	}
	maps.Copy(regs.helpers, names)
}

// registryHelperName returns the name for the helper that returns a registry in place of the
// generator helper name, one the package does not declare.
func registryHelperName(name string, scope *types.Scope) string {
	base := name + "Registry"
	for _, g := range []string{"ClientGenerator", "Generator"} {
		if strings.Contains(name, g) {
			base = strings.Replace(name, g, "Registry", 1)
			break
		}
	}
	out := base
	for i := 2; scope.Lookup(out) != nil; i++ {
		out = base + strconv.Itoa(i)
	}
	return out
}

// restConfig is client-go's configuration for a Kubernetes API server.
const restConfig = "k8s.io/client-go/rest.Config"

// generatorHelpers returns the functions of pkg's test files that return a generator for a test
// API server, which v3's resourceclient.NewHTTPAPIClient reaches in the same way:
//
//	func f(…) resource.ClientGenerator {
//		return plugin.BuildClientGenerator(rest.Config{Host: host, APIPath: "/apis"})
//	}
//
// with APIPath "/apis" or not set.
func generatorHelpers(pkg *packages.Package) map[types.Object]*ast.FuncDecl {
	out := make(map[types.Object]*ast.FuncDecl)
	for _, file := range pkg.Syntax {
		if !strings.HasSuffix(pkg.Fset.Position(file.Package).Filename, "_test.go") {
			continue
		}
		for _, d := range file.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv != nil || fd.Body == nil {
				continue
			}
			if _, ok := helperHost(pkg.TypesInfo, fd); ok {
				out[pkg.TypesInfo.Defs[fd.Name]] = fd
			}
		}
	}
	return out
}

// helperHost returns the Host of the rest.Config that fd, a generator helper, builds its
// generator from.
func helperHost(info *types.Info, fd *ast.FuncDecl) (ast.Expr, bool) {
	res := fd.Type.Results
	if res == nil || len(res.List) != 1 || len(res.List[0].Names) > 0 || !isClientGenerator(info.TypeOf(res.List[0].Type)) {
		return nil, false
	}
	if len(fd.Body.List) != 1 {
		return nil, false
	}
	ret, ok := fd.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return nil, false
	}
	call, ok := ast.Unparen(ret.Results[0]).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return nil, false
	}
	if fn := typeutil.Callee(info, call); fn == nil || fn.Pkg() == nil || fn.Pkg().Path()+"."+fn.Name() != buildClientGenerator {
		return nil, false
	}
	lit, ok := ast.Unparen(call.Args[0]).(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	n, ok := types.Unalias(info.TypeOf(lit)).(*types.Named)
	if !ok || n.Obj().Pkg() == nil || n.Obj().Pkg().Path()+"."+n.Obj().Name() != restConfig {
		return nil, false
	}
	var host ast.Expr
	for _, e := range lit.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok {
			return nil, false
		}
		key, _ := kv.Key.(*ast.Ident)
		switch {
		case key == nil:
			return nil, false
		case key.Name == "Host":
			host = kv.Value
		case key.Name == "APIPath":
			if tv := info.Types[kv.Value]; tv.Value == nil || tv.Value.ExactString() != strconv.Quote("/apis") {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return host, host != nil
}

// declKey is where obj is declared, the same in each variant of its package.
func declKey(fset *token.FileSet, obj interface{ Pos() token.Pos }) string {
	p := fset.Position(obj.Pos())
	return p.Filename + ":" + strconv.Itoa(p.Offset)
}

// keptGenerated returns the generated files of the main module that are outside goGenPath,
// by name.
func keptGenerated(pkgs []*packages.Package, goGenPath string) map[string]bool {
	kept := make(map[string]bool)
	for _, pkg := range pkgs {
		if pkg.Module == nil || !pkg.Module.Main {
			continue
		}
		prefix := generatedPrefix(pkg.Module.Path, goGenPath)
		if prefix == "" || pkg.PkgPath == prefix || strings.HasPrefix(pkg.PkgPath, prefix+"/") {
			continue // without goGenPath, which generated code stays is not known
		}
		for file := range generatedFiles(pkg) {
			kept[pkg.Fset.Position(file.Package).Filename] = true
		}
	}
	return kept
}

// registryUses returns the resource.ClientGenerator variables of pkg that are used, those
// that cannot change type, the uses that can take a registry directly, and every use.
// inModule reports whether a function or field can change to take a registry.
func registryUses(pkg *packages.Package, inModule func(types.Object) bool) (used, bad map[types.Object]bool, direct, all map[*ast.Ident]bool, calls []helperCall, inline []inlineCall) {
	info := pkg.TypesInfo
	vars := make(map[types.Object]bool)
	for id, obj := range info.Defs {
		if v, ok := obj.(*types.Var); ok && id.Name != "_" && isClientGenerator(v.Type()) {
			vars[v] = true
		}
	}
	used, bad = make(map[types.Object]bool), make(map[types.Object]bool)
	direct, all = make(map[*ast.Ident]bool), make(map[*ast.Ident]bool)
	if len(vars) == 0 {
		return used, bad, direct, all, nil, nil
	}
	var passes []pass
	for _, file := range pkg.Syntax {
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			obj := info.Uses[id]
			if _, tracked := vars[obj]; !tracked {
				return true
			}
			used[obj] = true
			all[id] = true
			expr, parent := useOf(stack[:len(stack)-1], id)
			to, ok := handsOn(info, pkg.Types, parent, expr, inModule)
			if !ok {
				bad[obj] = true
			} else if to == nil && expr == ast.Expr(id) && takesRegistry(parent, expr) {
				direct[id] = true
			} else if _, tracked := vars[to]; tracked {
				p := pass{from: obj, to: to}
				if expr == ast.Expr(id) {
					p.id = id
				}
				// A test that hands on a generator does not keep the code it tests on one.
				p.test = isTestFile(pkg.Fset, id.Pos()) && !isTestFile(pkg.Fset, to.Pos())
				passes = append(passes, p)
			} else if to != nil {
				bad[obj] = true // a field or variable of another type
			}
			return true
		})
	}
	helpers := generatorHelpers(pkg)
	given, calls, inline := givenGenerators(pkg.Fset, info, pkg.Syntax, vars, helpers, pkg.Types)
	// A helper called other than as such an argument keeps returning a generator.
	for obj, fd := range helpers {
		n := 0
		for _, c := range calls {
			if c.helper == fd {
				n++
			}
		}
		for _, o := range info.Uses {
			if o == obj {
				n--
			}
		}
		if n < 0 {
			calls = append(calls, helperCall{helper: fd})
		}
	}
	for v := range given {
		bad[v] = true
	}
	spreadBad(passes, bad, direct, generatorSources(info, pkg.Syntax), pkg.Types)
	for i := range calls {
		calls[i].fset, calls[i].scope = pkg.Fset, pkg.Types.Scope()
	}
	for i := range inline {
		inline[i].fset = pkg.Fset
	}
	return used, bad, direct, all, calls, inline
}

// givenGenerators returns the parameters and fields that are given a generator other than one
// of vars, such as the result of a call: they keep taking a generator. These are not:
//
//   - a call of one of helpers given to a parameter of a function in package local: it is
//     returned, and calls the registry helper if the parameter becomes a registry;
//   - a plugin.BuildClientGenerator(…) call in a function that returns an error: it is
//     returned, and becomes a registry built before its statement if the parameter becomes one;
//   - what a test gives to code outside the tests, which the rewrite marks instead.
func givenGenerators(fset *token.FileSet, info *types.Info, files []*ast.File, vars map[types.Object]bool, helpers map[types.Object]*ast.FuncDecl, local *types.Package) (map[types.Object]bool, []helperCall, []inlineCall) {
	out := make(map[types.Object]bool)
	var calls []helperCall
	var inline []inlineCall
	helperOf := func(e ast.Expr) (*ast.FuncDecl, *ast.Ident) {
		call, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok {
			return nil, nil
		}
		id, ok := ast.Unparen(call.Fun).(*ast.Ident)
		if !ok {
			return nil, nil
		}
		return helpers[info.Uses[id]], id
	}
	other := func(e ast.Expr) bool {
		if !isClientGenerator(info.TypeOf(e)) || isNil(info, e) {
			return false
		}
		switch e := ast.Unparen(e).(type) {
		case *ast.Ident:
			return !vars[info.Uses[e]]
		case *ast.SelectorExpr: // a field
			return !vars[info.Uses[e.Sel]]
		}
		return true
	}
	for _, file := range files {
		test := isTestFile(fset, file.Package)
		// A test's value given to code outside the tests is marked, not kept.
		fromTest := func(p types.Object) bool { return test && !isTestFile(fset, p.Pos()) }
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			switch n := n.(type) {
			case *ast.CallExpr:
				for _, arg := range n.Args {
					p, ok := paramFor(info, n, arg)
					if !ok {
						continue
					}
					if h, id := helperOf(arg); h != nil && p.Pkg() == local {
						calls = append(calls, helperCall{helper: h, call: id, param: p})
					} else if c, ok := buildCall(info, arg); ok {
						// A call that cannot become a registry is marked, as a variable from one is.
						if _, ok := errorReturn(info, stack); ok && !test {
							inline = append(inline, inlineCall{call: c, param: p})
						}
					} else if other(arg) && !fromTest(p) {
						out[p] = true
					}
				}
			case *ast.KeyValueExpr:
				if key, ok := n.Key.(*ast.Ident); ok && info.Uses[key] != nil && other(n.Value) && !fromTest(info.Uses[key]) {
					out[info.Uses[key]] = true
				}
			}
			return true
		})
	}
	return out, calls, inline
}

// buildCall returns arg if it is a plugin.BuildClientGenerator(…) call.
func buildCall(info *types.Info, arg ast.Expr) (*ast.CallExpr, bool) {
	call, ok := ast.Unparen(arg).(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	fn := typeutil.Callee(info, call)
	return call, fn != nil && fn.Pkg() != nil && fn.Pkg().Path()+"."+fn.Name() == buildClientGenerator
}

// pass is a use that hands a generator to another variable of the same type: the use is fine
// only if that variable becomes a registry too.
type pass struct {
	from, to types.Object
	id       *ast.Ident // the use, if it is the variable itself
	// test is a use in a test that hands the value to code outside the tests: a generator
	// there does not keep that code on one, and the rewrite marks the use.
	test bool
}

// spreadBad marks the variables of local that cannot change type through passes: a value
// handed to a variable that cannot change cannot change either, and the other way round,
// except from a source: the variables it is handed to take the registry added beside it, so
// those uses are direct.
func spreadBad(passes []pass, bad map[types.Object]bool, direct map[*ast.Ident]bool, sources map[types.Object]bool, local *types.Package) {
	for changed := true; changed; {
		changed = false
		for _, p := range passes {
			if bad[p.from] == bad[p.to] || p.to.Pkg() != local || (bad[p.from] && (sources[p.from] || p.test)) {
				continue
			}
			bad[p.from], bad[p.to] = true, true
			changed = true
		}
	}
	for _, p := range passes {
		if sources[p.from] && p.id != nil && !bad[p.to] {
			direct[p.id] = true
		}
	}
}

// takesRegistry reports whether expr, which handsOn accepts without a variable to hand it to,
// can be given a registry in place of the generator: an argument or the receiver of ClientFor.
func takesRegistry(parent ast.Node, expr ast.Expr) bool {
	switch p := parent.(type) {
	case *ast.CallExpr:
		return true
	case *ast.SelectorExpr:
		return p.X == expr
	}
	return false
}

// generatorSources returns the variables declared by x := plugin.BuildClientGenerator(…) in a
// function that returns an error.
func generatorSources(info *types.Info, files []*ast.File) map[types.Object]bool {
	out := make(map[types.Object]bool)
	for _, file := range files {
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			if obj := generatorSource(info, n); obj != nil {
				if _, ok := errorReturn(info, stack); ok {
					out[obj] = true
				}
			}
			return true
		})
	}
	return out
}

// generatorSource returns the variable n declares, if it is x := plugin.BuildClientGenerator(…).
func generatorSource(info *types.Info, n ast.Node) types.Object {
	a, ok := n.(*ast.AssignStmt)
	if !ok || a.Tok != token.DEFINE || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
		return nil
	}
	call, ok := a.Rhs[0].(*ast.CallExpr)
	if !ok {
		return nil
	}
	if fn := typeutil.Callee(info, call); fn == nil || fn.Pkg() == nil || fn.Pkg().Path()+"."+fn.Name() != buildClientGenerator {
		return nil
	}
	lhs, ok := a.Lhs[0].(*ast.Ident)
	if !ok {
		return nil
	}
	return info.Defs[lhs]
}

// useOf returns the expression a use of a variable is, the identifier or a selector x.field
// without parentheses, and the node that holds it.
func useOf(parents []ast.Node, id *ast.Ident) (ast.Expr, ast.Node) {
	var expr ast.Expr = id
	if len(parents) > 0 {
		if sel, ok := parents[len(parents)-1].(*ast.SelectorExpr); ok && sel.Sel == id {
			expr, parents = sel, parents[:len(parents)-1]
		}
	}
	for len(parents) > 0 {
		p, ok := parents[len(parents)-1].(*ast.ParenExpr)
		if !ok {
			return expr, parents[len(parents)-1]
		}
		expr, parents = p, parents[:len(parents)-1]
	}
	return expr, nil
}

// handsOn reports whether the use expr in parent can take a client registry instead of a
// generator, and returns the variable it hands the value to, if any.
// A variable it returns must become a registry too: a parameter of a function in package local,
// a field, or the variable on the left of an assignment.
func handsOn(info *types.Info, local *types.Package, parent ast.Node, expr ast.Expr, inModule func(types.Object) bool) (types.Object, bool) {
	switch p := parent.(type) {
	case *ast.CallExpr:
		// A parameter of a function outside this package, such as a generated client
		// constructor, takes a registry once it is regenerated or rewritten too.
		to, ok := paramFor(info, p, expr)
		if !ok || !inModule(typeutil.Callee(info, p)) {
			return nil, false
		}
		if to.Pkg() == local {
			return to, true
		}
		return nil, true
	case *ast.SelectorExpr: // gen.ClientFor(kind)
		return nil, p.X == expr && (p.Sel.Name == "ClientFor" || p.Sel.Name == "GetCustomRouteClient")
	case *ast.KeyValueExpr:
		if p.Key == expr {
			return nil, true // the field named in a composite literal: its value is checked on its own
		}
		key, _ := p.Key.(*ast.Ident)
		if key == nil || !inModule(info.Uses[key]) {
			return nil, false
		}
		return info.Uses[key], true
	case *ast.AssignStmt:
		if slices.Contains(p.Lhs, expr) {
			return nil, true // what is assigned is checked on its own
		}
		to := assignTarget(info, p, expr)
		return to, to != nil
	case *ast.BinaryExpr: // gen == nil
		return nil, isNil(info, p.X) || isNil(info, p.Y)
	}
	return nil, false
}

// paramFor returns the parameter of the function call takes arg as.
func paramFor(info *types.Info, call *ast.CallExpr, arg ast.Expr) (types.Object, bool) {
	sig, ok := types.Unalias(info.TypeOf(call.Fun)).(*types.Signature)
	if !ok {
		return nil, false
	}
	for i, a := range call.Args {
		if a != arg {
			continue
		}
		n := sig.Params().Len()
		if n == 0 {
			return nil, false
		}
		if i >= n {
			i = n - 1
		}
		p := sig.Params().At(i)
		return p, isClientGenerator(p.Type())
	}
	return nil, false // the call's function, not an argument
}

// assignTarget returns the variable that expr, on the right of an assignment, is assigned to.
func assignTarget(info *types.Info, a *ast.AssignStmt, expr ast.Expr) types.Object {
	if len(a.Lhs) != len(a.Rhs) {
		return nil
	}
	for i, r := range a.Rhs {
		if r != expr {
			continue
		}
		switch l := a.Lhs[i].(type) {
		case *ast.Ident:
			if obj := info.Defs[l]; obj != nil {
				return obj
			}
			return info.Uses[l]
		case *ast.SelectorExpr:
			return info.Uses[l.Sel]
		}
	}
	return nil
}

func isNil(info *types.Info, e ast.Expr) bool {
	return info.Types[e].IsNil()
}

// registryTypes replaces the resource.ClientGenerator type of the declarations in vars with
// *resourceclient.ClientRegistry. It returns the selectors it replaced, which collect leaves.
func (r *fileRewriter) registryTypes(vars map[string]bool) map[ast.Node]bool {
	done := make(map[ast.Node]bool)
	if len(vars) == 0 {
		return done
	}
	replace := func(typ ast.Expr, names []*ast.Ident) {
		sel, ok := typ.(*ast.SelectorExpr)
		if !ok || len(names) == 0 || done[sel] {
			return
		}
		for _, n := range names {
			if obj := r.info.Defs[n]; obj == nil || !vars[declKey(r.fset, obj)] {
				return
			}
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			return
		}
		pn, ok := r.info.Uses[x].(*types.PkgName)
		if !ok {
			return
		}
		for _, n := range names {
			r.registry[r.info.Defs[n]] = true
		}
		r.edits = append(r.edits, edit{r.offset(sel.Pos()), r.offset(sel.End()),
			"*" + r.ensureImport(v3Path+"/resourceclient") + ".ClientRegistry"})
		if is := r.importOf(pn); is != nil {
			is.refs--
		}
		r.uses++
		done[sel] = true
	}
	ast.Inspect(r.file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Field:
			replace(n.Type, n.Names)
		case *ast.ValueSpec:
			if n.Type != nil {
				replace(n.Type, n.Names)
			}
		}
		return true
	})
	return done
}

// buildClientGenerator is app-sdk's constructor for a generator from a kubeconfig.
const buildClientGenerator = appSDKPath + "/plugin.BuildClientGenerator"

// buildRegistries replaces each x := plugin.BuildClientGenerator(…) in a function that returns
// an error with a client registry built on grafanaclient.New:
//
//	grafana, err := grafanaclient.New()
//	if err != nil {
//		return nil, err
//	}
//	x := resourceclient.NewClientRegistry(grafana, resourceclient.DefaultClientConfig())
//
// when every use of x can take a registry. When some must stay a generator, such as
// simple.AppConfig's ClientGenerator, it keeps x, adds the registry after it as registry, and
// passes that to the uses that take one. It adds the nodes it rewrote to skip, which collect
// and markManual leave.
func (r *fileRewriter) buildRegistries(regs registries, skip map[ast.Node]bool) {
	var stack []ast.Node
	ast.Inspect(r.file, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		if a, ok := n.(*ast.AssignStmt); ok {
			r.buildRegistry(a, stack[:len(stack)-1], regs, skip)
		}
		return true
	})
}

func (r *fileRewriter) buildRegistry(a *ast.AssignStmt, parents []ast.Node, regs registries, skip map[ast.Node]bool) {
	x := generatorSource(r.info, a)
	if x == nil || len(parents) == 0 {
		return
	}
	block, ok := parents[len(parents)-1].(*ast.BlockStmt)
	if !ok {
		return
	}
	call := a.Rhs[0].(*ast.CallExpr)
	lhs := a.Lhs[0].(*ast.Ident)
	replace := regs.vars[declKey(r.fset, x)]
	var redirect []*ast.Ident
	if !replace {
		for id, obj := range r.info.Uses {
			if obj == x && regs.direct[declKey(r.fset, id)] {
				redirect = append(redirect, id)
			}
		}
		if len(redirect) == 0 {
			return
		}
	}
	scope := r.blockScope(block, parents)
	if scope == nil {
		return
	}
	ret, ok := errorReturn(r.info, parents)
	if !ok {
		return
	}
	errAssign, ok := r.laterErr(scope, block, a.Pos())
	if !ok {
		return
	}
	// What the call is given is dropped with it: it must not be the last use of a variable.
	if replace && r.dropsVar(call, parents) {
		return
	}
	client := r.newLocal(block, scope, a.Pos(), "grafana")
	name := lhs.Name
	if !replace {
		name = r.newLocal(block, scope, a.Pos(), "registry")
	}
	gc := r.ensureImport(v3Path + "/grafanaclient")
	rc := r.ensureImport(v3Path + "/resourceclient")
	build := func(ret []string) string {
		return client + ", err := " + gc + ".New()\n" +
			"if err != nil {\n" +
			"return " + strings.Join(append(slices.Clone(ret), "err"), ", ") + "\n" +
			"}\n" +
			name + " := " + rc + ".NewClientRegistry(" + client + ", " + rc + ".DefaultClientConfig())"
	}
	text := build(ret)
	r.errReturns = append(r.errReturns, errReturn{len(r.edits), a.Pos(), build})
	if replace {
		r.edits = append(r.edits, edit{r.offset(a.Pos()), r.offset(a.End()), text})
		skip[a] = true
		r.registry[x] = true
		r.dropQualifier(call.Fun)
	} else {
		r.errReturns[len(r.errReturns)-1].text = func(ret []string) string { return "\n" + build(ret) }
		r.edits = append(r.edits, edit{r.offset(a.End()), r.offset(a.End()), "\n" + text})
		skip[call.Fun] = true
		for _, id := range redirect {
			r.edits = append(r.edits, edit{r.offset(id.Pos()), r.offset(id.End()), name})
			r.redirected[id] = true
		}
	}
	if errAssign != nil {
		r.edits = append(r.edits, edit{r.offset(errAssign.TokPos), r.offset(errAssign.TokPos) + len(":="), "="})
	}
	r.uses++
}

// blockScope returns the scope of block, whose parents are given: a function's body has the
// scope of its type.
func (r *fileRewriter) blockScope(block *ast.BlockStmt, parents []ast.Node) *types.Scope {
	if len(parents) > 1 {
		switch f := parents[len(parents)-2].(type) {
		case *ast.FuncDecl:
			return r.info.Scopes[f.Type]
		case *ast.FuncLit:
			return r.info.Scopes[f.Type]
		}
	}
	return r.info.Scopes[block]
}

// freeName returns base, or base with a number, so that it is a name that neither scope, its
// outer scopes at pos, nor the file's imports use.
func (r *fileRewriter) freeName(scope *types.Scope, pos token.Pos, base string) string {
	name := base
	for i := 2; ; i++ {
		if scope.Lookup(name) == nil && !r.nameTaken(name) {
			if _, obj := scope.LookupParent(name, pos); obj == nil {
				return name
			}
		}
		name = base + strconv.Itoa(i)
	}
}

// laterErr checks the err that the client's line, before at, declares in block: a later line
// of block that declares err as its only new variable must assign it instead, and it returns
// that line. It reports false if err cannot be declared there.
func (r *fileRewriter) laterErr(scope *types.Scope, block *ast.BlockStmt, at token.Pos) (*ast.AssignStmt, bool) {
	obj := scope.Lookup("err")
	if obj == nil {
		return nil, true
	}
	if !types.Identical(obj.Type(), types.Universe.Lookup("error").Type()) {
		return nil, false
	}
	if obj.Pos() < at {
		return nil, true
	}
	def, only, ok := r.definingAssign(block, obj)
	if !ok || !only {
		return nil, ok
	}
	return def, true
}

// dropQualifier counts out the import that the qualified name fun uses.
func (r *fileRewriter) dropQualifier(fun ast.Expr) {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return
	}
	if pn, ok := r.info.Uses[id].(*types.PkgName); ok {
		if is := r.importOf(pn); is != nil {
			is.refs--
		}
	}
}

// errorReturn returns the values that the innermost function in parents returns with an error,
// zero for each other result, if its last result is an error.
func errorReturn(info *types.Info, parents []ast.Node) ([]string, bool) {
	var sig *types.Signature
find:
	for _, n := range slices.Backward(parents) {
		switch f := n.(type) {
		case *ast.FuncDecl:
			if fn, ok := info.Defs[f.Name].(*types.Func); ok {
				sig = fn.Signature()
			}
			break find
		case *ast.FuncLit:
			sig, _ = types.Unalias(info.TypeOf(f)).(*types.Signature)
			break find
		}
	}
	if sig == nil || sig.Results().Len() == 0 {
		return nil, false
	}
	res := sig.Results()
	if !types.Identical(res.At(res.Len()-1).Type(), types.Universe.Lookup("error").Type()) {
		return nil, false
	}
	var out []string
	for i := range res.Len() - 1 {
		z, ok := zeroValue(res.At(i).Type())
		if !ok {
			return nil, false
		}
		out = append(out, z)
	}
	return out, true
}

// zeroValue returns the zero value of t as a literal, for the types that have one.
func zeroValue(t types.Type) (string, bool) {
	if _, ok := types.Unalias(t).(*types.TypeParam); ok {
		return "", false
	}
	switch u := t.Underlying().(type) {
	case *types.Pointer, *types.Interface, *types.Map, *types.Slice, *types.Chan, *types.Signature:
		return "nil", true
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return "false", true
		case u.Info()&types.IsString != 0:
			return `""`, true
		case u.Info()&types.IsNumeric != 0:
			return "0", true
		case u.Kind() == types.UnsafePointer:
			return "nil", true
		}
	}
	return "", false
}

// definingAssign returns the assignment of block that declares obj, and whether obj is its
// only new variable. It reports false if a declaration of another kind declares obj.
func (r *fileRewriter) definingAssign(block *ast.BlockStmt, obj types.Object) (def *ast.AssignStmt, only, ok bool) {
	for _, s := range block.List {
		a, ok := s.(*ast.AssignStmt)
		if !ok || a.Tok != token.DEFINE {
			continue
		}
		found, others := false, false
		for _, l := range a.Lhs {
			id, ok := l.(*ast.Ident)
			if !ok || id.Name == "_" {
				continue
			}
			switch def := r.info.Defs[id]; {
			case def == obj:
				found = true
			case def != nil:
				others = true
			}
		}
		if found {
			return a, !others, true
		}
	}
	return nil, false, false
}

// dropsVar reports whether the arguments of call use a variable declared in the function's
// body that has no other use.
func (r *fileRewriter) dropsVar(call *ast.CallExpr, parents []ast.Node) bool {
	var body *ast.BlockStmt
	for i := len(parents) - 1; i >= 0 && body == nil; i-- { // the innermost function
		switch f := parents[i].(type) {
		case *ast.FuncDecl:
			body = f.Body
		case *ast.FuncLit:
			body = f.Body
		}
	}
	if body == nil {
		return true
	}
	inCall := make(map[types.Object]int)
	ast.Inspect(call, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if v, ok := r.info.Uses[id].(*types.Var); ok && v.Pos() > body.Lbrace && v.Pos() < body.Rbrace {
				inCall[v]++
			}
		}
		return true
	})
	for v, n := range inCall {
		total := 0
		for _, obj := range r.info.Uses {
			if obj == v {
				total++
			}
		}
		if total == n {
			return true
		}
	}
	return false
}

// helperRegistries writes the registry helper for each generator helper of the file that
// regs names one for, and points the calls that take a registry at it:
//
//	func testRegistry(host string) *resourceclient.ClientRegistry {
//		api, err := resourceclient.NewHTTPAPIClient(host, nil)
//		if err != nil {
//			panic(err)
//		}
//		return resourceclient.NewClientRegistry(api, resourceclient.DefaultClientConfig())
//	}
//
// It goes after the helper, or in its place when no call still takes a generator from it.
// The helper's parameters stay, so that its Host expression can use them.
func (r *fileRewriter) helperRegistries(regs registries) {
	for _, d := range r.file.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		name, ok := regs.helpers[declKey(r.fset, fd.Name)]
		if !ok {
			continue
		}
		host, ok := helperHost(r.info, fd)
		if !ok {
			continue
		}
		// The helper's body is new, so only its parameters and the names around it count.
		scope := r.info.Scopes[fd.Type]
		free := func(base string) string {
			name := base
			for i := 2; ; i++ {
				if _, obj := scope.LookupParent(name, fd.Body.Lbrace); obj == nil {
					return name
				}
				name = base + strconv.Itoa(i)
			}
		}
		api, err := free("api"), free("err")
		rc := r.ensureImport(v3Path + "/resourceclient")
		params := string(r.data[r.offset(fd.Type.Params.Opening)+1 : r.offset(fd.Type.Params.Closing)])
		fn := func(name string) string {
			return "func " + name + "(" + params + ") *" + rc + ".ClientRegistry {\n" +
				api + ", " + err + " := " + rc + ".NewHTTPAPIClient(" + r.textOf(host) + ", nil)\n" +
				"if " + err + " != nil {\npanic(" + err + ")\n}\n" +
				"return " + rc + ".NewClientRegistry(" + api + ", " + rc + ".DefaultClientConfig())\n}"
		}
		doc := "// " + name + " returns a v3 client registry for the API server that " + fd.Name.Name + " reaches.\n"
		if regs.keptHelpers[declKey(r.fset, fd.Name)] {
			r.edits = append(r.edits, edit{r.offset(fd.End()), r.offset(fd.End()), "\n\n" + doc + fn(name)})
		} else {
			start := fd.Pos()
			if fd.Doc != nil {
				start = fd.Doc.Pos()
			}
			doc = "// " + name + " returns a v3 client registry for a test API server.\n"
			r.edits = append(r.edits, edit{r.offset(start), r.offset(fd.End()), doc + fn(name)})
			r.skip[fd] = true
		}
		r.uses++
	}
	for id := range r.info.Uses {
		if name := regs.helperCalls[declKey(r.fset, id)]; name != "" && r.inFile(id) {
			r.edits = append(r.edits, edit{r.offset(id.Pos()), r.offset(id.End()), name})
		}
	}
}

const noteTestGenerator = "This test gives an app-sdk generator to code that now takes a `*resourceclient.ClientRegistry`. " +
	"Build the registry with `resourceclient.NewClientRegistry` on `resourceclient.NewHTTPAPIClient` for a test server, " +
	"or on `grafanaclient.New`."

// buildInlineRegistries replaces each plugin.BuildClientGenerator(…) call that regs.inline
// names with a registry built before its statement, as buildRegistries does for a variable:
//
//	grafana, err := grafanaclient.New()
//	if err != nil {
//		return nil, err
//	}
//	registry := resourceclient.NewClientRegistry(grafana, resourceclient.DefaultClientConfig())
//	clients, err := newClientTester(registry)
func (r *fileRewriter) buildInlineRegistries(regs registries) {
	if len(regs.inline) == 0 {
		return
	}
	var stack []ast.Node
	ast.Inspect(r.file, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		if call, ok := n.(*ast.CallExpr); ok && regs.inline[declKey(r.fset, call)] {
			r.buildInlineRegistry(call, stack[:len(stack)-1])
		}
		return true
	})
}

func (r *fileRewriter) buildInlineRegistry(call *ast.CallExpr, parents []ast.Node) {
	// The statement of a block that holds the call: the registry goes before it.
	var stmt ast.Stmt
	at := -1
	for i := len(parents) - 1; i >= 1; i-- {
		if _, ok := parents[i-1].(*ast.BlockStmt); ok {
			stmt, _ = parents[i].(ast.Stmt)
			at = i - 1
			break
		}
	}
	if stmt == nil {
		return
	}
	if _, loop := stmt.(*ast.ForStmt); loop {
		return // the call may run more than once
	}
	block := parents[at].(*ast.BlockStmt)
	scope := r.blockScope(block, parents[:at+1])
	if scope == nil {
		return
	}
	ret, ok := errorReturn(r.info, parents)
	if !ok {
		return
	}
	errAssign, ok := r.laterErr(scope, block, stmt.Pos())
	if !ok || r.dropsVar(call, parents) {
		return
	}
	client := r.newLocal(block, scope, stmt.Pos(), "grafana")
	name := r.newLocal(block, scope, stmt.Pos(), "registry")
	gc := r.ensureImport(v3Path + "/grafanaclient")
	rc := r.ensureImport(v3Path + "/resourceclient")
	build := func(ret []string) string {
		return client + ", err := " + gc + ".New()\n" +
			"if err != nil {\n" +
			"return " + strings.Join(append(slices.Clone(ret), "err"), ", ") + "\n" +
			"}\n" +
			name + " := " + rc + ".NewClientRegistry(" + client + ", " + rc + ".DefaultClientConfig())\n"
	}
	// The zero values change if rewriteAppWiring changes the function's results: only a
	// function declaration's.
	if _, lit := innermostFunc(parents).(*ast.FuncLit); !lit {
		r.errReturns = append(r.errReturns, errReturn{len(r.edits), stmt.Pos(), build})
	}
	r.edits = append(r.edits,
		edit{r.offset(stmt.Pos()), r.offset(stmt.Pos()), build(ret)},
		edit{r.offset(call.Pos()), r.offset(call.End()), name})
	if errAssign != nil {
		r.edits = append(r.edits, edit{r.offset(errAssign.TokPos), r.offset(errAssign.TokPos) + len(":="), "="})
	}
	r.skip[call] = true
	r.dropQualifier(call.Fun)
	r.uses++
}

// innermostFunc returns the innermost function declaration or literal in parents.
func innermostFunc(parents []ast.Node) ast.Node {
	for _, n := range slices.Backward(parents) {
		switch n.(type) {
		case *ast.FuncDecl, *ast.FuncLit:
			return n
		}
	}
	return nil
}

// newLocal returns a name for a variable declared in block at pos that freeName allows and that
// no other variable this rewrite adds to block has.
func (r *fileRewriter) newLocal(block *ast.BlockStmt, scope *types.Scope, pos token.Pos, base string) string {
	taken := r.locals[block]
	if taken == nil {
		taken = make(map[string]bool)
		r.locals[block] = taken
	}
	name := r.freeName(scope, pos, base)
	for i := 2; taken[name]; i++ {
		name = r.freeName(scope, pos, base+strconv.Itoa(i))
	}
	taken[name] = true
	return name
}

// markTestGenerators marks the calls in a test file that give an app-sdk generator to a
// parameter that becomes a registry, when the argument does not become one.
func (r *fileRewriter) markTestGenerators(regs registries) {
	if !isTestFile(r.fset, r.file.Package) {
		return
	}
	ast.Inspect(r.file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		for _, arg := range call.Args {
			p, ok := paramFor(r.info, call, arg)
			if !ok || isNil(r.info, arg) || isTestFile(r.fset, p.Pos()) || !regs.vars[declKey(r.fset, p)] {
				continue
			}
			if !r.becomesRegistry(arg, regs) {
				r.addTodo(arg.Pos(), "resource.ClientGenerator", noteTestGenerator)
			}
		}
		return true
	})
}

// becomesRegistry reports whether arg, a generator, is a registry after this file's rewrite.
func (r *fileRewriter) becomesRegistry(arg ast.Expr, regs registries) bool {
	switch a := ast.Unparen(arg).(type) {
	case *ast.Ident:
		return r.registry[r.info.Uses[a]] || r.redirected[a]
	case *ast.SelectorExpr:
		return r.registry[r.info.Uses[a.Sel]]
	case *ast.CallExpr:
		if regs.inline[declKey(r.fset, a)] {
			return true
		}
		id, ok := ast.Unparen(a.Fun).(*ast.Ident)
		return ok && regs.helperCalls[declKey(r.fset, id)] != ""
	}
	return false
}
