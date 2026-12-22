package migrate

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// The plugin SDK v0 names that the v0 wiring rewrites look for.
const (
	v0AppManage        = v0Path + "/backend/app.Manage"
	v0DatasourceManage = v0Path + "/backend/datasource.Manage"
	v0Instance         = v0Path + "/backend/instancemgmt.Instance"
	v0AppSettings      = v0Path + "/backend.AppInstanceSettings"
	v0DSSettings       = v0Path + "/backend.DataSourceInstanceSettings"
	v0SetupEnvironment = v0Path + "/backend.SetupPluginEnvironment"
	v0HTTPAdapterNew   = v0Path + "/backend/resource/httpadapter.New"
	v0Logger           = v0Path + "/backend/log.Logger"
	schemaPath         = "k8s.io/apimachinery/pkg/runtime/schema"
)

// Notes for what the v0 wiring rewrites leave to change by hand.
const (
	noteV0Handlers = "The returned `plugin.Instance` takes v3 handlers: until the handlers move from plugin SDK v0's types to " +
		"routes (`routes.NewHandler`), `pluginproto.HealthServiceServer` and `pluginproto.DataServiceServer`, the instance does not build."
	noteV0Settings = "The settings are now the settings object, `*pluginproto.ResourceObject`: read what v0 called `JSONData` with " +
		"`backend.SettingsJSONData`, the decrypted secure values with `GetDecryptedSecureValues()`, and HTTP options with `httpsettings.Options`. Change the code it is passed to."
	noteV0Return = "Return a `plugin.Instance` with the handlers, and its cleanup as `Close`."
	noteV0Route  = "`routes.NewHandler` returns a `pluginproto.RouteServiceServer`: serve it as the instance's `CallRoute`, " +
		"or as `RunOpts.Handlers.CallRoute`, not as a v0 `CallResourceHandler`."
	noteV0Logger = "v3's `logging.Logger` has `With(args ...any) Logger` and `WithContext(context.Context) Logger` in place of v0's " +
		"`FromContext`: a type that implements the logger needs both."
	noteV0Config = "Declare the plugin's settings kind in CUE and generate plugin.api.json, then set Manifest to the generated " +
		"`manifestdata.PluginManifest()`."
)

