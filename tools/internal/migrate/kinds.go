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

const (
	appSDKKind       = appSDKPath + "/resource.Kind"
	newSimpleSchema  = appSDKPath + "/resource.NewSimpleSchema"
	newJSONCodec     = appSDKPath + "/resource.NewJSONCodec"
	kindEncodingJSON = appSDKPath + "/resource.KindEncodingJSON"

	noteKindCodec = "v3 kinds have no codecs: clients read and write JSON with the kind's `NewObject` and " +
		"`NewList`, so the codec this kind set is no longer called. Move what it did to the object's type, " +
		"or delete it."
)

// rewriteKindLiterals rewrites the app-sdk resource.Kind literals an app builds by hand,
//
//	resource.Kind{
//		Schema: resource.NewSimpleSchema(group, version, &T{}, &L{}, opts...),
//		Codecs: map[resource.KindEncoding]resource.Codec{resource.KindEncodingJSON: codec},
//	}
//
// to the fields of v3's resource.Kind:
//
//	resource.Kind{
//		Group: group, Version: version, Kind: "T", Resource: "ts",
//		NewObject: func() runtime.Object { return &T{} },
//		NewList:   func() resource.ListObject { return &L{} },
//	}
//
// Kind and Resource are the values NewSimpleSchema derives when its options do not set them.
// Codecs goes: v3 clients only read and write JSON. A codec other than app-sdk's JSON codec is
// marked, since nothing calls it any more. A literal with a schema from elsewhere, or with
// options v3's Kind has no field for, stays marked.
func (r *fileRewriter) rewriteKindLiterals() {
	ast.Inspect(r.file, func(n ast.Node) bool {
		if r.skip[n] {
			return false
		}
		if lit, ok := n.(*ast.CompositeLit); ok && r.isNamed(lit, appSDKKind) {
			r.rewriteKindLiteral(lit)
		}
		return true
	})
}

func (r *fileRewriter) rewriteKindLiteral(lit *ast.CompositeLit) {
	var schema, codecs *ast.KeyValueExpr
	at := -1 // the index of codecs
	for i, e := range lit.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok {
			return
		}
		key, _ := kv.Key.(*ast.Ident)
		switch {
		case key == nil:
			return
		case key.Name == "Schema":
			schema = kv
		case key.Name == "Codecs":
			codecs, at = kv, i
		default:
			return
		}
	}
	if schema == nil || (codecs != nil && r.dropsLocal(codecs.Value)) {
		return
	}
	fields, ok := r.simpleSchemaFields(schema.Value)
	if !ok {
		return
	}

	r.edits = slices.DeleteFunc(r.edits, func(e edit) bool {
		return within(e, r.offset(schema.Pos()), r.offset(schema.End())) ||
			(codecs != nil && within(e, r.offset(codecs.Pos()), r.offset(codecs.End())))
	})
	r.skip[schema] = true
	if codecs != nil {
		r.skip[codecs] = true
		if !r.jsonCodecs(codecs.Value) {
			r.addTodo(codecs.Pos(), appSDKKind+".Codecs", noteKindCodec)
		}
	}
	r.uses++
	// A literal on one line gets a line per field.
	if r.fset.Position(lit.Lbrace).Line == r.fset.Position(lit.Rbrace).Line {
		r.edits = append(r.edits, edit{r.offset(lit.Lbrace) + 1, r.offset(lit.Rbrace), "\n" + fields + ",\n"})
		return
	}
	r.edits = append(r.edits, edit{r.offset(schema.Pos()), r.offset(schema.End()), fields})
	if codecs != nil {
		start, end := r.offset(codecs.Pos()), r.offset(codecs.End())
		if comma := r.skipSpaces(end); comma < len(r.data) && r.data[comma] == ',' {
			end = comma + 1
			start, end = r.wholeLines(start, end)
		} else if at > 0 {
			start = r.offset(lit.Elts[at-1].End()) // the last field, before the closing brace
		}
		r.edits = append(r.edits, edit{start, end, ""})
	}
}

// skipSpaces returns the offset of the first byte at or after at that is not a space or a tab.
func (r *fileRewriter) skipSpaces(at int) int {
	for at < len(r.data) && (r.data[at] == ' ' || r.data[at] == '\t') {
		at++
	}
	return at
}

