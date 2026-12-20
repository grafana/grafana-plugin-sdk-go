package migrate

import (
	"cmp"
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"golang.org/x/tools/go/ast/astutil"
)

// metadataVar is a variable that holds obj.GetStaticMetadata() and whose uses all read a field
// with a rewrite rule, such as meta.Name, which is obj.GetName().
type metadataVar struct {
	decl   *ast.AssignStmt
	method *ast.SelectorExpr // obj.GetStaticMetadata
	reads  []*ast.SelectorExpr
}

// metadataRule returns the rewrite rule for reading field of obj.GetStaticMetadata().
func metadataRule(src *source, field string) (Rule, bool) {
	r, ok := src.symbolRule("*.GetStaticMetadata()."+field, nil)
	return r, ok && r.Action == ActionRewrite
}

// metadataVars returns the variables in file that hold obj.GetStaticMetadata() and can be
// replaced by reads of obj, one for each field read. It takes a variable only where that cannot
// change what the code reads: the variable is declared with :=, each of its uses reads a field
// that has a rewrite rule, outside a function literal, and obj is a local variable, or fields
// of one, that the code does not use between the declaration and the last read.
func metadataVars(src *source, info *types.Info, file *ast.File) []metadataVar {
	var vars []metadataVar
	ast.Inspect(file, func(n ast.Node) bool {
		var list []ast.Stmt
		switch n := n.(type) {
		case *ast.BlockStmt:
			list = n.List
		case *ast.CaseClause:
			list = n.Body
		case *ast.CommClause:
			list = n.Body
		default:
			return true
		}
		for _, s := range list {
			if v, ok := metadataVarOf(src, info, file, s); ok {
				vars = append(vars, v)
			}
		}
		return true
	})
	return vars
}

func metadataVarOf(src *source, info *types.Info, file *ast.File, s ast.Stmt) (metadataVar, bool) {
	decl, ok := s.(*ast.AssignStmt)
	if !ok || decl.Tok != token.DEFINE || len(decl.Lhs) != 1 || len(decl.Rhs) != 1 {
		return metadataVar{}, false
	}
	id, _ := decl.Lhs[0].(*ast.Ident)
	call, _ := decl.Rhs[0].(*ast.CallExpr)
	if id == nil || call == nil || len(call.Args) > 0 {
		return metadataVar{}, false
	}
	method, _ := call.Fun.(*ast.SelectorExpr)
	if method == nil || method.Sel.Name != "GetStaticMetadata" {
		return metadataVar{}, false
	}
	if p, name, ok := namedType(info.TypeOf(call)); !ok || p != appSDKPath+"/resource" || name != "StaticMetadata" {
		return metadataVar{}, false
	}
	v, _ := info.Defs[id].(*types.Var)
	obj := localVar(info, method.X)
	if v == nil || obj == nil {
		return metadataVar{}, false
	}
	m := metadataVar{decl: decl, method: method}
	last := decl.End()
	for use, o := range info.Uses {
		if o != v {
			continue
		}
		read, ok := metadataRead(src, file, decl, use)
		if !ok {
			return metadataVar{}, false
		}
		m.reads = append(m.reads, read)
		last = max(last, read.End())
	}
	if len(m.reads) == 0 {
		return metadataVar{}, false
	}
	for use, o := range info.Uses {
		if o == obj && use.Pos() > decl.End() && use.Pos() < last {
			return metadataVar{}, false
		}
	}
	slices.SortFunc(m.reads, func(a, b *ast.SelectorExpr) int { return cmp.Compare(a.Pos(), b.Pos()) })
	return m, true
}

// metadataRead returns the field read that use, a use of the variable decl declares, is part
// of, if it only reads a field that has a rewrite rule, outside a function literal.
func metadataRead(src *source, file *ast.File, decl *ast.AssignStmt, use *ast.Ident) (*ast.SelectorExpr, bool) {
	path, _ := astutil.PathEnclosingInterval(file, use.Pos(), use.End())
	if len(path) < 3 {
		return nil, false
	}
	read, ok := path[1].(*ast.SelectorExpr)
	if !ok || read.X != use {
		return nil, false
	}
	if _, ok := metadataRule(src, read.Sel.Name); !ok {
		return nil, false
	}
	switch p := path[2].(type) {
	case *ast.AssignStmt:
		if slices.Contains(p.Lhs, ast.Expr(read)) {
			return nil, false
		}
	case *ast.UnaryExpr:
		if p.Op == token.AND {
			return nil, false
		}
	case *ast.IncDecStmt:
		return nil, false
	}
	for _, n := range path {
		if _, isFunc := n.(*ast.FuncLit); isFunc && n.Pos() > decl.End() {
			return nil, false // may run after obj changes
		}
	}
	return read, true
}

// localVar returns the local variable that e is, or whose fields e reads, or nil.
func localVar(info *types.Info, e ast.Expr) *types.Var {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.SelectorExpr:
			if sel, ok := info.Selections[x]; !ok || sel.Kind() != types.FieldVal {
				return nil
			}
			e = x.X
		case *ast.Ident:
			v, ok := info.Uses[x].(*types.Var)
			if !ok || v.IsField() || v.Pkg() == nil || v.Parent() == nil || v.Parent() == v.Pkg().Scope() {
				return nil
			}
			return v
		default:
			return nil
		}
	}
}

// inlineMetadata replaces each read of a variable that metadataVars returns, such as
// meta.Name, with what the rule for obj.GetStaticMetadata().Name writes, and deletes the
// variable's declaration.
func (r *fileRewriter) inlineMetadata() {
	for _, m := range metadataVars(r.src, r.info, r.file) {
		recv := r.data[r.offset(m.method.X.Pos()):r.offset(m.method.X.End())]
		for _, read := range m.reads {
			rule, _ := metadataRule(r.src, read.Sel.Name)
			r.edits = append(r.edits, edit{r.offset(read.Pos()), r.offset(read.End()), r.ruleText(rule.To, recv)})
			r.skip[read] = true
			r.uses++
		}
		start, end := r.stmtLine(m.decl)
		r.edits = append(r.edits, edit{start, end, ""})
		r.skip[m.decl] = true
	}
}

// stmtLine returns the offsets to delete s at: its whole line, when nothing else is on it.
func (r *fileRewriter) stmtLine(s ast.Stmt) (int, int) {
	start, end := r.offset(s.Pos()), r.offset(s.End())
	ls, le := start, end
	for ls > 0 && (r.data[ls-1] == ' ' || r.data[ls-1] == '\t') {
		ls--
	}
	for le < len(r.data) && (r.data[le] == ' ' || r.data[le] == '\t' || r.data[le] == '\r') {
		le++
	}
	if (ls == 0 || r.data[ls-1] == '\n') && le < len(r.data) && r.data[le] == '\n' {
		return ls, le + 1
	}
	return start, end
}