// rewriteV0Manage rewrites plugin SDK v0's app.Manage(id, factory, app.ManageOpts{}) and
// datasource.Manage to v3's plugin.Run(configure), and adds configure, which registers the
// factory for the plugin's settings with RunOpts.ManageInstances. The factory is a package-level
// function, or a function literal in a variable that only the call uses and that uses no other
// local variables: the literal moves to configure. A call with options, or with another factory,
// is left to the marks. It also deletes the calls of backend.SetupPluginEnvironment, which
// plugin.Run does the work of.
func (r *fileRewriter) rewriteV0Manage() {
	r.dropV0SetupEnvironment()
	ast.Inspect(r.file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 3 {
			return true
		}
		app := r.calls(call, v0AppManage)
		if !app && !r.calls(call, v0DatasourceManage) {
			return true
		}
		if opts, ok := ast.Unparen(call.Args[2]).(*ast.CompositeLit); !ok || len(opts.Elts) > 0 {
			return true
		}
		fileScope := r.info.Scopes[r.file]
		if fileScope == nil {
			return true
		}
		factory, notes := "", []string(nil)
		if r.packageFunc(call.Args[1]) {
			factory = r.textOf(call.Args[1])
		} else if lit, decl, ok := r.localFactory(call); ok {
			factory = r.textOf(lit)
			r.deleteStmt(decl)
			r.skip[lit] = true
			for _, t := range r.litTodos[lit] {
				notes = append(notes, todoMarker+strings.Join(t.names, ", ")+": "+t.note)
			}
			delete(r.litTodos, lit)
		} else {
			return true
		}
		plugin := r.ensureImport(v3Path + "/plugin")
		schema := r.ensureImport(schemaPath)
		name := r.freeName(fileScope.Parent(), token.NoPos, "configure")
		r.declared[name] = true

		id := r.textOf(call.Args[0])
		literal, isLiteral := "", false
		if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
			literal, _ = strconv.Unquote(lit.Value)
			isLiteral = true
		}
		// plugin.json has the plugin's ID: Grafana registers its settings under it.
		if tv, ok := r.info.Types[call.Args[0]]; ok && tv.Value != nil && tv.Value.Kind() == constant.String && r.sh.pluginID != "" {
			if got := constant.StringVal(tv.Value); got != r.sh.pluginID {
				notes = append(notes, todoMarker+"Manage named the plugin "+strconv.Quote(got)+
					": its settings are registered under the ID in plugin.json. Use that ID where the code uses the other.")
				id, literal, isLiteral = strconv.Quote(r.sh.pluginID), r.sh.pluginID, true
			}
		}
		group, resource := id, "app"
		if !app {
			resource = "datasources"
			if isLiteral {
				group = strconv.Quote(literal + ".datasource.grafana.app")
			} else {
				group = id + ` + ".datasource.grafana.app"`
			}
		}

		start, end := r.offset(call.Pos()), r.offset(call.End())
		r.dropEditsWithin(start, end)
		r.edits = append(r.edits, edit{start, end, plugin + ".Run(" + name + ")"})
		var b strings.Builder
		if r.packageFunc(call.Args[1]) {
			b.WriteString("\n// " + name + " registers the instances that " + factory + " makes for the plugin's settings.\n")
		} else {
			b.WriteString("\n// " + name + " registers the plugin's instances for its settings.\n")
		}
		b.WriteString("func " + name + "(" + plugin + ".StandardConfig) (" + plugin + ".RunOpts, error) {\n")
		b.WriteString("\topts := " + plugin + ".RunOpts{\n")
		if r.groups != nil && r.groups.manifest != "" {
			// generate writes it from the plugin.cue that declares the settings kind.
			b.WriteString("\t\tManifest: " + r.ensureImport(r.groups.manifest) + ".PluginManifest(),\n\t}\n")
		} else {
			manifest := r.ensureImport(v3Path + "/manifest")
			b.WriteString("\t\t" + todoMarker + "Manifest: " + noteV0Config + "\n")
			b.WriteString("\t\tManifest: " + manifest + ".PluginManifest{ID: " + id + ", Server: true},\n\t}\n")
			r.marked++
		}
		for _, note := range notes {
			b.WriteString("\t" + note + "\n")
			r.marked++
		}
		b.WriteString("\terr := opts.ManageInstances(" + schema + ".GroupResource{Group: " + group + ", Resource: " + strconv.Quote(resource) + "}, " + factory + ")\n")
		b.WriteString("\treturn opts, err\n}\n")
		at := len(r.data)
		r.edits = append(r.edits, edit{at, at, b.String()})
		r.skip[call] = true
		r.uses++
		return false
	})
}

// localFactory returns the function literal of a Manage call's factory, when a variable that
// the call alone uses holds it, and the statement that declares the variable. It reports false if
// the literal uses other local variables of its function, which configure would not have.
func (r *fileRewriter) localFactory(call *ast.CallExpr) (*ast.FuncLit, *ast.AssignStmt, bool) {
	id, ok := ast.Unparen(call.Args[1]).(*ast.Ident)
	if !ok {
		return nil, nil, false
	}
	v, ok := r.info.Uses[id].(*types.Var)
	if !ok || r.useCount(v) != 1 {
		return nil, nil, false
	}
	var body *ast.BlockStmt
	for _, d := range r.file.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil && fd.Body.Pos() <= call.Pos() && call.End() <= fd.Body.End() {
			body = fd.Body
		}
	}
	if body == nil {
		return nil, nil, false
	}
	decl := r.declaringStmt(body, v)
	if decl == nil {
		return nil, nil, false
	}
	lit, ok := decl.Rhs[0].(*ast.FuncLit)
	if !ok {
		return nil, nil, false
	}
	for local := range r.localsIn(lit, body) {
		if local.Pos() < lit.Pos() || local.Pos() >= lit.End() {
			return nil, nil, false
		}
	}
	return lit, decl, true
}

// dropV0SetupEnvironment deletes the statements that call backend.SetupPluginEnvironment.
func (r *fileRewriter) dropV0SetupEnvironment() {
	ast.Inspect(r.file, func(n ast.Node) bool {
		stmt, ok := n.(*ast.ExprStmt)
		if !ok {
			return true
		}
		if call, ok := stmt.X.(*ast.CallExpr); ok && r.calls(call, v0SetupEnvironment) {
			r.deleteStmt(stmt)
			r.skip[call] = true
			r.uses++
		}
		return true
	})
}

