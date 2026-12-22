package migrate

import (
	"go/ast"
	"go/token"
	"go/types"
)

const noteObjectParam = "v3's `resource.Object` is the view of an object that `resource.Accessor` returns, not a " +
	"typed object: generated types do not implement it. Take " +
	"`runtime.Object` or the concrete type, and call `resource.Accessor(obj)` for its metadata."

// markObjectParams marks app-sdk's resource.Object where it is the type of a parameter, result,
// field or variable. The name moves to v3's resource.Object, which typed objects do not
// implement, so a typed object passed there no longer compiles.
func (r *fileRewriter) markObjectParams() {
	mark := func(t ast.Expr) {
		ast.Inspect(t, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncType); ok {
				return false // its own fields are visited as fields
			}
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			tn, ok := r.info.Uses[sel.Sel].(*types.TypeName)
			if ok && tn.Pkg() != nil && tn.Pkg().Path() == appSDKPath+"/resource" && tn.Name() == "Object" {
				r.addTodo(sel.Pos(), appSDKPath+"/resource.Object", noteObjectParam)
			}
			return false
		})
	}
	ast.Inspect(r.file, func(n ast.Node) bool {
		if r.skip[n] {
			return false
		}
		switch n := n.(type) {
		case *ast.Field:
			mark(n.Type)
		case *ast.ValueSpec:
			if n.Type != nil {
				mark(n.Type)
			}
		}
		return true
	})
}

const noteAppSDKField = "It fills a field of an app-sdk type that stays, which keeps app-sdk's type, but the value's " +
	"type moves to v3. Build app-sdk's value here, or move the code off the app-sdk type."

// appSDKFills finds the literals of app-sdk types that fill a field of an app-sdk type that
// stays, such as the resource.FullIdentifier of an app.CustomRouteRequest. The field keeps
// app-sdk's type, so the literal's type name stays on app-sdk even where its package moves.
// It returns the type names to keep.
func (r *fileRewriter) appSDKFills() map[*ast.Ident]bool {
	fills := make(map[*ast.Ident]bool)
	r.appSDKFields(func(v ast.Expr) {
		if lit, ok := unparenAddr(v).(*ast.CompositeLit); ok {
			if sel, ok := r.movedTypeName(lit.Type); ok {
				fills[sel] = true
			}
		}
	}, fills)
	return fills
}

// markAppSDKFields marks the other values that fill a field of an app-sdk type that stays
// with a value whose type moves to v3: after the rewrite the value is v3's and the field is
// still app-sdk's.
func (r *fileRewriter) markAppSDKFields() {
	r.appSDKFields(func(v ast.Expr) {
		if lit, ok := unparenAddr(v).(*ast.CompositeLit); ok {
			if sel, ok := r.movedTypeName(lit.Type); ok && r.fills[sel] {
				return
			}
		}
		tn := typeNameOf(r.info.TypeOf(v))
		if tn == nil || !r.movesToV3(tn) || r.readsStayingField(v) {
			return
		}
		name := tn.Pkg().Path() + "." + tn.Name()
		r.addTodo(v.Pos(), name, noteAppSDKField)
	}, r.fills)
}

// readsStayingField reports whether v reads a field of an app-sdk type that stays, such as
// the Object of an app-sdk AdmissionRequest: its type stays app-sdk's.
func (r *fileRewriter) readsStayingField(v ast.Expr) bool {
	sel, ok := ast.Unparen(v).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	s, ok := r.info.Selections[sel]
	if !ok || s.Kind() != types.FieldVal {
		return false
	}
	tn := typeNameOf(s.Recv())
	return tn != nil && r.staysOnAppSDK(tn)
}

// appSDKFields calls f with each value in a composite literal of an app-sdk type that stays,
// or of a type in kept, the literals appSDKFills keeps on app-sdk.
func (r *fileRewriter) appSDKFields(f func(ast.Expr), kept map[*ast.Ident]bool) {
	ast.Inspect(r.file, func(n ast.Node) bool {
		if r.skip[n] {
			return false
		}
		lit, ok := n.(*ast.CompositeLit)
		if !ok || lit.Type == nil {
			return true
		}
		sel, moved := r.movedTypeName(lit.Type)
		if tn := typeNameOf(r.info.TypeOf(lit)); tn == nil || !r.staysOnAppSDK(tn) && (!moved || !kept[sel]) {
			return true
		}
		for _, el := range lit.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				el = kv.Value
			}
			f(el)
		}
		return true
	})
}

// movedTypeName returns the name of t, a type written pkg.Name, if it is an app-sdk type that
// moves to v3.
func (r *fileRewriter) movedTypeName(t ast.Expr) (*ast.Ident, bool) {
	sel, ok := t.(*ast.SelectorExpr)
	if !ok {
		return nil, false
	}
	tn, ok := r.info.Uses[sel.Sel].(*types.TypeName)
	if !ok || !r.movesToV3(tn) {
		return nil, false
	}
	return sel.Sel, true
}

// staysOnAppSDK reports whether the rewrite leaves the app-sdk type tn on app-sdk: its rule
// neither moves nor rewrites it.
func (r *fileRewriter) staysOnAppSDK(tn *types.TypeName) bool {
	if tn.Pkg() == nil || !isAppSDK(tn.Pkg().Path()) {
		return false
	}
	rule, ok := r.src.symbolRule(tn.Pkg().Path()+"."+tn.Name(), tn)
	if !ok {
		rule, ok = r.src.packageRule(tn.Pkg().Path())
	}
	return ok && rule.Action != ActionMove && rule.Action != ActionRewrite
}

// movesToV3 reports whether the app-sdk type tn moves with its package to a v3 type of the
// same name.
func (r *fileRewriter) movesToV3(tn *types.TypeName) bool {
	if tn.Pkg() == nil || !isAppSDK(tn.Pkg().Path()) {
		return false
	}
	if _, ok := r.src.symbolRule(tn.Pkg().Path()+"."+tn.Name(), tn); ok {
		return false // a rule says where it goes
	}
	rule, ok := r.src.packageRule(tn.Pkg().Path())
	return ok && rule.Action == ActionMove
}

// typeNameOf returns the type name of t, or of the type t points to.
func typeNameOf(t types.Type) *types.TypeName {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := t.(*types.Named); ok {
		return n.Obj()
	}
	return nil
}

// unparenAddr returns x without parentheses and a leading &.
func unparenAddr(x ast.Expr) ast.Expr {
	x = ast.Unparen(x)
	if u, ok := x.(*ast.UnaryExpr); ok && u.Op == token.AND {
		return ast.Unparen(u.X)
	}
	return x
}
