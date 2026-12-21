package migrate

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/types/typeutil"
)

const (
	simpleNewApp   = appSDKPath + "/simple.NewApp"
	appSDKApp      = appSDKPath + "/app.App"
	appAdapterPath = appSDKPath + "/plugin/appadapter"

	noteWiring = "Rewritten to return `plugin.RunOpts` with the app's handlers. Call this function from the configure function " +
		"passed to v3's `plugin.Run`, in place of `simple.NewAppProvider` and app-sdk's `plugin.Run`."
	noteWatchers = "v3 has no watchers or reconcilers: the app-sdk ones are kept, unused, in `_ = []any{…}`. Move their work to " +
		"admission, to a `plugin.Runnable` that lists the resources it needs, or to Grafana, then delete them."
	noteConverters = noteDeclareConversions + " The app-sdk converters are kept, unused, in `_ = []any{…}`: delete them " +
		"once rules cover each direction."

	// noteDeclareConversions moves an app-sdk converter to the rules Grafana runs itself.
	noteDeclareConversions = "Port each direction to a rule in `plugin: conversions` (plugin.cue): a Risor script " +
		"(`engine: \"risor\"`), or `engine: \"noop\"` when only the version changes. Grafana runs these rules without calling the plugin. " +
		"A plugin callback (`engine: \"plugin\"`, served by `RunOpts.Handlers.Conversion`) is called for every converted object, " +
		"each item of a list included: keep it for conversions a script cannot express."
	noteRunnables = "Declare each target in the plugin manifest's runnables (`runnable` in plugin.cue), or rename it to one that is declared."
)

// appWiring is an app-sdk app factory that migrate rewrites to return plugin.RunOpts: a
// function with the results (app.App, error) that builds the app with
// simple.NewApp(simple.AppConfig{…}) and returns it.
type appWiring struct {
	fn      types.Object // the function, or nil for a function literal
	params  *ast.FieldList
	body    *ast.BlockStmt
	results *ast.FieldList
	newApp  *ast.AssignStmt // x, err := simple.NewApp(config)
	app     types.Object    // x
	config  *ast.CompositeLit
	// configStmt declares config, when newApp is given a variable.
	configStmt *ast.AssignStmt
	errCheck   *ast.IfStmt // if err != nil { return nil, err }, after newApp
	runnables  []*ast.ExprStmt
	returns    []*ast.ReturnStmt

	// What the rewrite writes, from the config.
	pre        []string // statements before handlers, such as the route mux
	admission  []string // appadapter.KindAdmission literals
	callRoute  string
	unused     []string // app-sdk values kept for the TODO, unused
	watchers   bool
	converters bool
	dropped    []ast.Node // values the rewrite drops
	mux        string
	manifest   bool // the RunOpts it returns set Manifest
}

// rewriteAppWiring rewrites the app-sdk app factories of the file to return plugin.RunOpts
// (see appWiring). It runs after the other passes, so the code it moves carries their edits.
func (r *fileRewriter) rewriteAppWiring(generated string) {
	r.dropKindAssertions()
	ast.Inspect(r.file, func(n ast.Node) bool {
		var ft *ast.FuncType
		var body *ast.BlockStmt
		var fn types.Object
		switch f := n.(type) {
		case *ast.FuncDecl:
			ft, body, fn = f.Type, f.Body, r.info.Defs[f.Name]
		case *ast.FuncLit:
			ft, body = f.Type, f.Body
		default:
			return true
		}
		if body == nil || !r.returnsApp(ft) {
			return true
		}
		if w, ok := r.findWiring(ft, body); ok {
			w.fn = fn
			r.writeWiring(w, generated)
		}
		return true
	})
}

// returnsApp reports whether ft's results are (app.App, error).
func (r *fileRewriter) returnsApp(ft *ast.FuncType) bool {
	if ft.Results == nil || len(ft.Results.List) != 2 || len(ft.Results.List[0].Names) > 1 {
		return false
	}
	t := r.info.TypeOf(ft.Results.List[0].Type)
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil || n.Obj().Pkg().Path()+"."+n.Obj().Name() != appSDKApp {
		return false
	}
	return types.Identical(r.info.TypeOf(ft.Results.List[1].Type), types.Universe.Lookup("error").Type())
}

