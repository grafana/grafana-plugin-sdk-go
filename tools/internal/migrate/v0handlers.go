package migrate

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

const (
	v0Backend             = v0Path + "/backend"
	v0CallResourceHandler = v0Backend + ".CallResourceHandler"
	v0CheckHealthHandler  = v0Backend + ".CheckHealthHandler"
	v0CheckHealthRequest  = v0Backend + ".CheckHealthRequest"
	v0CheckHealthResult   = v0Backend + ".CheckHealthResult"
)

// v0HealthStatus maps v0's health statuses to v3's.
var v0HealthStatus = map[string]string{
	"HealthStatusUnknown": "CheckHealthResponse_HEALTH_STATUS_UNSPECIFIED",
	"HealthStatusOk":      "CheckHealthResponse_HEALTH_STATUS_OK",
	"HealthStatusError":   "CheckHealthResponse_HEALTH_STATUS_ERROR",
}

// rewriteV0Handlers rewrites the v0 handler code around the instance factories that
// rewriteV0Factories rewrites, where the v3 form is mechanical:
//
//   - A v0 factory type, such as app.InstanceFactoryFunc or the function type it names, becomes
//     plugin.InstanceFactoryFunc where a parameter, result, field or variable has it.
//   - A backend.CallResourceHandler field that is only set to httpadapter.New(…), which becomes
//     routes.NewHandler(…), becomes a pluginproto.RouteServiceServer. Embedded, it gives its type
//     CallRoute.
//   - A CheckHealth method that does not read its request, and returns only literals of
//     backend.CheckHealthResult, takes and returns v3's health types.
//   - The assertions var _ backend.CallResourceHandler = … and var _ backend.CheckHealthHandler = …
//     name the v3 interface, for a type whose handler moved.
func (r *fileRewriter) rewriteV0Handlers() {
	if !r.importsV0() {
		return
	}
	proto := func() string { return r.ensureImport(v3Path + "/genproto/v3/plugin") }
	replace := func(n ast.Node, text string) {
		start, end := r.offset(n.Pos()), r.offset(n.End())
		r.dropEditsWithin(start, end)
		r.edits = append(r.edits, edit{start, end, text})
		r.skip[n] = true
		r.uses++
	}
	fields := r.routeFields()
	ast.Inspect(r.file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Field:
			if r.isV0FactoryType(x.Type) {
				replace(x.Type, r.ensureImport(v3Path+"/plugin")+".InstanceFactoryFunc")
			}
			if len(x.Names) == 0 && fields[r.embeddedField(x)] {
				replace(x.Type, proto()+".RouteServiceServer")
			} else if len(x.Names) > 0 && fields[r.info.Defs[x.Names[0]]] {
				replace(x.Type, proto()+".RouteServiceServer")
			}
		case *ast.ValueSpec:
			if x.Type == nil {
				return true
			}
			if r.isV0FactoryType(x.Type) {
				replace(x.Type, r.ensureImport(v3Path+"/plugin")+".InstanceFactoryFunc")
			} else if iface := r.movedAssertion(x, fields); iface != "" {
				replace(x.Type, proto()+"."+iface)
			}
		case *ast.FuncDecl:
			if r.v0HealthMethod(x, r.info) {
				r.rewriteV0Health(x, proto())
			}
		}
		return true
	})
	// The uses of an embedded field take its new name.
	for id, obj := range r.info.Uses {
		if v, ok := obj.(*types.Var); ok && v.Embedded() && fields[v] && r.inFile(id) {
			replace(id, "RouteServiceServer")
		}
	}
}

// importsV0 reports whether the file imports a package of plugin SDK v0.
func (r *fileRewriter) importsV0() bool {
	for p := range r.imports {
		if isV0(p) {
			return true
		}
	}
	return false
}

// isV0FactoryType reports whether the type expression t is a v0 instance factory's type.
func (r *fileRewriter) isV0FactoryType(t ast.Expr) bool {
	typ := r.info.TypeOf(t)
	return typ != nil && v0FactoryType(typ)
}

