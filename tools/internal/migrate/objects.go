package migrate

import (
	"go/ast"
	"go/types"
)

const noteObjectParam = "v3's `resource.Object` is the view of an object that `resource.Accessor` returns, not a " +
	"typed object: generated types and an admission request's `appadapter.Object` do not implement it. Take " +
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