// deleteStmt deletes a statement on lines of its own with the comment lines just above it, and
// the blank line after it when it was the first statement of its block.
func (r *fileRewriter) deleteStmt(stmt ast.Stmt) {
	start, end := r.wholeLines(r.offset(stmt.Pos()), r.offset(stmt.End()))
	for start > 0 {
		prev := strings.LastIndexByte(string(r.data[:start-1]), '\n') + 1
		if !strings.HasPrefix(strings.TrimLeft(string(r.data[prev:start]), " \t"), "//") {
			break
		}
		start = prev
	}
	before := strings.TrimRight(string(r.data[:start]), " \t\n")
	if strings.HasSuffix(before, "{") && end < len(r.data) && r.data[end] == '\n' {
		end++
	}
	r.dropEditsWithin(start, end)
	r.edits = append(r.edits, edit{start, end, ""})
}

// packageFunc reports whether e names a package-level function, such as plugin.NewApp, which
// another function can refer to.
func (r *fileRewriter) packageFunc(e ast.Expr) bool {
	var id *ast.Ident
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		if _, ok := ast.Unparen(x.X).(*ast.Ident); !ok {
			return false
		}
		id = x.Sel
	default:
		return false
	}
	fn, ok := r.info.Uses[id].(*types.Func)
	return ok && fn.Signature().Recv() == nil && fn.Parent() == fn.Pkg().Scope()
}

// dropEditsWithin removes the edits of other passes inside [start, end), which an edit of the
// whole range replaces.
func (r *fileRewriter) dropEditsWithin(start, end int) {
	kept := r.edits[:0]
	for _, e := range r.edits {
		if !within(e, start, end) {
			kept = append(kept, e)
		}
	}
	r.edits = kept
}

// markV0Changes marks what the v0 rules move but v3 types differently: the handlers that
// httpadapter.New, now routes.NewHandler, returns, and the plugin's own implementations of v0's
// log.Logger.
func (r *fileRewriter) markV0Changes() {
	ast.Inspect(r.file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if r.calls(x, v0HTTPAdapterNew) && !r.setsRouteField(x) {
				r.addTodo(x.Pos(), "routes.NewHandler", noteV0Route)
			}
		case *ast.FuncDecl:
			res := x.Type.Results
			if x.Recv != nil && x.Name.Name == "FromContext" && res != nil && len(res.List) == 1 && r.isNamed(res.List[0].Type, v0Logger) {
				r.addTodo(x.Pos(), "logging.Logger", noteV0Logger)
			}
		}
		return true
	})
}

// rewriteV0Factories rewrites the functions that return plugin SDK v0's
// (instancemgmt.Instance, error), such as an app.InstanceFactoryFunc, to return v3's
// (plugin.Instance, error): settings parameters become the settings object, and each return
// builds a plugin.Instance from the handlers its value has.
func (r *fileRewriter) rewriteV0Factories() {
	r.litTodos = make(map[*ast.FuncLit][]todo)
	ast.Inspect(r.file, func(n ast.Node) bool {
		switch f := n.(type) {
		case *ast.FuncDecl:
			switch {
			case f.Body == nil:
			case r.v0Factory(f.Type):
				r.rewriteV0Factory(f.Type, f.Body)
			default:
				// A function that takes the settings, such as one that parses them, takes the
				// settings object, as the factories that pass it on do.
				r.rewriteV0SettingsUses(f.Body, r.rewriteSettingsParams(f.Type))
			}
		case *ast.FuncLit:
			if r.v0Factory(f.Type) {
				// Hold the literal's notes: rewriteV0Manage can move it to configure.
				at := r.declStart(f.Pos())
				before := slices.Clone(r.todos[at])
				r.rewriteV0Factory(f.Type, f.Body)
				r.litTodos[f] = slices.DeleteFunc(slices.Clone(r.todos[at]), func(t todo) bool {
					return slices.ContainsFunc(before, func(b todo) bool { return b.note == t.note })
				})
				r.todos[at] = before
				if len(before) == 0 {
					delete(r.todos, at)
				}
			}
		}
		return true
	})
}

// restoreLitTodos writes the notes of the factory literals that stayed in place.
func (r *fileRewriter) restoreLitTodos() {
	for lit, todos := range r.litTodos {
		for _, t := range todos {
			for _, name := range t.names {
				r.addTodo(lit.Pos(), name, t.note)
			}
		}
	}
	r.litTodos = nil
}