// v0FactoryType reports whether t is the type of a v0 instance factory,
// func(context.Context, backend.AppInstanceSettings) (instancemgmt.Instance, error), or the
// same with backend.DataSourceInstanceSettings, or a named type with it.
func v0FactoryType(t types.Type) bool {
	sig, ok := t.Underlying().(*types.Signature)
	if !ok || sig.Recv() != nil || sig.Variadic() || sig.Params().Len() != 2 || sig.Results().Len() != 2 {
		return false
	}
	settings := qualifiedName(sig.Params().At(1).Type())
	return qualifiedName(sig.Params().At(0).Type()) == "context.Context" &&
		(settings == v0AppSettings || settings == v0DSSettings) &&
		qualifiedName(sig.Results().At(0).Type()) == v0Instance &&
		types.Identical(sig.Results().At(1).Type(), types.Universe.Lookup("error").Type())
}

// qualifiedName returns the package path and name of a named type, or "".
func qualifiedName(t types.Type) string {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return ""
	}
	return n.Obj().Pkg().Path() + "." + n.Obj().Name()
}

// v0FactoryCall reports whether call calls a variable of the package whose type is a v0 factory
// type, which rewriteV0Handlers rewrites to plugin.InstanceFactoryFunc.
func (r *fileRewriter) v0FactoryCall(call *ast.CallExpr) bool {
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	v, ok := r.info.Uses[id].(*types.Var)
	return ok && v.Pkg() != nil && v.Pkg().Path() == r.pkgPath && v0FactoryType(v.Type())
}

// embeddedField returns the variable of an embedded struct field.
func (r *fileRewriter) embeddedField(f *ast.Field) types.Object {
	t := f.Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if sel, ok := t.(*ast.SelectorExpr); ok {
		t = sel.Sel
	}
	id, ok := t.(*ast.Ident)
	if !ok {
		return nil
	}
	return r.info.Defs[id]
}

// routeFields returns the fields of the package of type backend.CallResourceHandler that are
// only set, to httpadapter.New(…). They become pluginproto.RouteServiceServer, which
// routes.NewHandler returns. A field whose CallResource is called, such as by a method that
// delegates to it, or that is read, stays.
func (r *fileRewriter) routeFields() map[types.Object]bool {
	if r.fieldsOfRoutes != nil {
		return r.fieldsOfRoutes
	}
	r.fieldsOfRoutes = make(map[types.Object]bool)
	r.routeCalls = make(map[*ast.CallExpr]bool)
	uses := make(map[types.Object]int)
	for _, obj := range r.info.Defs {
		if v, ok := obj.(*types.Var); ok && v.IsField() && qualifiedName(v.Type()) == v0CallResourceHandler {
			uses[v] = 0
		}
	}
	if len(uses) == 0 {
		return r.fieldsOfRoutes
	}
	for id, obj := range r.info.Uses {
		if _, ok := uses[obj]; ok && id != nil {
			uses[obj]++
		}
	}
	sets, calls := r.routeFieldSets(uses)
	promoted := r.promotedCallResource()
	for v, n := range uses {
		if n > 0 && sets[v] == n && !promoted[v] {
			r.fieldsOfRoutes[v] = true
			for _, c := range calls[v] {
				r.routeCalls[c] = true
			}
		}
	}
	return r.fieldsOfRoutes
}

// routeFieldSets counts, for each field in uses, the places in the package that set it to
// httpadapter.New(…), and returns the calls.
func (r *fileRewriter) routeFieldSets(uses map[types.Object]int) (map[types.Object]int, map[types.Object][]*ast.CallExpr) {
	sets := make(map[types.Object]int)
	calls := make(map[types.Object][]*ast.CallExpr)
	set := func(key ast.Expr, value ast.Expr) {
		var id *ast.Ident
		switch k := key.(type) {
		case *ast.SelectorExpr:
			id = k.Sel
		case *ast.Ident:
			id = k
		}
		if id == nil {
			return
		}
		obj := r.info.Uses[id]
		if _, ok := uses[obj]; !ok {
			return
		}
		if call, ok := ast.Unparen(value).(*ast.CallExpr); ok && r.calls(call, v0HTTPAdapterNew) {
			sets[obj]++
			calls[obj] = append(calls[obj], call)
		}
	}
	for _, f := range r.syntax {
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				if len(x.Lhs) == len(x.Rhs) {
					for i := range x.Lhs {
						set(x.Lhs[i], x.Rhs[i])
					}
				}
			case *ast.KeyValueExpr:
				set(x.Key, x.Value)
			}
			return true
		})
	}
	return sets, calls
}

// promotedCallResource returns the embedded fields whose CallResource the package calls.
func (r *fileRewriter) promotedCallResource() map[types.Object]bool {
	promoted := make(map[types.Object]bool)
	for _, s := range r.info.Selections {
		if s.Kind() != types.MethodVal || s.Obj().Name() != "CallResource" || len(s.Index()) < 2 {
			continue
		}
		if f := fieldAt(s.Recv(), s.Index()[0]); f != nil {
			promoted[f] = true
		}
	}
	return promoted
}

