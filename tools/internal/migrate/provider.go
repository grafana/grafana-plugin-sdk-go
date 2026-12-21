package migrate

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

const (
	simpleNewAppProvider = appSDKPath + "/simple.NewAppProvider"
	appSDKProvider       = appSDKPath + "/app.Provider"
	appSDKConfig         = appSDKPath + "/app.Config"
	appSDKRun            = appSDKPath + "/plugin.Run"
	appSDKWithPluginID   = appSDKPath + "/plugin.WithPluginID"
)

// rewriteProviders rewrites an app-sdk provider of a factory that rewriteAppWiring rewrote,
//
//	func New(…) app.Provider {
//		return simple.NewAppProvider(manifestdata.LocalManifest(), nil, newApp)
//	}
//
// to return the configure function for v3's plugin.Run, which builds the RunOpts the factory
// returns. The factory's manifest is the generated PluginManifest, so the provider's goes. It
// rewrites only a factory that no longer reads its app.Config and that nothing else calls, and
// drops that parameter. It then rewrites app-sdk's plugin.Run(provider) in main to v3's, when
// its only other option is the plugin ID, which the manifest holds.
func (r *fileRewriter) rewriteProviders() {
	for _, d := range r.file.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if ok && fd.Body != nil {
			r.rewriteProvider(fd)
		}
	}
	r.rewriteRun()
}

func (r *fileRewriter) rewriteProvider(fd *ast.FuncDecl) {
	res := fd.Type.Results
	if res == nil || len(res.List) != 1 || len(res.List[0].Names) > 0 || !r.isNamed(res.List[0].Type, appSDKProvider) {
		return
	}
	if len(fd.Body.List) != 1 {
		return
	}
	ret, ok := fd.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return
	}
	call, ok := ast.Unparen(ret.Results[0]).(*ast.CallExpr)
	if !ok || len(call.Args) != 3 || !r.calls(call, simpleNewAppProvider) || !isNil(r.info, call.Args[1]) {
		return
	}
	w, args, ok := r.providerFactory(call.Args[2])
	if !ok {
		return
	}
	cfg := r.paramObj(w.params)
	if !w.manifest || cfg == nil || !r.isNamed(w.params.List[0].Type, appSDKConfig) ||
		r.pkgUseCount(cfg) > 0 || r.pkgUseCount(w.fn) != 1 {
		return
	}

	plugin := r.ensureImport(v3Path + "/plugin")
	configure := "func(" + plugin + ".StandardConfig) (" + plugin + ".RunOpts, error)"
	texts := make([]string, len(args))
	for i, a := range args {
		texts[i] = r.textOf(a)
	}
	// The edits of the other passes within what this replaces go.
	r.edits = slices.DeleteFunc(r.edits, func(e edit) bool {
		return within(e, r.offset(ret.Pos()), r.offset(ret.End())) ||
			within(e, r.offset(res.List[0].Type.Pos()), r.offset(res.List[0].Type.End()))
	})
	r.edits = append(r.edits,
		edit{r.offset(res.List[0].Type.Pos()), r.offset(res.List[0].Type.End()), configure},
		edit{r.offset(ret.Pos()), r.offset(ret.End()),
			"return " + configure + " {\nreturn " + w.fn.Name() + "(" + strings.Join(texts, ", ") + ")\n}"},
	)
	// The factory's app.Config parameter goes: the configure function builds what it read.
	param := w.params.List[0]
	end := w.params.Closing
	if len(w.params.List) > 1 {
		end = w.params.List[1].Pos()
	}
	r.edits = append(r.edits, edit{r.offset(param.Pos()), r.offset(end), ""})
	r.skip[param] = true
	r.skip[res.List[0].Type] = true
	r.skip[ret] = true
	r.dropTodo(w.body.Pos(), noteWiring)
	r.dropTodo(fd.Pos(), noteLocalManifest)
	r.sh.providers[r.pkgPath+"."+fd.Name.Name] = true
	r.uses++
}

