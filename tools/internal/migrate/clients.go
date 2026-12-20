package migrate

import (
	"go/ast"
	"go/token"
	"go/types"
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

// registryVars returns the variables, parameters and fields of type resource.ClientGenerator in
// pkg that can become *resourceclient.ClientRegistry, because each use hands the value on within
// module: to a function or field of the app's own code or its generated clients that takes a
// generator, or to ClientFor. Where the value comes from, such as plugin.BuildClientGenerator,
// stays marked: building the registry is part of wiring the plugin.
//
// A file is in each variant of its package, such as the package and its test variant, so
// the declarations are found by position, and a use in any variant counts.
func registryVars(pkgs []*packages.Package) map[string]bool {
	used, bad := make(map[string]bool), make(map[string]bool)
	for _, pkg := range pkgs {
		if pkg.Module == nil || !pkg.Module.Main || pkg.TypesInfo == nil {
			continue
		}
		u, b := registryUses(pkg, pkg.Module.Path)
		for v := range u {
			used[declKey(pkg.Fset, v)] = true
		}
		for v := range b {
			bad[declKey(pkg.Fset, v)] = true
		}
	}
	out := make(map[string]bool)
	for k := range used {
		if !bad[k] {
			out[k] = true
		}
	}
	return out
}

// declKey is where obj is declared, the same in each variant of its package.
func declKey(fset *token.FileSet, obj types.Object) string {
	p := fset.Position(obj.Pos())
	return p.Filename + ":" + strconv.Itoa(p.Offset)
}

// registryUses returns the resource.ClientGenerator variables of pkg that are used, and those
// that cannot change type.
func registryUses(pkg *packages.Package, module string) (used, bad map[types.Object]bool) {
	info := pkg.TypesInfo
	vars := make(map[types.Object]bool)
	for id, obj := range info.Defs {
		if v, ok := obj.(*types.Var); ok && id.Name != "_" && isClientGenerator(v.Type()) {
			vars[v] = true
		}
	}
	used, bad = make(map[types.Object]bool), make(map[types.Object]bool)
	if len(vars) == 0 {
		return used, bad
	}
	inModule := func(obj types.Object) bool {
		return obj != nil && obj.Pkg() != nil &&
			(obj.Pkg().Path() == module || strings.HasPrefix(obj.Pkg().Path(), module+"/"))
	}
	// passes are the uses that hand a value to another variable of the same type: a use is
	// fine only if that variable becomes a registry too.
	type pass struct{ from, to types.Object }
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
			expr, parent := useOf(stack[:len(stack)-1], id)
			to, ok := handsOn(info, pkg.Types, parent, expr, inModule)
			if !ok {
				bad[obj] = true
			} else if _, tracked := vars[to]; tracked {
				passes = append(passes, pass{obj, to})
			} else if to != nil {
				bad[obj] = true // a field or variable of another type
			}
			return true
		})
	}
	// A value handed to a variable that cannot change cannot change either, and the other
	// way round.
	for changed := true; changed; {
		changed = false
		for _, p := range passes {
			if bad[p.from] != bad[p.to] && p.to.Pkg() == pkg.Types {
				bad[p.from], bad[p.to] = true, true
				changed = true
			}
		}
	}
	return used, bad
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