// setsRouteField reports whether call, httpadapter.New(…), sets a field that routeFields makes
// a pluginproto.RouteServiceServer.
func (r *fileRewriter) setsRouteField(call *ast.CallExpr) bool {
	r.routeFields()
	return r.routeCalls[call]
}

// fieldAt returns the field with index i of the struct t, or of the struct it points to.
func fieldAt(t types.Type, i int) types.Object {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	s, ok := t.Underlying().(*types.Struct)
	if !ok || i >= s.NumFields() {
		return nil
	}
	return s.Field(i)
}

// servesRoutes reports whether t's CallResource is promoted from an embedded field that
// rewriteV0Handlers makes a pluginproto.RouteServiceServer: t then has CallRoute.
func (r *fileRewriter) servesRoutes(t types.Type) bool {
	_, index, _ := types.LookupFieldOrMethod(t, true, nil, "CallResource")
	if len(index) < 2 {
		return false
	}
	return r.routeFields()[fieldAt(t, index[0])]
}

// servesHealth reports whether t's CheckHealth is a method that rewriteV0Handlers rewrites to
// v3's health types.
func (r *fileRewriter) servesHealth(t types.Type) bool {
	obj, _, _ := types.LookupFieldOrMethod(t, true, nil, "CheckHealth")
	fn, ok := obj.(*types.Func)
	if !ok {
		return false
	}
	src, ok := r.funcSource(fn)
	return ok && r.v0HealthMethod(src.decl, src.info)
}

// funcSource returns the declaration of a function or method of the module.
func (r *fileRewriter) funcSource(fn *types.Func) (funcSource, bool) {
	if src, ok := r.sh.funcs[fn]; ok {
		return src, true
	}
	key := funcName(fn)
	for obj, src := range r.sh.funcs {
		if f, ok := obj.(*types.Func); ok && f.Pkg() != nil && fn.Pkg() != nil && f.Pkg().Path() == fn.Pkg().Path() && funcName(f) == key {
			return src, true
		}
	}
	return funcSource{}, false
}

// movedAssertion returns the v3 interface for var _ backend.CallResourceHandler = x or
// var _ backend.CheckHealthHandler = x, when the handler of x's type moves to it, or "".
func (r *fileRewriter) movedAssertion(vs *ast.ValueSpec, fields map[types.Object]bool) string {
	if len(vs.Names) != 1 || vs.Names[0].Name != "_" || len(vs.Values) != 1 {
		return ""
	}
	t := r.info.TypeOf(vs.Values[0])
	if t == nil {
		return ""
	}
	switch qualifiedName(r.info.TypeOf(vs.Type)) {
	case v0CallResourceHandler:
		if len(fields) > 0 && r.servesRoutes(t) {
			return "RouteServiceServer"
		}
	case v0CheckHealthHandler:
		if r.servesHealth(t) {
			return "HealthServiceServer"
		}
	}
	return ""
}

// v0HealthMethod reports whether decl is a CheckHealth method with v0's signature that does not
// read its request, and whose returns are nil or a backend.CheckHealthResult literal with
// Status, Message and JSONDetails, and an error: the v3 form is mechanical.
func (r *fileRewriter) v0HealthMethod(decl *ast.FuncDecl, info *types.Info) bool {
	if decl.Recv == nil || decl.Name.Name != "CheckHealth" || decl.Body == nil {
		return false
	}
	ft := decl.Type
	if len(ft.Params.List) != 2 || ft.Results == nil || len(ft.Results.List) != 2 {
		return false
	}
	named := func(e ast.Expr, name string) bool {
		st, ok := e.(*ast.StarExpr)
		return ok && qualifiedName(info.TypeOf(st.X)) == name
	}
	req := ft.Params.List[1]
	if !named(req.Type, v0CheckHealthRequest) || !named(ft.Results.List[0].Type, v0CheckHealthResult) || len(req.Names) > 1 {
		return false
	}
	if len(req.Names) == 1 && req.Names[0].Name != "_" && usesObj(info, info.Defs[req.Names[0]]) {
		return false
	}
	allowed, ok := healthReturns(decl.Body, info)
	if !ok {
		return false
	}
	// No other v0 backend name in the body.
	clean := true
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		if id, isID := n.(*ast.Ident); isID && !allowed[id] && isV0Backend(info.Uses[id]) {
			clean = false
		}
		return clean
	})
	return clean
}