// findWiring finds the simple.NewApp call that body returns, and checks that every use of
// the app it makes is one the rewrite replaces.
func (r *fileRewriter) findWiring(ft *ast.FuncType, body *ast.BlockStmt) (*appWiring, bool) {
	w := &appWiring{body: body, params: ft.Params, results: ft.Results}
	at := -1
	for i, s := range body.List {
		a, ok := s.(*ast.AssignStmt)
		if !ok || len(a.Lhs) != 2 || len(a.Rhs) != 1 {
			continue
		}
		call, ok := a.Rhs[0].(*ast.CallExpr)
		if !ok || len(call.Args) != 1 || !r.calls(call, simpleNewApp) {
			continue
		}
		if at >= 0 {
			return nil, false // two apps
		}
		at, w.newApp = i, a
	}
	if w.newApp == nil {
		return nil, false
	}
	x, ok := w.newApp.Lhs[0].(*ast.Ident)
	if !ok || r.obj(x) == nil {
		return nil, false
	}
	w.app = r.obj(x)
	if !r.findConfig(w, at) || !r.findErrCheck(w, at) {
		return nil, false
	}
	if !r.findAppUses(w) {
		return nil, false
	}
	return w, true
}

// obj returns the object an identifier declares or uses.
func (r *fileRewriter) obj(id *ast.Ident) types.Object {
	if obj := r.info.Defs[id]; obj != nil {
		return obj
	}
	return r.info.Uses[id]
}

// calls reports whether call calls the function named name, as package path and name.
func (r *fileRewriter) calls(call *ast.CallExpr, name string) bool {
	fn := typeutil.Callee(r.info, call)
	return fn != nil && fn.Pkg() != nil && fn.Pkg().Path()+"."+fn.Name() == name
}

// findConfig finds the simple.AppConfig literal given to simple.NewApp: the argument, or the
// literal a variable declared before it holds, used only there.
func (r *fileRewriter) findConfig(w *appWiring, at int) bool {
	arg := ast.Unparen(w.newApp.Rhs[0].(*ast.CallExpr).Args[0])
	if lit, ok := arg.(*ast.CompositeLit); ok {
		w.config = lit
		return true
	}
	id, ok := arg.(*ast.Ident)
	if !ok || r.info.Uses[id] == nil {
		return false
	}
	v := r.info.Uses[id]
	if r.useCount(v) != 1 {
		return false
	}
	for _, s := range w.body.List[:at] {
		a, ok := s.(*ast.AssignStmt)
		if !ok || a.Tok != token.DEFINE || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
			continue
		}
		if l, ok := a.Lhs[0].(*ast.Ident); ok && r.info.Defs[l] == v {
			lit, ok := ast.Unparen(a.Rhs[0]).(*ast.CompositeLit)
			if !ok {
				return false
			}
			w.config, w.configStmt = lit, a
			return true
		}
	}
	return false
}

// useCount returns the number of uses of obj in the file.
func (r *fileRewriter) useCount(obj types.Object) int {
	n := 0
	for id, o := range r.info.Uses {
		if o == obj && r.inFile(id) {
			n++
		}
	}
	return n
}

// findErrCheck finds if err != nil { return nil, err } right after simple.NewApp.
func (r *fileRewriter) findErrCheck(w *appWiring, at int) bool {
	errID, ok := w.newApp.Lhs[1].(*ast.Ident)
	if !ok || at+1 >= len(w.body.List) {
		return false
	}
	is, ok := w.body.List[at+1].(*ast.IfStmt)
	if !ok || is.Init != nil || is.Else != nil || len(is.Body.List) != 1 {
		return false
	}
	cond, ok := is.Cond.(*ast.BinaryExpr)
	if !ok || cond.Op != token.NEQ || !isNil(r.info, cond.Y) {
		return false
	}
	if id, ok := cond.X.(*ast.Ident); !ok || r.obj(id) != r.obj(errID) {
		return false
	}
	if _, ok := is.Body.List[0].(*ast.ReturnStmt); !ok {
		return false
	}
	// err must not be read after the check, which goes.
	if r.info.Defs[errID] != nil {
		for id, o := range r.info.Uses {
			if o == r.info.Defs[errID] && (id.Pos() < is.Pos() || id.Pos() >= is.End()) {
				return false
			}
		}
	}
	w.errCheck = is
	return true
}