// providerFactory returns the rewritten factory a provider passes to simple.NewAppProvider, and
// the arguments other than the app.Config that a function literal passes it.
func (r *fileRewriter) providerFactory(factory ast.Expr) (*appWiring, []ast.Expr, bool) {
	var w *appWiring
	var args []ast.Expr
	switch f := ast.Unparen(factory).(type) {
	case *ast.Ident:
		w = r.wired[r.info.Uses[f]]
		if w == nil || w.params.NumFields() != 1 {
			return nil, nil, false
		}
	case *ast.FuncLit:
		// func(cfg app.Config) (app.App, error) { return factory(cfg, …) }
		if f.Type.Params.NumFields() != 1 || len(f.Body.List) != 1 {
			return nil, nil, false
		}
		cfg := r.paramObj(f.Type.Params)
		inner, ok := f.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(inner.Results) != 1 {
			return nil, nil, false
		}
		fc, ok := ast.Unparen(inner.Results[0]).(*ast.CallExpr)
		if !ok || len(fc.Args) == 0 {
			return nil, nil, false
		}
		id, ok := fc.Fun.(*ast.Ident)
		if !ok {
			return nil, nil, false
		}
		w = r.wired[r.info.Uses[id]]
		first, ok := ast.Unparen(fc.Args[0]).(*ast.Ident)
		if w == nil || !ok || cfg == nil || r.info.Uses[first] != cfg {
			return nil, nil, false
		}
		for _, a := range fc.Args[1:] {
			if r.mentions(a, cfg) {
				return nil, nil, false
			}
		}
		args = fc.Args[1:]
	default:
		return nil, nil, false
	}
	return w, args, true
}

// rewriteRun rewrites app-sdk's plugin.Run(provider, plugin.WithPluginID(…)) to v3's
// plugin.Run(provider), for a provider that rewriteProvider rewrote.
func (r *fileRewriter) rewriteRun() {
	ast.Inspect(r.file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 || !r.calls(call, appSDKRun) {
			return true
		}
		provider, ok := ast.Unparen(call.Args[0]).(*ast.CallExpr)
		if !ok {
			return true
		}
		fn := r.callee(provider)
		if fn == nil || !r.sh.providers[fn.Pkg().Path()+"."+fn.Name()] {
			return true
		}
		for _, a := range call.Args[1:] {
			opt, ok := ast.Unparen(a).(*ast.CallExpr)
			if !ok || !r.calls(opt, appSDKWithPluginID) {
				return true
			}
		}
		plugin := r.ensureImport(v3Path + "/plugin")
		text := plugin + ".Run(" + r.textOf(provider) + ")"
		r.edits = slices.DeleteFunc(r.edits, func(e edit) bool { return within(e, r.offset(call.Pos()), r.offset(call.End())) })
		r.edits = append(r.edits, edit{r.offset(call.Pos()), r.offset(call.End()), text})
		r.skip[call] = true
		r.uses++
		return false
	})
}

// callee returns the function call calls, if it is a package-level function.
func (r *fileRewriter) callee(call *ast.CallExpr) *types.Func {
	var id *ast.Ident
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return nil
	}
	fn, ok := r.info.Uses[id].(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Signature().Recv() != nil {
		return nil
	}
	return fn
}

// isNamed reports whether t is the named type name, as package path and name.
func (r *fileRewriter) isNamed(t ast.Expr, name string) bool {
	n, ok := types.Unalias(r.info.TypeOf(t)).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path()+"."+n.Obj().Name() == name
}

// paramObj returns the variable of a function's first parameter, if it has one name.
func (r *fileRewriter) paramObj(params *ast.FieldList) types.Object {
	if params == nil || len(params.List) == 0 || len(params.List[0].Names) != 1 {
		return nil
	}
	return r.info.Defs[params.List[0].Names[0]]
}

// mentions reports whether n uses obj.
func (r *fileRewriter) mentions(n ast.Node, obj types.Object) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && r.info.Uses[id] == obj {
			found = true
		}
		return !found
	})
	return found
}

// pkgUseCount returns the number of uses of obj in its package, outside the code that another
// pass of this file drops.
func (r *fileRewriter) pkgUseCount(obj types.Object) int {
	n := 0
	for id, o := range r.info.Uses {
		if o != obj {
			continue
		}
		if r.inFile(id) && r.dropped(id.Pos()) {
			continue
		}
		n++
	}
	return n
}

// dropped reports whether the source at pos is deleted or replaced by an edit of this file.
func (r *fileRewriter) dropped(pos token.Pos) bool {
	at := r.offset(pos)
	for _, e := range r.edits {
		if at >= e.start && at < e.end {
			return true
		}
	}
	return false
}

// dropTodo removes a TODO(v3) note written for the declaration at pos.
func (r *fileRewriter) dropTodo(pos token.Pos, note string) {
	line := r.declStart(pos)
	todos := r.todos[line]
	for i, t := range todos {
		if t.note == note {
			r.todos[line] = append(todos[:i], todos[i+1:]...)
			if len(r.todos[line]) == 0 {
				delete(r.todos, line)
			}
			return
		}
	}
}