// v0Factory reports whether a function returns (instancemgmt.Instance, error).
func (r *fileRewriter) v0Factory(ft *ast.FuncType) bool {
	if ft.Results == nil || len(ft.Results.List) != 2 || len(ft.Results.List[0].Names) > 1 {
		return false
	}
	return r.isNamed(ft.Results.List[0].Type, v0Instance) &&
		types.Identical(r.info.TypeOf(ft.Results.List[1].Type), types.Universe.Lookup("error").Type())
}

func (r *fileRewriter) rewriteV0Factory(ft *ast.FuncType, body *ast.BlockStmt) {
	plugin := r.ensureImport(v3Path + "/plugin")
	inst := ft.Results.List[0].Type
	r.edits = append(r.edits, edit{r.offset(inst.Pos()), r.offset(inst.End()), plugin + ".Instance"})
	r.uses++

	r.rewriteV0SettingsUses(body, r.rewriteSettingsParams(ft))

	scope := r.funcScope(body)
	wired := false
	inspectBody(body, func(ret *ast.ReturnStmt) {
		switch len(ret.Results) {
		case 1:
			// return f(…), with f a factory of the module, which is rewritten as well.
			if call, ok := ret.Results[0].(*ast.CallExpr); ok && r.factoryCall(call) {
				return
			}
			v3, ok := r.wireV0CallReturn(ret, plugin, scope)
			if !ok {
				r.addTodo(ret.Pos(), "instancemgmt.Instance", noteV0Return)
				return
			}
			wired = wired || !v3
		case 2:
			if id, ok := ret.Results[0].(*ast.Ident); ok && id.Name == "nil" {
				r.edits = append(r.edits, edit{r.offset(id.Pos()), r.offset(id.End()), plugin + ".Instance{}"})
				return
			}
			if call, ok := ret.Results[0].(*ast.CallExpr); ok && r.factoryCall(call) {
				return
			}
			v3, ok := r.wireV0Return(ret, plugin, scope)
			if !ok {
				r.addTodo(ret.Pos(), "instancemgmt.Instance", noteV0Return)
				return
			}
			wired = wired || !v3
		}
	})
	// A return that another pass added, such as after building a registry, returns the instance too.
	for i, e := range r.errReturns {
		if e.pos > body.Lbrace && e.pos < body.Rbrace && r.innermostBody(e.pos) == body {
			r.returnWith(&r.errReturns[i], []string{plugin + ".Instance{}"})
		}
	}
	if wired {
		r.addTodo(ft.Pos(), "plugin.Instance", noteV0Handlers)
	}
}

// factoryCall reports whether call calls a v0 factory that the rewrite makes a v3 one: a factory
// function of the module, or a variable of a v0 factory type.
func (r *fileRewriter) factoryCall(call *ast.CallExpr) bool {
	return r.moduleFactory(call) || r.v0FactoryCall(call)
}

// innermostBody returns the body of the innermost function of the file around pos.
func (r *fileRewriter) innermostBody(pos token.Pos) *ast.BlockStmt {
	var body *ast.BlockStmt
	ast.Inspect(r.file, func(n ast.Node) bool {
		var b *ast.BlockStmt
		switch f := n.(type) {
		case *ast.FuncDecl:
			b = f.Body
		case *ast.FuncLit:
			b = f.Body
		}
		if b != nil && pos > b.Lbrace && pos < b.Rbrace {
			body = b
		}
		return n == nil || (pos >= n.Pos() && pos < n.End())
	})
	return body
}

// inspectBody calls f for each return statement of a function body, outside the function
// literals in it.
func inspectBody(body *ast.BlockStmt, f func(*ast.ReturnStmt)) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			f(x)
		}
		return true
	})
}

// moduleFactory reports whether call calls a function of the main module that returns
// (instancemgmt.Instance, error), which rewriteV0Factories rewrites too.
func (r *fileRewriter) moduleFactory(call *ast.CallExpr) bool {
	fn := r.callee(call)
	if fn == nil || !r.inModule(fn) {
		return false
	}
	res := fn.Signature().Results()
	if res.Len() != 2 {
		return false
	}
	n, ok := types.Unalias(res.At(0).Type()).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path()+"."+n.Obj().Name() == v0Instance
}