// usesObj reports whether info has a use of obj.
func usesObj(info *types.Info, obj types.Object) bool {
	if obj == nil {
		return false
	}
	for _, o := range info.Uses {
		if o == obj {
			return true
		}
	}
	return false
}

// healthReturns reports whether each return of a health check body returns nil or a
// backend.CheckHealthResult literal, and returns the v0 names those literals use.
func healthReturns(body *ast.BlockStmt, info *types.Info) (map[*ast.Ident]bool, bool) {
	ok := true
	allowed := make(map[*ast.Ident]bool)
	ast.Inspect(body, func(n ast.Node) bool {
		if _, lit := n.(*ast.FuncLit); lit {
			return false // its returns are its own
		}
		ret, isRet := n.(*ast.ReturnStmt)
		if !isRet || !ok {
			return ok
		}
		if len(ret.Results) != 2 {
			ok = false
			return false
		}
		if id, isID := ret.Results[0].(*ast.Ident); isID && id.Name == "nil" {
			return true
		}
		lit := healthLiteral(ret.Results[0], info)
		if lit == nil {
			ok = false
			return false
		}
		for _, el := range lit.Elts {
			kv := el.(*ast.KeyValueExpr)
			key := kv.Key.(*ast.Ident)
			allowed[key] = true
			if key.Name == "Status" {
				sel, isSel := kv.Value.(*ast.SelectorExpr)
				if !isSel || v0HealthStatus[sel.Sel.Name] == "" || !isV0Backend(info.Uses[sel.Sel]) {
					ok = false
					return false
				}
				allowed[sel.Sel] = true
			}
		}
		allowed[lit.Type.(*ast.SelectorExpr).Sel] = true
		return true
	})
	return allowed, ok
}

// healthLiteral returns the literal of &backend.CheckHealthResult{…} with keyed Status, Message
// and JSONDetails, or nil.
func healthLiteral(e ast.Expr, info *types.Info) *ast.CompositeLit {
	u, ok := ast.Unparen(e).(*ast.UnaryExpr)
	if !ok || u.Op != token.AND {
		return nil
	}
	lit, ok := u.X.(*ast.CompositeLit)
	if !ok || qualifiedName(info.TypeOf(lit)) != v0CheckHealthResult {
		return nil
	}
	if _, ok := lit.Type.(*ast.SelectorExpr); !ok {
		return nil
	}
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			return nil
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || (key.Name != "Status" && key.Name != "Message" && key.Name != "JSONDetails") {
			return nil
		}
	}
	return lit
}

// isV0Backend reports whether obj is declared in plugin SDK v0's backend package.
func isV0Backend(obj types.Object) bool {
	return obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == v0Backend
}

// rewriteV0Health rewrites a CheckHealth method that v0HealthMethod accepts to take and return
// v3's health types.
func (r *fileRewriter) rewriteV0Health(decl *ast.FuncDecl, proto string) {
	replace := func(n ast.Node, text string) {
		start, end := r.offset(n.Pos()), r.offset(n.End())
		r.dropEditsWithin(start, end)
		r.edits = append(r.edits, edit{start, end, text})
		r.skip[n] = true
	}
	replace(decl.Type.Params.List[1].Type, "*"+proto+".CheckHealthRequest")
	replace(decl.Type.Results.List[0].Type, "*"+proto+".CheckHealthResponse")
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		if _, lit := n.(*ast.FuncLit); lit {
			return false
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 2 {
			return true
		}
		lit := healthLiteral(ret.Results[0], r.info)
		if lit == nil {
			return true
		}
		var fields []string
		for _, el := range lit.Elts {
			kv := el.(*ast.KeyValueExpr)
			switch kv.Key.(*ast.Ident).Name {
			case "Status":
				name := kv.Value.(*ast.SelectorExpr).Sel.Name
				fields = append(fields, "Status: "+proto+"."+v0HealthStatus[name]+".Enum()")
			case "Message":
				fields = append(fields, "Message: new("+r.textOf(kv.Value)+")")
			case "JSONDetails":
				fields = append(fields, "JsonDetails: "+r.textOf(kv.Value))
			}
		}
		replace(ret.Results[0], proto+".CheckHealthResponse_builder{"+strings.Join(fields, ", ")+"}.Build()")
		return true
	})
	r.uses++
}