// findAppUses checks that the app is only given runnables and returned, and finds the
// function's returns, outside the functions it declares.
func (r *fileRewriter) findAppUses(w *appWiring) bool {
	ast.Inspect(w.body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if n.Pos() < w.errCheck.Pos() || n.Pos() >= w.errCheck.End() {
				w.returns = append(w.returns, n)
			}
		}
		return true
	})
	for _, s := range w.body.List {
		es, ok := s.(*ast.ExprStmt)
		if !ok {
			continue
		}
		call, ok := es.X.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			continue
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "AddRunnable" {
			continue
		}
		if id, ok := sel.X.(*ast.Ident); ok && r.info.Uses[id] == w.app {
			w.runnables = append(w.runnables, es)
		}
	}
	allowed := 0
	for _, ret := range w.returns {
		if len(ret.Results) != 2 {
			return false
		}
		switch first := ast.Unparen(ret.Results[0]).(type) {
		case *ast.Ident:
			if isNil(r.info, first) {
				continue
			}
			if r.info.Uses[first] != w.app {
				return false
			}
			allowed++
			// app.ValidateManifest(…) as the error goes: plugin.Run checks the manifest.
			if call, ok := ast.Unparen(ret.Results[1]).(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "ValidateManifest" {
					if id, ok := sel.X.(*ast.Ident); ok && r.info.Uses[id] == w.app {
						allowed++
						w.dropped = append(w.dropped, call)
					}
				}
			}
		default:
			return false
		}
	}
	return r.useCount(w.app) == allowed+len(w.runnables)
}

// writeWiring writes the rewrite of w, unless its config has a field it does not know.
func (r *fileRewriter) writeWiring(w *appWiring, generated string) {
	var group string
	for _, el := range w.config.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			return
		}
		key, _ := kv.Key.(*ast.Ident)
		if key == nil {
			return
		}
		switch key.Name {
		case "Name", "KubeConfig", "ClientGenerator":
			w.dropped = append(w.dropped, kv.Value)
		case "ManagedKinds":
			g, ok := r.managedKinds(w, kv.Value)
			if !ok {
				return
			}
			group = g
		case "UnmanagedKinds":
			if !r.unmanagedKinds(w, kv.Value) {
				return
			}
		case "Converters":
			w.unused = append(w.unused, r.textOf(kv.Value))
			w.converters = true
		case "VersionedCustomRoutes", "Handler":
		default:
			return
		}
	}
	// Routes need the mux, and versioned routes the group, which the kinds give.
	for _, el := range w.config.Elts {
		kv := el.(*ast.KeyValueExpr)
		switch kv.Key.(*ast.Ident).Name {
		case "VersionedCustomRoutes":
			if group == "" {
				return
			}
			w.pre = append(w.pre, r.adapter()+".HandleVersionedRoutes("+r.muxName(w)+", "+group+", "+r.textOf(kv.Value)+")")
		case "Handler":
			w.callRoute = r.textOf(kv.Value)
		}
	}
	if w.mux != "" {
		if w.callRoute != "" {
			w.pre = append(w.pre, w.mux+`.Handle("/", `+w.callRoute+")")
		}
		w.pre = append([]string{w.mux + " := " + r.ensureImport("net/http") + ".NewServeMux()"}, w.pre...)
		w.callRoute = w.mux
	}
	if !r.dropUnusedLocals(w) {
		return
	}
	r.applyWiring(w, generated)
}

// adapter returns the name of the appadapter import.
func (r *fileRewriter) adapter() string { return r.ensureImport(appAdapterPath) }