// inModule reports whether fn is declared in the main module, whose files the rewrite changes.
// Functions of other packages are matched by path and name: their objects can differ.
func (r *fileRewriter) inModule(fn *types.Func) bool {
	if _, ok := r.sh.funcs[fn]; ok {
		return true
	}
	for obj := range r.sh.funcs {
		if obj.Pkg() != nil && obj.Pkg().Path() == fn.Pkg().Path() && obj.Name() == fn.Name() {
			return true
		}
	}
	return false
}

// wireV0Return rewrites return x, nil to return a plugin.Instance with the handlers x has: its
// CallResource, CheckHealth and QueryData methods, and Dispose as Close. A value other than a
// variable or its address is held in a new variable first. It reports false if x's type has
// none of the methods, and whether each handler it sets is already v3's.
func (r *fileRewriter) wireV0Return(ret *ast.ReturnStmt, plugin string, scope *types.Scope) (v3, ok bool) {
	x := ret.Results[0]
	t := r.info.TypeOf(x)
	if t == nil || types.IsInterface(t) {
		return false, false
	}
	var value, recv, decl string
	switch v := ast.Unparen(x).(type) {
	case *ast.Ident:
		value, recv = v.Name, v.Name
	case *ast.UnaryExpr:
		if id, ok := v.X.(*ast.Ident); ok && v.Op == token.AND {
			value, recv = "&"+id.Name, id.Name
		}
	}
	if value == "" {
		if scope == nil {
			return false, false
		}
		name := r.freeName(scope.Innermost(ret.Pos()), ret.Pos(), "inst")
		r.declared[name] = true
		value, recv, decl = name, name, name+" := "+r.textOf(x)
	}
	text, v3, ok := r.instanceLiteral(t, plugin, value, recv)
	if !ok {
		return false, false
	}
	start, end := r.offset(x.Pos()), r.offset(x.End())
	if decl != "" {
		r.dropEditsWithin(start, end)
		// Declare the variable on the line before the return.
		at := r.offset(ret.Pos())
		r.edits = append(r.edits, edit{at, at, decl + "\n" + r.indentAt(at)})
	}
	r.edits = append(r.edits, edit{start, end, text})
	r.uses++
	return v3, true
}

// instanceLiteral returns a plugin.Instance literal with the handlers a value of type t has: its
// CallResource, CheckHealth and QueryData methods set to value, and Dispose, called on recv, as
// Close. It reports false if t has none of the methods, and whether each handler it sets is
// already v3's.
func (r *fileRewriter) instanceLiteral(t types.Type, plugin, value, recv string) (text string, v3, ok bool) {
	has := func(name string) bool {
		obj, _, _ := types.LookupFieldOrMethod(t, true, nil, name)
		_, ok := obj.(*types.Func)
		return ok
	}
	var fields []string
	v3 = true
	for _, h := range []struct {
		method, field string
		v3            func(types.Type) bool
	}{
		{"CallResource", "CallRoute", r.servesRoutes},
		{"QueryData", "QueryChunkedData", func(types.Type) bool { return false }},
		{"CheckHealth", "CheckHealth", r.servesHealth},
	} {
		if has(h.method) {
			fields = append(fields, h.field+": "+value)
			v3 = v3 && h.v3(t)
		}
	}
	if has("Dispose") {
		fields = append(fields, "Close: func() error {\n"+recv+".Dispose()\nreturn nil\n}")
	}
	if len(fields) == 0 {
		return "", false, false
	}
	return plugin + ".Instance{\n" + strings.Join(fields, ",\n") + ",\n}", v3, true
}