// simpleSchemaFields returns the v3 resource.Kind fields for v, a call to app-sdk's
// NewSimpleSchema whose objects are new values and whose options v3's Kind has fields for.
func (r *fileRewriter) simpleSchemaFields(v ast.Expr) (string, bool) {
	call, ok := ast.Unparen(v).(*ast.CallExpr)
	if !ok || !r.calls(call, newSimpleSchema) || call.Ellipsis.IsValid() || len(call.Args) < 4 {
		return "", false
	}
	obj, list := call.Args[2], call.Args[3]
	if !r.newValue(obj) || !r.newValue(list) {
		return "", false
	}
	var kind, plural, res ast.Expr
	cluster := false
	for _, o := range call.Args[4:] {
		oc, ok := ast.Unparen(o).(*ast.CallExpr)
		if !ok || len(oc.Args) != 1 {
			return "", false
		}
		fn := r.callee(oc)
		if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != appSDKPath+"/resource" {
			return "", false
		}
		switch arg := oc.Args[0]; fn.Name() {
		case "WithKind":
			kind = arg
		case "WithPlural":
			plural = arg
		case "WithResource":
			res = arg
		case "WithScope":
			scope, ok := r.stringConst(arg)
			if !ok || (scope != "Cluster" && scope != "Namespaced") {
				return "", false
			}
			cluster = scope == "Cluster"
		default: // WithSelectableFields, whose fields v3 types differently
			return "", false
		}
	}

	// NewSimpleSchema names the kind after the object's type, and the resource after the
	// plural, or the kind, lowercased.
	kindText, kindName := "", ""
	if kind != nil {
		kindText = r.textOf(kind)
		kindName, _ = r.stringConst(kind)
	} else {
		t := r.info.TypeOf(obj)
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		n, ok := types.Unalias(t).(*types.Named)
		if !ok {
			return "", false
		}
		kindName = n.Obj().Name()
		kindText = strconv.Quote(kindName)
	}
	var resText string
	switch {
	case res != nil:
		resText = r.textOf(res)
	case plural != nil:
		if p, ok := r.stringConst(plural); ok {
			resText = strconv.Quote(strings.ToLower(p))
		} else {
			resText = r.ensureImport("strings") + ".ToLower(" + r.textOf(plural) + ")"
		}
	case kindName != "":
		resText = strconv.Quote(strings.ToLower(kindName) + "s")
	default:
		resText = r.ensureImport("strings") + ".ToLower(" + kindText + `) + "s"`
	}

	rs := r.ensureImport(v3Path + "/resource")
	runtime := r.ensureImport("k8s.io/apimachinery/pkg/runtime")
	var b strings.Builder
	b.WriteString("Group: " + r.textOf(call.Args[0]) + ",\n")
	b.WriteString("Version: " + r.textOf(call.Args[1]) + ",\n")
	b.WriteString("Kind: " + kindText + ",\n")
	b.WriteString("Resource: " + resText + ",\n")
	if cluster {
		b.WriteString("ClusterScoped: true,\n")
	}
	b.WriteString("NewObject: func() " + runtime + ".Object { return " + r.textOf(obj) + " },\n")
	b.WriteString("NewList: func() " + rs + ".ListObject { return " + r.textOf(list) + " }")
	return b.String(), true
}

// newValue reports whether e makes a new value each time it is evaluated, &T{…} or new(T), so
// that a function returning it returns a new object on each call.
func (r *fileRewriter) newValue(e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.UnaryExpr:
		_, ok := ast.Unparen(e.X).(*ast.CompositeLit)
		return ok && e.Op == token.AND
	case *ast.CallExpr:
		id, ok := ast.Unparen(e.Fun).(*ast.Ident)
		if !ok || len(e.Args) != 1 {
			return false
		}
		b, ok := r.info.Uses[id].(*types.Builtin)
		return ok && b.Name() == "new"
	}
	return false
}

// stringConst returns the value of e, if it is a string constant.
func (r *fileRewriter) stringConst(e ast.Expr) (string, bool) {
	tv, ok := r.info.Types[e]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(tv.Value), true
}

// jsonCodecs reports whether v is a map literal that sets only app-sdk's JSON codec for JSON.
func (r *fileRewriter) jsonCodecs(v ast.Expr) bool {
	m, ok := ast.Unparen(v).(*ast.CompositeLit)
	if !ok {
		return false
	}
	for _, e := range m.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok || !r.refersTo(kv.Key, kindEncodingJSON) {
			return false
		}
		call, ok := ast.Unparen(kv.Value).(*ast.CallExpr)
		if !ok || !r.calls(call, newJSONCodec) {
			return false
		}
	}
	return true
}

// refersTo reports whether e names the package-level object name, as path.Name.
func (r *fileRewriter) refersTo(e ast.Expr, name string) bool {
	var id *ast.Ident
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		id = e
	case *ast.SelectorExpr:
		id = e.Sel
	default:
		return false
	}
	obj := r.info.Uses[id]
	return obj != nil && obj.Pkg() != nil && obj.Pkg().Path()+"."+obj.Name() == name
}

// dropsLocal reports whether e uses a local variable that has no use outside e, which deleting
// e would leave unused.
func (r *fileRewriter) dropsLocal(e ast.Expr) bool {
	in := make(map[types.Object]int)
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if v, ok := r.info.Uses[id].(*types.Var); ok && v.Pkg() != nil && v.Parent() != v.Pkg().Scope() && !v.IsField() {
				in[v]++
			}
		}
		return true
	})
	for v, n := range in {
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