// muxName returns the name of the route mux, choosing it on first use.
func (r *fileRewriter) muxName(w *appWiring) string {
	if w.mux == "" {
		w.mux = r.freeName(r.funcScope(w.body), w.newApp.Pos(), "mux")
	}
	return w.mux
}

// funcScope returns the scope of a function body.
func (r *fileRewriter) funcScope(body *ast.BlockStmt) *types.Scope {
	var scope *types.Scope
	ast.Inspect(r.file, func(n ast.Node) bool {
		switch f := n.(type) {
		case *ast.FuncDecl:
			if f.Body == body {
				scope = r.info.Scopes[f.Type]
			}
		case *ast.FuncLit:
			if f.Body == body {
				scope = r.info.Scopes[f.Type]
			}
		}
		return scope == nil
	})
	return scope
}

// managedKinds reads simple.AppConfig.ManagedKinds, and returns the group of its kinds as an
// expression.
func (r *fileRewriter) managedKinds(w *appWiring, v ast.Expr) (string, bool) {
	lit, ok := ast.Unparen(v).(*ast.CompositeLit)
	if !ok {
		return "", false
	}
	group := ""
	for _, el := range lit.Elts {
		mk, ok := ast.Unparen(el).(*ast.CompositeLit)
		if !ok {
			return "", false
		}
		fields := make(map[string]ast.Expr)
		for _, f := range mk.Elts {
			kv, ok := f.(*ast.KeyValueExpr)
			if !ok {
				return "", false
			}
			key, _ := kv.Key.(*ast.Ident)
			if key == nil {
				return "", false
			}
			fields[key.Name] = kv.Value
		}
		kind, ok := fields["Kind"]
		if !ok {
			return "", false
		}
		k := r.textOf(kind)
		if group == "" {
			group = k + ".Group"
		}
		var adm []string
		for name, val := range fields {
			switch name {
			case "Kind":
			case "Validator":
				adm = append(adm, "ValidateFunc: "+r.admissionFunc(val, "ValidateFunc", "Validate"))
			case "Mutator":
				adm = append(adm, "MutateFunc: "+r.admissionFunc(val, "MutateFunc", "Mutate"))
			case "Watcher", "Reconciler":
				w.unused = append(w.unused, r.textOf(val))
				w.watchers = true
			case "ReconcileOptions":
				w.dropped = append(w.dropped, val)
			case "CustomRoutes":
				w.pre = append(w.pre, r.adapter()+".HandleKindRoutes("+r.muxName(w)+", "+k+", "+r.textOf(val)+")")
			default:
				return "", false
			}
		}
		if v, ok := fields["Validator"]; ok {
			r.checkAdmission(kind, v, false)
		}
		if m, ok := fields["Mutator"]; ok {
			r.checkAdmission(kind, m, true)
		}
		if len(adm) > 0 {
			slices.Sort(adm) // MutateFunc, then ValidateFunc
			slices.Reverse(adm)
			w.admission = append(w.admission, r.adapter()+".KindAdmission{Kind: "+k+", "+strings.Join(adm, ", ")+"}")
		}
	}
	return group, true
}

// admissionFunc returns the function a simple.Validator or simple.Mutator value calls:
// field of &simple.Validator{ValidateFunc: f}, or the method of another value.
func (r *fileRewriter) admissionFunc(v ast.Expr, field, method string) string {
	if u, ok := ast.Unparen(v).(*ast.UnaryExpr); ok && u.Op == token.AND {
		if lit, ok := u.X.(*ast.CompositeLit); ok && len(lit.Elts) == 1 && r.isSimple(lit.Type) {
			if kv, ok := lit.Elts[0].(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.Ident); ok && key.Name == field {
					return r.textOf(kv.Value)
				}
			}
		}
	}
	return r.textOf(v) + "." + method
}

// isSimple reports whether t names a type of app-sdk's simple package.
func (r *fileRewriter) isSimple(t ast.Expr) bool {
	sel, ok := t.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	obj := r.info.Uses[sel.Sel]
	return obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == appSDKPath+"/simple"
}