// wireV0CallReturn rewrites return f(…), where f returns (T, error) and T has the v0 handler
// methods, to keep f's result and its error in new variables, return the error, and then return a
// plugin.Instance with T's handlers. The call stays in place, with the edits made in it. It
// reports false if the call returns something else, and whether each handler it sets is already
// v3's.
func (r *fileRewriter) wireV0CallReturn(ret *ast.ReturnStmt, plugin string, scope *types.Scope) (v3, ok bool) {
	call, ok := ast.Unparen(ret.Results[0]).(*ast.CallExpr)
	if !ok || scope == nil {
		return false, false
	}
	res, ok := r.info.TypeOf(call).(*types.Tuple)
	if !ok || res.Len() != 2 || types.IsInterface(res.At(0).Type()) || !isErrorType(res.At(1).Type()) {
		return false, false
	}
	inner := scope.Innermost(ret.Pos())
	name := r.blockName(inner, ret.Pos(), "inst", nil)
	// := reuses an err of the same block.
	errName := r.blockName(inner, ret.Pos(), "err", isErrorType)
	text, v3, ok := r.instanceLiteral(res.At(0).Type(), plugin, name, name)
	if !ok {
		return false, false
	}
	at := r.offset(ret.Pos())
	indent := r.indentAt(at)
	r.edits = append(r.edits,
		edit{at, r.offset(call.Pos()), name + ", " + errName + " := "},
		edit{r.offset(call.End()), r.offset(ret.End()), "\n" + indent + "if " + errName + " != nil {\n" + indent + "\treturn " + plugin + ".Instance{}, " + errName +
			"\n" + indent + "}\n" + indent + "return " + text + ", nil"})
	r.uses++
	return v3, true
}

// blockName returns a name for a variable that a statement at pos declares in block: base, unless
// the block or an import of the file has it, or a name freeName finds. The variable may shadow one
// of an outer block: its scope starts after the statement, which can still use the outer one. If
// reuse is set, a variable of the block whose type it accepts is reused.
func (r *fileRewriter) blockName(block *types.Scope, pos token.Pos, base string, reuse func(types.Type) bool) string {
	imported := false
	for _, is := range r.imports {
		imported = imported || is.name == base
	}
	if obj := block.Lookup(base); !imported && (obj == nil || (reuse != nil && reuse(obj.Type()))) {
		return base
	}
	name := r.freeName(block, pos, base)
	r.declared[name] = true
	return name
}

// isErrorType reports whether t is the predeclared error type.
func isErrorType(t types.Type) bool {
	return types.Identical(t, types.Universe.Lookup("error").Type())
}

// indentAt returns the indentation of the line with offset at.
func (r *fileRewriter) indentAt(at int) string {
	start := at
	for start > 0 && r.data[start-1] != '\n' {
		start--
	}
	end := start
	for end < len(r.data) && (r.data[end] == '\t' || r.data[end] == ' ') {
		end++
	}
	return string(r.data[start:end])
}

// settingsMethods are the methods of v0 settings that httpsettings has a function for, which takes
// the settings object in place of the method's context.
var settingsMethods = map[string]string{
	"HTTPClientOptions":       "Options",
	"ProxyClient":             "ProxyClient",
	"ProxyOptionsFromContext": "ProxyOptions",
}

// rewriteSettingsParams rewrites the parameters of ft that are v0 settings, or pointers to them,
// to the settings object, and returns their variables.
func (r *fileRewriter) rewriteSettingsParams(ft *ast.FuncType) map[types.Object]bool {
	settings := make(map[types.Object]bool)
	if ft.Params == nil {
		return settings
	}
	for _, p := range ft.Params.List {
		if !v0SettingsType(r.info.TypeOf(p.Type)) {
			continue
		}
		proto := r.ensureImport(v3Path + "/genproto/v3/plugin")
		r.edits = append(r.edits, edit{r.offset(p.Type.Pos()), r.offset(p.Type.End()), "*" + proto + ".ResourceObject"})
		r.uses++
		for _, name := range p.Names {
			if obj := r.info.Defs[name]; obj != nil {
				settings[obj] = true
			}
		}
	}
	return settings
}

// v0SettingsType reports whether t is plugin SDK v0's app or data source settings, or a pointer to
// them.
func v0SettingsType(t types.Type) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return false
	}
	name := n.Obj().Pkg().Path() + "." + n.Obj().Name()
	return name == v0AppSettings || name == v0DSSettings
}

