package migrate

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/types/typeutil"
)

const (
	noteNoopAdmission = "It only logs and returns, so it changes nothing, but Grafana calls the plugin for it on " +
		"each write. Delete it, and `validation` or `mutation` in the kind's CUE, which plugin.cue turns into a plugin hook."
	noteUndeclaredValidator = "plugin.cue declares no validation hook for the kind, so Grafana never calls this " +
		"validator, as app-sdk did not without `validation` in the kind's CUE. Declare its checks as Risor rules in " +
		"`hooks: validation`, or add `validation: operations` to the kind to call the plugin on each write, or delete it."
	noteUndeclaredMutator = "plugin.cue declares no mutation hook for the kind, so Grafana never calls this " +
		"mutator, as app-sdk did not without `mutation` in the kind's CUE. Declare it as a Risor rule in " +
		"`hooks: mutation`, or add `mutation: operations` to the kind to call the plugin on each write, or delete it."
)

// logPackages are the packages whose calls only log.
var logPackages = map[string]bool{
	"log":                   true,
	"log/slog":              true,
	appSDKPath + "/logging": true,
	v3Path + "/logging":     true,
	"github.com/grafana/grafana-plugin-sdk-go/backend/log": true,
	"k8s.io/klog/v2": true,
}

// checkAdmission marks an app-sdk validator or mutator of a managed kind that Grafana would
// call for nothing: one whose kind declares no hook in plugin.cue, which Grafana never calls,
// and one that only logs and returns the object unchanged.
func (r *fileRewriter) checkAdmission(kind, val ast.Expr, mutate bool) {
	field, method := "ValidateFunc", "Validate"
	if mutate {
		field, method = "MutateFunc", "Mutate"
	}
	if call, ok := ast.Unparen(kind).(*ast.CallExpr); ok {
		if fn := typeutil.Callee(r.info, call); fn != nil && fn.Pkg() != nil {
			if group, k, ok := r.groups.kindOf(fn.Pkg().Path(), fn.Name()); ok {
				hooks := r.groups.hooks[group][k]
				switch {
				case mutate && hooks.Mutation == nil:
					r.addTodo(val.Pos(), k+" mutator", noteUndeclaredMutator)
				case !mutate && len(hooks.Validation) == 0:
					r.addTodo(val.Pos(), k+" validator", noteUndeclaredValidator)
				}
			}
		}
	}
	if name, ok := r.noopAdmission(val, field, method, mutate); ok {
		r.addTodo(val.Pos(), name, noteNoopAdmission)
	}
}

// noopAdmission reports whether the function a simple.Validator or simple.Mutator value calls
// only logs and returns: nil for a validator, the request's object for a mutator. It returns
// the function's name.
func (r *fileRewriter) noopAdmission(val ast.Expr, field, method string, mutate bool) (string, bool) {
	target := val
	if u, ok := ast.Unparen(val).(*ast.UnaryExpr); ok && u.Op == token.AND {
		if lit, ok := u.X.(*ast.CompositeLit); ok && len(lit.Elts) == 1 && r.isSimple(lit.Type) {
			if kv, ok := lit.Elts[0].(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.Ident); ok && key.Name == field {
					target = kv.Value
				}
			}
		}
	}
	if target == val {
		// A value whose method is the handler, such as webhooks.NewTodoValidator().
		t := r.info.TypeOf(val)
		if t == nil {
			return "", false
		}
		obj, _, _ := types.LookupFieldOrMethod(t, true, nil, method)
		fn, ok := obj.(*types.Func)
		if !ok {
			return "", false
		}
		src, ok := r.sh.funcs[fn]
		if !ok {
			return "", false
		}
		return funcName(fn), isNoop(src.info, src.decl.Type, src.decl.Body, mutate)
	}
	switch t := ast.Unparen(target).(type) {
	case *ast.FuncLit:
		return field, isNoop(r.info, t.Type, t.Body, mutate)
	case *ast.Ident, *ast.SelectorExpr:
		var obj types.Object
		if id, ok := t.(*ast.Ident); ok {
			obj = r.info.Uses[id]
		} else if sel := r.info.Selections[t.(*ast.SelectorExpr)]; sel != nil {
			obj = sel.Obj()
		} else {
			obj = r.info.Uses[t.(*ast.SelectorExpr).Sel]
		}
		fn, ok := obj.(*types.Func)
		if !ok {
			return "", false
		}
		src, ok := r.sh.funcs[fn]
		if !ok {
			return "", false
		}
		return funcName(fn), isNoop(src.info, src.decl.Type, src.decl.Body, mutate)
	}
	return "", false
}

// funcName names a function as a TODO comment does: Type.Method or the function's name.
func funcName(fn *types.Func) string {
	if recv := fn.Signature().Recv(); recv != nil {
		t := recv.Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		if n, ok := types.Unalias(t).(*types.Named); ok {
			return n.Obj().Name() + "." + fn.Name()
		}
	}
	return fn.Name()
}

// isNoop reports whether body only calls logging functions and then returns nil, for a
// validator, or the request's object and a nil error, for a mutator.
func isNoop(info *types.Info, ft *ast.FuncType, body *ast.BlockStmt, mutate bool) bool {
	if body == nil || len(body.List) == 0 {
		return false
	}
	last := len(body.List) - 1
	for _, s := range body.List[:last] {
		es, ok := s.(*ast.ExprStmt)
		if !ok {
			return false
		}
		call, ok := es.X.(*ast.CallExpr)
		if !ok || !isLogCall(info, call) {
			return false
		}
	}
	ret, ok := body.List[last].(*ast.ReturnStmt)
	if !ok {
		return false
	}
	if !mutate {
		return len(ret.Results) == 1 && isNil(info, ret.Results[0])
	}
	return len(ret.Results) == 2 && isNil(info, ret.Results[1]) && returnsInput(info, ft, ret.Results[0])
}

// isLogCall reports whether call calls a function or method of a logging package.
func isLogCall(info *types.Info, call *ast.CallExpr) bool {
	fn := typeutil.Callee(info, call)
	return fn != nil && fn.Pkg() != nil && logPackages[fn.Pkg().Path()]
}

// returnsInput reports whether e is a parameter of ft, or &T{UpdatedObject: p.Object} for a
// parameter p: what a mutator returns when it changes nothing.
func returnsInput(info *types.Info, ft *ast.FuncType, e ast.Expr) bool {
	isParam := func(e ast.Expr) bool {
		id, ok := ast.Unparen(e).(*ast.Ident)
		if !ok || info.Uses[id] == nil {
			return false
		}
		for _, f := range ft.Params.List {
			for _, n := range f.Names {
				if info.Defs[n] == info.Uses[id] {
					return true
				}
			}
		}
		return false
	}
	if isParam(e) {
		return true
	}
	u, ok := ast.Unparen(e).(*ast.UnaryExpr)
	if !ok || u.Op != token.AND {
		return false
	}
	lit, ok := u.X.(*ast.CompositeLit)
	if !ok || len(lit.Elts) != 1 {
		return false
	}
	kv, ok := lit.Elts[0].(*ast.KeyValueExpr)
	if !ok {
		return false
	}
	key, ok := kv.Key.(*ast.Ident)
	sel, isSel := kv.Value.(*ast.SelectorExpr)
	return ok && key.Name == "UpdatedObject" && isSel && sel.Sel.Name == "Object" && isParam(sel.X) &&
		!strings.Contains(types.ExprString(sel.X), ".")
}