// unmanagedKinds reads simple.AppConfig.UnmanagedKinds: only their watchers and reconcilers
// stay, unused.
func (r *fileRewriter) unmanagedKinds(w *appWiring, v ast.Expr) bool {
	lit, ok := ast.Unparen(v).(*ast.CompositeLit)
	if !ok {
		return false
	}
	for _, el := range lit.Elts {
		uk, ok := ast.Unparen(el).(*ast.CompositeLit)
		if !ok {
			return false
		}
		for _, f := range uk.Elts {
			kv, ok := f.(*ast.KeyValueExpr)
			if !ok {
				return false
			}
			key, _ := kv.Key.(*ast.Ident)
			if key == nil {
				return false
			}
			switch key.Name {
			case "Watcher", "Reconciler":
				w.unused = append(w.unused, r.textOf(kv.Value))
				w.watchers = true
			case "Kind", "ReconcileOptions":
				w.dropped = append(w.dropped, kv.Value)
			default:
				return false
			}
		}
	}
	return true
}

// textOf returns the source of n with the edits of the other passes applied.
func (r *fileRewriter) textOf(n ast.Node) string {
	start, end := r.offset(n.Pos()), r.offset(n.End())
	var in []edit
	for _, e := range r.edits {
		if within(e, start, end) {
			in = append(in, e)
		}
	}
	return string(applyEdits(r.data[start:end], in, start))
}

// dropUnusedLocals deletes the declarations of the function's variables that only the
// dropped values use, such as a generator only given to AppConfig.ClientGenerator. It
// reports false if one of them is not declared alone, as v := value.
func (r *fileRewriter) dropUnusedLocals(w *appWiring) bool {
	gone := func(id *ast.Ident) bool {
		if r.redirected[id] {
			return true // another pass gives the use another variable
		}
		pos := id.Pos()
		for _, n := range w.dropped {
			if pos >= n.Pos() && pos < n.End() {
				return true
			}
		}
		return false
	}
	for changed := true; changed; {
		changed = false
		for _, n := range slices.Clone(w.dropped) {
			for v := range r.localsIn(n, w.body) {
				left := 0
				for id, o := range r.info.Uses {
					if o == v && r.inFile(id) && !gone(id) {
						left++
					}
				}
				if left > 0 {
					continue
				}
				decl := r.declaringStmt(w.body, v)
				if decl == nil {
					return false
				}
				if !slices.Contains(w.dropped, ast.Node(decl)) {
					w.dropped = append(w.dropped, decl)
					changed = true
				}
			}
		}
	}
	return true
}

// localsIn returns the variables declared in body that n uses.
func (r *fileRewriter) localsIn(n ast.Node, body *ast.BlockStmt) map[types.Object]bool {
	out := make(map[types.Object]bool)
	ast.Inspect(n, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if v, ok := r.info.Uses[id].(*types.Var); ok && v.Pos() > body.Lbrace && v.Pos() < body.Rbrace {
				out[v] = true
			}
		}
		return true
	})
	return out
}

// declaringStmt returns the statement v := value of body that declares v, alone.
func (r *fileRewriter) declaringStmt(body *ast.BlockStmt, v types.Object) *ast.AssignStmt {
	var out *ast.AssignStmt
	ast.Inspect(body, func(n ast.Node) bool {
		a, ok := n.(*ast.AssignStmt)
		if !ok || out != nil {
			return out == nil
		}
		if a.Tok == token.DEFINE && len(a.Lhs) == 1 && len(a.Rhs) == 1 {
			if l, ok := a.Lhs[0].(*ast.Ident); ok && r.info.Defs[l] == v {
				out = a
			}
		}
		return true
	})
	return out
}