// rewriteV0SettingsUses rewrites the uses of a v0 settings parameter that the settings object has:
// reads of settings.JSONData, settings.DecryptedSecureJSONData, the HTTP and proxy options, and
// passing it to a function of the module that takes settings, which is rewritten too. It marks the
// function if the parameter has other uses than these and writes of settings.JSONData, which its
// rule marks.
func (r *fileRewriter) rewriteV0SettingsUses(body *ast.BlockStmt, settings map[types.Object]bool) {
	if len(settings) == 0 {
		return
	}
	handled := make(map[*ast.Ident]bool)
	// The settings fields the function writes or takes the address of, which stay marked.
	written := make(map[ast.Expr]bool)
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, l := range x.Lhs {
				written[ast.Unparen(l)] = true
			}
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				written[ast.Unparen(x.X)] = true
			}
		case *ast.IncDecStmt:
			written[ast.Unparen(x.X)] = true
		}
		return true
	})
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			r.rewriteSettingsCall(x, settings, handled)
		case *ast.SelectorExpr:
			id, ok := ast.Unparen(x.X).(*ast.Ident)
			if !ok || !settings[r.info.Uses[id]] {
				return true
			}
			switch x.Sel.Name {
			case "DecryptedSecureJSONData":
				r.edits = append(r.edits, edit{r.offset(x.Pos()), r.offset(x.End()), id.Name + ".GetDecryptedSecureValues()"})
				r.uses++
				handled[id] = true
			case "JSONData":
				// Its rule marks the writes.
				handled[id] = true
				if !written[x] {
					backend := r.ensureImport(v3Path + "/backend")
					r.edits = append(r.edits, edit{r.offset(x.Pos()), r.offset(x.End()), backend + ".SettingsJSONData(" + id.Name + ")"})
					r.uses++
				}
			}
		}
		return true
	})
	// Mark the first use left, so that the note names the same settings on every run.
	var first *ast.Ident
	for id, obj := range r.info.Uses {
		if settings[obj] && r.inFile(id) && id.Pos() >= body.Pos() && id.Pos() < body.End() && !handled[id] &&
			(first == nil || id.Pos() < first.Pos()) {
			first = id
		}
	}
	if first != nil {
		r.addTodo(first.Pos(), first.Name, noteV0Settings)
	}
}

// rewriteSettingsCall rewrites a call of a v0 settings method that httpsettings has, and the
// settings arguments of a call that passes them on, and records the settings it handles.
func (r *fileRewriter) rewriteSettingsCall(call *ast.CallExpr, settings map[types.Object]bool, handled map[*ast.Ident]bool) {
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		id, ok := ast.Unparen(sel.X).(*ast.Ident)
		if to, known := settingsMethods[sel.Sel.Name]; ok && known && settings[r.info.Uses[id]] && len(call.Args) == 1 && pureArg(call.Args[0]) {
			pkg := r.ensureImport(v3Path + "/backend/httpsettings")
			r.dropEditsWithin(r.offset(call.Pos()), r.offset(call.End()))
			r.edits = append(r.edits, edit{r.offset(call.Pos()), r.offset(call.End()), pkg + "." + to + "(" + id.Name + ")"})
			r.uses++
			handled[id] = true
			return
		}
	}
	sig, ok := types.Unalias(r.info.TypeOf(call.Fun)).(*types.Signature)
	if !ok || !r.passesSettings(call) {
		return
	}
	for i, a := range call.Args {
		if i >= sig.Params().Len() || !v0SettingsType(sig.Params().At(i).Type()) {
			continue
		}
		// The settings object is a pointer: a call that takes the settings' address, or the
		// settings a pointer points to, passes it as it is.
		var op token.Pos
		switch x := ast.Unparen(a).(type) {
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				op, a = x.OpPos, x.X
			}
		case *ast.StarExpr:
			op, a = x.Star, x.X
		}
		id, ok := ast.Unparen(a).(*ast.Ident)
		if !ok || !settings[r.info.Uses[id]] {
			continue
		}
		if op.IsValid() {
			r.edits = append(r.edits, edit{r.offset(op), r.offset(op) + 1, ""})
		}
		handled[id] = true
	}
}

// passesSettings reports whether call calls a function whose settings parameters the rewrite
// changes too: a v0 factory, or a function or method of the module.
func (r *fileRewriter) passesSettings(call *ast.CallExpr) bool {
	if r.v0FactoryCall(call) {
		return true
	}
	var id *ast.Ident
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return false
	}
	fn, ok := r.info.Uses[id].(*types.Func)
	return ok && fn.Pkg() != nil && r.inModule(fn)
}

// pureArg reports whether dropping e drops nothing but a value: a variable or a constant, or a
// call of package context, such as context.Background().
func pureArg(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident, *ast.BasicLit:
		return true
	case *ast.CallExpr:
		sel, ok := x.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		return ok && pkg.Name == "context" && len(x.Args) == 0
	}
	return false
}