// applyWiring writes the edits of the rewrite.
func (r *fileRewriter) applyWiring(w *appWiring, generated string) {
	plugin := r.ensureImport(v3Path + "/plugin")
	// The function now returns plugin.RunOpts, also where another pass added a return.
	for _, e := range r.errReturns {
		if e.pos > w.body.Lbrace && e.pos < w.body.Rbrace {
			r.edits[e.edit].text = e.text([]string{plugin + ".RunOpts{}"})
		}
	}
	scope := r.funcScope(w.body)
	handlers := r.freeName(scope, w.newApp.Pos(), "handlers")
	var b strings.Builder
	for _, s := range w.pre {
		b.WriteString(s + "\n")
	}
	if len(w.unused) > 0 {
		b.WriteString("_ = []any{" + strings.Join(w.unused, ", ") + "} // TODO(v3) above\n")
	}
	b.WriteString(handlers + " := " + plugin + ".Handlers{\n")
	if len(w.admission) > 0 {
		b.WriteString("Admission: " + r.adapter() + ".NewKindAdmissionAdapter(\n" + strings.Join(w.admission, ",\n") + ",\n),\n")
	}
	if w.callRoute != "" {
		b.WriteString("CallRoute: " + r.ensureImport(v3Path+"/routes") + ".NewHandler(" + w.callRoute + "),\n")
	}
	b.WriteString("}")

	var removed []ast.Node
	var mine []edit
	replace := func(n ast.Node, text string) {
		removed = append(removed, n)
		mine = append(mine, edit{r.offset(n.Pos()), r.offset(n.End()), text})
	}
	// A statement that goes takes the comment right above it, and keeps what another pass
	// inserts after it, such as the registry built beside a generator.
	remove := func(n ast.Node) {
		removed = append(removed, n)
		at := r.offset(n.End())
		start, end := r.wholeLines(r.offset(r.leadingComment(n)), at)
		text := ""
		for i, e := range r.edits {
			if e.start == at && e.end == at {
				text += e.text
				r.edits[i].text = ""
			}
		}
		if text != "" && end > at {
			text = strings.TrimPrefix(text, "\n") + "\n"
		}
		mine = append(mine, edit{start, end, text})
	}
	opts := []string{}
	if m := r.manifestData(generated); m != "" {
		opts = append(opts, "Manifest: "+m+".PluginManifest()")
		w.manifest = true
	}
	opts = append(opts, "Handlers: "+handlers)
	if len(w.runnables) > 0 {
		var rs []string
		for _, s := range w.runnables {
			arg := s.X.(*ast.CallExpr).Args[0]
			rs = append(rs, r.adapter()+".Runnable("+`"`+targetName(arg)+`", `+r.textOf(arg)+")")
		}
		opts = append(opts, "Runnables: []"+plugin+".Runnable{"+strings.Join(rs, ", ")+"}")
		r.addTodo(w.runnables[0].Pos(), appAdapterPath+".Runnable", noteRunnables)
	}
	for _, ret := range w.returns {
		if id, ok := ast.Unparen(ret.Results[0]).(*ast.Ident); ok && isNil(r.info, id) {
			replace(ret.Results[0], plugin+".RunOpts{}")
			continue
		}
		errText := "nil"
		if !slices.ContainsFunc(w.dropped, func(n ast.Node) bool { return n == ast.Node(ast.Unparen(ret.Results[1])) }) {
			errText = r.textOf(ret.Results[1])
		}
		replace(ret, "return "+plugin+".RunOpts{"+strings.Join(opts, ", ")+"}, "+errText)
	}
	replace(w.results.List[0].Type, plugin+".RunOpts")
	replace(w.newApp, b.String())
	for _, n := range append([]ast.Node{w.errCheck}, w.dropped...) {
		if _, isStmt := n.(ast.Stmt); isStmt {
			remove(n)
		}
	}
	if w.configStmt != nil {
		remove(w.configStmt)
	}
	for _, s := range w.runnables {
		remove(s)
	}
	// The edits of the other passes within what this replaces are in its text, or go.
	r.edits = slices.DeleteFunc(r.edits, func(e edit) bool {
		for _, n := range removed {
			if within(e, r.offset(n.Pos()), r.offset(n.End())) {
				return true
			}
		}
		return false
	})
	r.edits = append(r.edits, mine...)
	for _, n := range removed {
		r.skip[n] = true
	}
	for _, n := range w.dropped {
		r.skip[n] = true
	}
	r.skip[w.config] = true
	r.wiredNotes(w)
	r.uses++
}

// wiredNotes records the rewritten factory and writes its TODO(v3) notes.
func (r *fileRewriter) wiredNotes(w *appWiring) {
	if w.fn != nil {
		r.wired[w.fn] = w
	}
	r.addTodo(w.newApp.Pos(), "simple.NewApp", noteWiring)
	if w.watchers {
		r.addTodo(w.newApp.Pos(), "Watcher", noteWatchers)
	}
	if w.converters {
		r.addTodo(w.newApp.Pos(), "Converters", noteConverters)
	}
}

// targetName returns a runnable target name for the value e: its variable or field name, in
// lowercase letters and digits, at most 15 long.
func targetName(e ast.Expr) string {
	name := ""
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		name = e.Name
	case *ast.SelectorExpr:
		name = e.Sel.Name
	case *ast.UnaryExpr:
		return targetName(e.X)
	}
	var b strings.Builder
	for _, c := range strings.ToLower(name) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
		}
	}
	t := strings.TrimLeft(b.String(), "0123456789")
	if len(t) > 15 {
		t = t[:15]
	}
	if t == "" {
		return "runner"
	}
	return t
}

// manifestData returns the name the file imports the generated manifestdata package under,
// in the generated packages under prefix, or "".
func (r *fileRewriter) manifestData(prefix string) string {
	if prefix == "" {
		return ""
	}
	for p, is := range r.imports {
		if is.spec != nil && is.name != "_" && is.name != "." && (is.spec.Name == nil || is.spec.Name.Name != "_") &&
			strings.HasPrefix(p, prefix+"/") && strings.HasSuffix(p, "/manifestdata") {
			return is.name
		}
	}
	return ""
}

// leadingComment returns the start of the comment on the lines right above the statement n,
// or n's start.
func (r *fileRewriter) leadingComment(n ast.Node) token.Pos {
	line := r.fset.Position(n.Pos()).Line
	for _, c := range r.file.Comments {
		if r.fset.Position(c.End()).Line == line-1 && c.End() < n.Pos() {
			// The comment must start its line.
			start := r.fset.Position(c.Pos())
			if strings.TrimSpace(string(r.data[r.offset(c.Pos())-start.Column+1:r.offset(c.Pos())])) == "" {
				return c.Pos()
			}
		}
	}
	return n.Pos()
}

// dropKindAssertions deletes the declarations var _ simple.KindValidator = … and
// var _ simple.KindMutator = …: a validator or mutator whose request is now
// appadapter.AdmissionRequest no longer implements them, and appadapter.KindAdmission
// checks the methods' signatures where they are set.
func (r *fileRewriter) dropKindAssertions() {
	for _, d := range r.file.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR || len(gd.Specs) != 1 || gd.Lparen.IsValid() {
			continue
		}
		vs := gd.Specs[0].(*ast.ValueSpec)
		if len(vs.Names) != 1 || vs.Names[0].Name != "_" || vs.Type == nil {
			continue
		}
		sel, ok := vs.Type.(*ast.SelectorExpr)
		if !ok || !r.isSimple(sel) || (sel.Sel.Name != "KindValidator" && sel.Sel.Name != "KindMutator") {
			continue
		}
		start := gd.Pos()
		if gd.Doc != nil {
			start = gd.Doc.Pos()
		}
		r.edits = append(r.edits, edit{r.offset(start), r.offset(gd.End()), ""})
		r.skip[gd] = true
		r.uses++
	}
}

// wholeLines widens the source between start and end to the lines it is on, with the
// newline after it, if nothing else is on them.
func (r *fileRewriter) wholeLines(start, end int) (int, int) {
	s := start
	for s > 0 && (r.data[s-1] == ' ' || r.data[s-1] == '\t') {
		s--
	}
	e := end
	for e < len(r.data) && (r.data[e] == ' ' || r.data[e] == '\t') {
		e++
	}
	if (s == 0 || r.data[s-1] == '\n') && (e == len(r.data) || r.data[e] == '\n') {
		if e < len(r.data) {
			e++
		}
		return s, e
	}
	return start, end
}

// within reports whether e changes the source between start and end. An insertion at end
// is after it.
func within(e edit, start, end int) bool {
	return e.start >= start && e.end <= end && e.start < end
}
