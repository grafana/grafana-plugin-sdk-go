package migrate

import (
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/types/typeutil"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

const (
	noteAdmissionField = "The request is v3's `pluginproto.AdmissionReviewRequest`: read the operation with `GetOperation()` " +
		"and the kind with `GetKind()`. The object and old object are the parameters AdmissionReview decodes them into."
	noteAdmissionUser = "The caller is in the context: `types.AuthInfoFrom(ctx)`, from `github.com/grafana/authlib/types`."
	noteAdmissionCall = "This function takes the `pluginproto.AdmissionReviewRequest` and the decoded object and old object " +
		"(`metav1.Object`) in place of app-sdk's request: pass them."
	noteAdmissionReturn = "Return the mutated object, or nil to keep the object as it is: AdmissionReview encodes it for Grafana."
	noteAdmissionObject = "The object is a `metav1.Object`, which holds the kind's generated type: assert it to that type " +
		"(`object.(*v1.Foo)`) to read its spec or status, or read them with `resource.Accessor(object)`."
	noteAdmissionAction = "v3's admission operations are CREATE, UPDATE and DELETE (`pluginproto.AdmissionReviewRequest_OPERATION_*`): " +
		"Grafana does not call admission hooks for CONNECT."
)

// metav1Path is the package of Kubernetes object metadata, whose Object the rewritten admission
// functions take.
const metav1Path = "k8s.io/apimachinery/pkg/apis/meta/v1"

// metaObjectMethods are the methods of metav1.Object, which the rewritten admission functions'
// objects have. app-sdk's resource.Object has these and more, such as GetSpec.
var metaObjectMethods = map[string]bool{
	"GetNamespace": true, "SetNamespace": true, "GetName": true, "SetName": true, "GetGenerateName": true,
	"SetGenerateName": true, "GetUID": true, "SetUID": true, "GetResourceVersion": true, "SetResourceVersion": true,
	"GetGeneration": true, "SetGeneration": true, "GetSelfLink": true, "SetSelfLink": true,
	"GetCreationTimestamp": true, "SetCreationTimestamp": true, "GetDeletionTimestamp": true,
	"SetDeletionTimestamp": true, "GetDeletionGracePeriodSeconds": true, "SetDeletionGracePeriodSeconds": true,
	"GetLabels": true, "SetLabels": true, "GetAnnotations": true, "SetAnnotations": true, "GetFinalizers": true,
	"SetFinalizers": true, "GetOwnerReferences": true, "SetOwnerReferences": true, "GetManagedFields": true,
	"SetManagedFields": true,
}

// admissionOperations maps app-sdk's admission actions to v3's operations.
var admissionOperations = map[string]string{
	"AdmissionActionCreate": "OPERATION_CREATE",
	"AdmissionActionUpdate": "OPERATION_UPDATE",
	"AdmissionActionDelete": "OPERATION_DELETE",
}

// admissionFunc is a function of the file that takes app-sdk's admission request, which
// rewriteAdmissionFuncs rewrites to take v3's request and the decoded objects.
type admissionFunc struct {
	req               *types.Var // the request parameter, or nil if it has no name
	object, oldObject string     // the names of the object parameters
}

// rewriteAdmissionFuncs rewrites the functions and function literals of the file that take
// app-sdk's *resource.AdmissionRequest (or app.AdmissionRequest), as the validators and mutators
// of an app-sdk app do, to take v3's request and the object and old object that the
// AdmissionReview method rewriteAppWiring writes decodes:
//
//	func(ctx context.Context, req *pluginproto.AdmissionReviewRequest, object, oldObject metav1.Object) error
//
// A mutator's *MutatingResponse result becomes the mutated object. In their bodies, req.Object
// and req.OldObject become the parameters, req.Action becomes req.GetOperation(), req.Kind,
// req.Group and req.Version read req.GetKind(), and app-sdk's admission actions become v3's
// operations; a call that passes the request on to another such function passes the objects
// too. Other uses of the request are marked.
func (r *fileRewriter) rewriteAdmissionFuncs() {
	funcs := make(map[*types.Var]*admissionFunc)
	ast.Inspect(r.file, func(n ast.Node) bool {
		var ft *ast.FuncType
		var body *ast.BlockStmt
		switch f := n.(type) {
		case *ast.FuncDecl:
			ft, body = f.Type, f.Body
		case *ast.FuncLit:
			ft, body = f.Type, f.Body
		default:
			return true
		}
		if body != nil {
			r.rewriteAdmissionFunc(ft, body, funcs)
		}
		return true
	})
	// Calls of the module's rewritten functions that do not pass on a rewritten request, such as
	// a test's, are marked.
	ast.Inspect(r.file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		fn, ok := typeutil.Callee(r.info, call).(*types.Func)
		if !ok || !r.rewritesAdmission(fn) {
			return true
		}
		for i, arg := range call.Args {
			if !r.isAdmissionRequest(r.paramType(fn, i)) {
				continue
			}
			if id, ok := ast.Unparen(arg).(*ast.Ident); ok {
				if v, ok := r.info.Uses[id].(*types.Var); ok && funcs[v] != nil {
					continue
				}
			}
			r.addTodo(call.Pos(), fn.Name(), noteAdmissionCall)
		}
		return true
	})
	r.dropAdmissionAssertions()
}

// dropAdmissionAssertions deletes the declarations, such as var _ simple.KindValidator = v{}, that
// assert that a value whose Validate or Mutate method rewriteAdmissionFuncs rewrites implements
// app-sdk's interface: it no longer does.
func (r *fileRewriter) dropAdmissionAssertions() {
	ast.Inspect(r.file, func(n ast.Node) bool {
		decl, ok := n.(*ast.GenDecl)
		if !ok || decl.Tok != token.VAR || len(decl.Specs) != 1 {
			return true
		}
		spec := decl.Specs[0].(*ast.ValueSpec)
		if spec.Type == nil || !r.isSimple(spec.Type) || len(spec.Values) != len(spec.Names) {
			return false
		}
		method := map[string]string{"KindValidator": "Validate", "KindMutator": "Mutate"}[spec.Type.(*ast.SelectorExpr).Sel.Name]
		if method == "" {
			return false
		}
		for i, v := range spec.Values {
			if spec.Names[i].Name != "_" {
				return false
			}
			t := r.info.TypeOf(v)
			if t == nil {
				return false
			}
			obj, _, _ := types.LookupFieldOrMethod(t, true, namedPkg(t), method)
			if fn, ok := obj.(*types.Func); !ok || !r.rewritesAdmission(fn) {
				return false
			}
		}
		start := decl.Pos()
		if decl.Doc != nil {
			start = decl.Doc.Pos()
		}
		r.edits = append(r.edits, edit{r.offset(start), r.offset(decl.End()), ""})
		r.skip[decl] = true
		r.uses++
		return false
	})
}

// namedPkg returns the package of the named type t, or of the type t points to, or nil.
func namedPkg(t types.Type) *types.Package {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := types.Unalias(t).(*types.Named); ok {
		return n.Obj().Pkg()
	}
	return nil
}

// rewriteAdmissionFunc rewrites one function (see rewriteAdmissionFuncs) and records its request
// parameter in funcs.
func (r *fileRewriter) rewriteAdmissionFunc(ft *ast.FuncType, body *ast.BlockStmt, funcs map[*types.Var]*admissionFunc) {
	var field *ast.Field
	for _, f := range ft.Params.List {
		if r.isAdmissionRequest(r.info.TypeOf(f.Type)) {
			if field != nil || len(f.Names) > 1 {
				return // more than one request: left for the marks
			}
			field = f
		}
	}
	if field == nil {
		return
	}
	mutating := -1
	if ft.Results != nil {
		for i, f := range ft.Results.List {
			if r.isMutatingResponse(r.info.TypeOf(f.Type)) {
				if mutating >= 0 || len(f.Names) > 0 || len(ft.Results.List) != 2 {
					return
				}
				mutating = i
			}
		}
	}
	proto := r.ensureImport(v3Path + "/genproto/v3/plugin")
	meta := r.ensureImport(metav1Path)
	af := &admissionFunc{}
	text := "*" + proto + ".AdmissionReviewRequest, " + meta + ".Object, " + meta + ".Object"
	if len(field.Names) == 1 {
		used := identNames(body)
		for _, f := range ft.Params.List {
			for _, n := range f.Names {
				used[n.Name] = true
			}
		}
		af.object, af.oldObject = freeLocal(used, "object"), freeLocal(used, "oldObject")
		name := field.Names[0].Name
		text = name + " *" + proto + ".AdmissionReviewRequest, " + af.object + ", " + af.oldObject + " " + meta + ".Object"
		af.req, _ = r.info.Defs[field.Names[0]].(*types.Var)
	}
	r.dropTypeQualifier(field.Type)
	r.edits = append(r.edits, edit{r.offset(field.Pos()), r.offset(field.End()), text})
	r.uses++
	if af.req != nil {
		funcs[af.req] = af
		r.rewriteRequestUses(body, af)
	}
	if mutating >= 0 {
		res := ft.Results.List[mutating]
		r.dropTypeQualifier(res.Type)
		r.edits = append(r.edits, edit{r.offset(res.Type.Pos()), r.offset(res.Type.End()), meta + ".Object"})
		r.rewriteMutatingReturns(body, mutating)
	}
}

// rewriteRequestUses rewrites the uses of a rewritten function's request in its body.
func (r *fileRewriter) rewriteRequestUses(body *ast.BlockStmt, af *admissionFunc) {
	r.rewriteCopiedRequestUses(body, af)
	handled := make(map[*ast.Ident]bool)
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			fn, _ := typeutil.Callee(r.info, x).(*types.Func)
			for i, arg := range x.Args {
				id, ok := r.isRequest(arg, af)
				if !ok {
					continue
				}
				handled[id] = true
				if fn != nil && r.rewritesAdmission(fn) && r.isAdmissionRequest(r.paramType(fn, i)) {
					r.replaceRequestUse(id, id.Name+", "+af.object+", "+af.oldObject, "app.AdmissionRequest")
				} else {
					r.addTodo(x.Pos(), "app.AdmissionRequest", noteAdmissionCall)
				}
			}
		case *ast.SelectorExpr:
			r.markObjectMethod(x, af)
			if id, ok := r.isRequest(x.X, af); ok {
				handled[id] = true
				r.rewriteRequestField(x, id, af)
				return false
			}
			if c, ok := r.info.Uses[x.Sel].(*types.Const); ok && c.Pkg() != nil && c.Pkg().Path() == appSDKPath+"/resource" {
				if op, ok := admissionOperations[c.Name()]; ok {
					r.dropTypeQualifier(x)
					r.replaceRequestUse(x, r.ensureImport(v3Path+"/genproto/v3/plugin")+".AdmissionReviewRequest_"+op, "resource."+c.Name())
					return false
				}
				if strings.HasPrefix(c.Name(), "AdmissionAction") {
					r.addTodo(x.Pos(), "resource."+c.Name(), noteAdmissionAction)
				}
			}
		case *ast.Ident:
			if r.info.Uses[x] == af.req && !handled[x] {
				r.addTodo(x.Pos(), "app.AdmissionRequest", noteAdmissionField)
			}
		}
		return true
	})
}

// rewriteCopiedRequestUses rewrites the request's uses in the text that another pass writes
// within body, such as req.Object.GetName() for meta.Name where meta := req.Object.GetStaticMetadata().
func (r *fileRewriter) rewriteCopiedRequestUses(body *ast.BlockStmt, af *admissionFunc) {
	start, end := r.offset(body.Pos()), r.offset(body.End())
	for i, e := range r.edits {
		if e.text != "" && e.start >= start && e.end <= end {
			r.edits[i].text = replaceRequestUses(e.text, af.req.Name(), af)
		}
	}
}

// rewriteRequestField rewrites a read of a field of the request id: req.Object, req.Action and
// so on. Other fields are marked.
func (r *fileRewriter) rewriteRequestField(x *ast.SelectorExpr, id *ast.Ident, af *admissionFunc) {
	switch x.Sel.Name {
	case "Object":
		r.replaceRequestUse(x, af.object, "app.AdmissionRequest")
	case "OldObject":
		r.replaceRequestUse(x, af.oldObject, "app.AdmissionRequest")
	case "Action":
		r.replaceRequestUse(x, id.Name+".GetOperation()", "app.AdmissionRequest")
	case "Kind", "Group", "Version":
		r.replaceRequestUse(x, id.Name+".GetKind().Get"+x.Sel.Name+"()", "app.AdmissionRequest")
	case "UserInfo":
		r.addTodo(x.Pos(), "app.AdmissionRequest.UserInfo", noteAdmissionUser)
	default:
		r.addTodo(x.Pos(), "app.AdmissionRequest."+x.Sel.Name, noteAdmissionField)
	}
}

// markObjectMethod marks a call of a method of app-sdk's resource.Object on req.Object or
// req.OldObject that metav1.Object does not have, such as GetSpec, unless another pass rewrites it.
func (r *fileRewriter) markObjectMethod(x *ast.SelectorExpr, af *admissionFunc) {
	sel, ok := ast.Unparen(x.X).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Object" && sel.Sel.Name != "OldObject" || metaObjectMethods[x.Sel.Name] {
		return
	}
	if _, ok := r.isRequest(sel.X, af); !ok || r.edited(r.offset(x.Pos()), r.offset(x.End())) {
		return
	}
	if _, isMethod := r.info.Uses[x.Sel].(*types.Func); isMethod {
		r.addTodo(x.Pos(), "app.AdmissionRequest.Object."+x.Sel.Name, noteAdmissionObject)
	}
}

// isRequest reports whether e is the rewritten function's request.
func (r *fileRewriter) isRequest(e ast.Expr, af *admissionFunc) (*ast.Ident, bool) {
	id, ok := ast.Unparen(e).(*ast.Ident)
	return id, ok && r.info.Uses[id] == af.req
}

// replaceRequestUse replaces n, a use of the request, with text. It marks n, named name, where
// another pass changes part of it.
func (r *fileRewriter) replaceRequestUse(n ast.Node, text, name string) {
	start, end := r.offset(n.Pos()), r.offset(n.End())
	if r.covered(start, end) {
		// In an edit of another pass: rewriteCopiedRequestUses rewrote its text, or it deletes the
		// use, as for meta := req.Object.GetStaticMetadata().
		return
	}
	if r.edited(start, end) {
		r.addTodo(n.Pos(), name, noteAdmissionField)
		return
	}
	r.edits = append(r.edits, edit{start, end, text})
	r.uses++
}

// rewriteMutatingReturns rewrites the results at index i of the returns of a mutator's body,
// not of the function literals in it: &MutatingResponse{UpdatedObject: x} becomes x, and nil
// stays. Other results are marked.
func (r *fileRewriter) rewriteMutatingReturns(body *ast.BlockStmt, i int) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if len(x.Results) != 2 {
				if len(x.Results) > 0 {
					r.addTodo(x.Pos(), "app.MutatingResponse", noteAdmissionReturn)
				}
				return false
			}
			res := ast.Unparen(x.Results[i])
			if id, ok := res.(*ast.Ident); ok && isNil(r.info, id) {
				return false
			}
			text, ok := r.updatedObject(res)
			if !ok {
				r.addTodo(x.Pos(), "app.MutatingResponse", noteAdmissionReturn)
				return false
			}
			r.dropTypeQualifier(res)
			r.edits = append(r.edits, edit{r.offset(res.Pos()), r.offset(res.End()), text})
			r.uses++
			return false
		}
		return true
	})
}

// updatedObject returns the object of &MutatingResponse{UpdatedObject: x}, with the edits made in
// it, or nil for &MutatingResponse{}.
func (r *fileRewriter) updatedObject(e ast.Expr) (string, bool) {
	u, ok := e.(*ast.UnaryExpr)
	if !ok || u.Op != token.AND {
		return "", false
	}
	lit, ok := u.X.(*ast.CompositeLit)
	if !ok || !r.isMutatingResponse(types.NewPointer(r.info.TypeOf(lit))) {
		return "", false
	}
	switch len(lit.Elts) {
	case 0:
		return "nil", true
	case 1:
		kv, ok := lit.Elts[0].(*ast.KeyValueExpr)
		if key, isID := kv.Key.(*ast.Ident); ok && isID && key.Name == "UpdatedObject" {
			return r.textOf(kv.Value), true
		}
	}
	return "", false
}

// dropTypeQualifier counts out the import that the qualified type name in t uses, such as the app
// of *app.AdmissionRequest.
func (r *fileRewriter) dropTypeQualifier(t ast.Expr) {
	ast.Inspect(t, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			r.dropQualifier(sel)
			return false
		}
		return true
	})
}

// replaceRequestUses rewrites req.Object, req.OldObject and req.Action in text, Go source that
// another pass wrote, for a rewritten function whose request is named name.
func replaceRequestUses(text, name string, af *admissionFunc) string {
	for field, with := range map[string]string{"Object": af.object, "OldObject": af.oldObject, "Action": name + ".GetOperation()"} {
		re := regexp.MustCompile(`(^|[^\w.])` + regexp.QuoteMeta(name+"."+field) + `\b`)
		text = re.ReplaceAllString(text, "${1}"+with)
	}
	return text
}

// covered reports whether an edit of another pass replaces the source between start and end.
func (r *fileRewriter) covered(start, end int) bool {
	for _, e := range r.edits {
		if e.start <= start && end <= e.end && (e.start < start || end < e.end) {
			return true
		}
	}
	return false
}

// edited reports whether an edit of another pass changes source between start and end.
func (r *fileRewriter) edited(start, end int) bool {
	for _, e := range r.edits {
		if e.start < end && start < e.end || e.start == e.end && e.start > start && e.start < end {
			return true
		}
	}
	return false
}

// isAdmissionRequest reports whether t is app-sdk's *resource.AdmissionRequest or
// *app.AdmissionRequest, which app defines from it.
func (r *fileRewriter) isAdmissionRequest(t types.Type) bool {
	return isAppSDKPointer(t, "AdmissionRequest")
}

func (r *fileRewriter) isMutatingResponse(t types.Type) bool {
	return isAppSDKPointer(t, "MutatingResponse")
}

func isAppSDKPointer(t types.Type, name string) bool {
	if t == nil {
		return false
	}
	p, ok := types.Unalias(t).(*types.Pointer)
	if !ok {
		return false
	}
	n, ok := types.Unalias(p.Elem()).(*types.Named)
	if !ok || n.Obj().Pkg() == nil || n.Obj().Name() != name {
		return false
	}
	pkg := n.Obj().Pkg().Path()
	return pkg == appSDKPath+"/resource" || pkg == appSDKPath+"/app"
}

// rewritesAdmission reports whether rewriteAdmissionFuncs rewrites fn, a function or method that
// the main module declares with a body and that takes app-sdk's admission request.
func (r *fileRewriter) rewritesAdmission(fn *types.Func) bool {
	if _, ok := r.sh.funcs[fn.Origin()]; !ok {
		return false
	}
	n := 0
	for p := range fn.Signature().Params().Variables() {
		if r.isAdmissionRequest(p.Type()) {
			n++
		}
	}
	return n == 1
}

// paramType returns the type of fn's i-th parameter, or nil.
func (r *fileRewriter) paramType(fn *types.Func, i int) types.Type {
	params := fn.Signature().Params()
	if i >= params.Len() {
		return nil
	}
	return params.At(i).Type()
}

// identNames returns the names of the identifiers in n.
func identNames(n ast.Node) map[string]bool {
	names := make(map[string]bool)
	ast.Inspect(n, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			names[id.Name] = true
		}
		return true
	})
	return names
}

// freeLocal returns base, or base with a number, that is not in used, and adds it.
func freeLocal(used map[string]bool, base string) string {
	name := base
	for i := 2; used[name]; i++ {
		name = base + strconv.Itoa(i)
	}
	used[name] = true
	return name
}

// admissionHookEntry is a kind version whose validator or mutator the AdmissionReview method
// that rewriteAppWiring writes calls.
type admissionHookEntry struct {
	kind                       string // the kind's expression
	mutate, validate           string // the functions' expressions, or ""
	mutateOps, validateOps     []string
	mutateField, validateField ast.Expr // the app-sdk values they replace
}

// admissionHook returns the function that rewriteAdmissionFuncs rewrites for an app-sdk validator
// or mutator value of a managed kind: the function of a simple.Validator{ValidateFunc: f} or
// simple.Mutator{MutateFunc: f}, or the Validate or Mutate method of a value of the module's
// type. It returns false for other values.
func (r *fileRewriter) admissionHook(val ast.Expr, mutate bool) (string, bool) {
	field, method := "ValidateFunc", "Validate"
	if mutate {
		field, method = "MutateFunc", "Mutate"
	}
	target := ast.Unparen(val)
	if u, ok := target.(*ast.UnaryExpr); ok && u.Op == token.AND {
		target = ast.Unparen(u.X)
	}
	if lit, ok := target.(*ast.CompositeLit); ok && r.isSimple(lit.Type) {
		if len(lit.Elts) != 1 {
			return "", false
		}
		kv, ok := lit.Elts[0].(*ast.KeyValueExpr)
		if key, isID := kv.Key.(*ast.Ident); !ok || !isID || key.Name != field {
			return "", false
		}
		f := ast.Unparen(kv.Value)
		if _, ok := f.(*ast.FuncLit); ok {
			return r.textOf(f), r.admissionShape(r.info.TypeOf(f), mutate)
		}
		var id *ast.Ident
		switch e := f.(type) {
		case *ast.Ident:
			id = e
		case *ast.SelectorExpr:
			id = e.Sel
		default:
			return "", false
		}
		fn, ok := r.info.Uses[id].(*types.Func)
		if !ok || !r.rewritesAdmission(fn) {
			return "", false
		}
		return r.textOf(f), r.admissionShape(fn.Type(), mutate)
	}
	t := r.info.TypeOf(val)
	if t == nil {
		return "", false
	}
	obj, _, _ := types.LookupFieldOrMethod(t, true, namedPkg(t), method)
	fn, ok := obj.(*types.Func)
	if !ok || !r.rewritesAdmission(fn) {
		return "", false
	}
	return r.textOf(val) + "." + method, r.admissionShape(fn.Type(), mutate)
}

// unusedAdmission returns the text of an app-sdk validator or mutator value kept, unused, in
// _ = []any{…}: the function of a simple.Validator{ValidateFunc: f} or simple.Mutator{MutateFunc: f},
// whose type rewriteAdmissionFuncs may change, or the value.
func (r *fileRewriter) unusedAdmission(val ast.Expr) string {
	target := ast.Unparen(val)
	if u, ok := target.(*ast.UnaryExpr); ok && u.Op == token.AND {
		target = ast.Unparen(u.X)
	}
	if lit, ok := target.(*ast.CompositeLit); ok && r.isSimple(lit.Type) && len(lit.Elts) == 1 {
		if kv, ok := lit.Elts[0].(*ast.KeyValueExpr); ok {
			if key, ok := kv.Key.(*ast.Ident); ok && (key.Name == "ValidateFunc" || key.Name == "MutateFunc") {
				return r.textOf(kv.Value)
			}
		}
	}
	return r.textOf(val)
}

// admissionShape reports whether t is app-sdk's validating (or mutating) function type:
// func(context.Context, *AdmissionRequest) error, or (*MutatingResponse, error).
func (r *fileRewriter) admissionShape(t types.Type, mutate bool) bool {
	sig, ok := t.(*types.Signature)
	if !ok || sig.Params().Len() != 2 || !r.isAdmissionRequest(sig.Params().At(1).Type()) {
		return false
	}
	if mutate {
		return sig.Results().Len() == 2 && r.isMutatingResponse(sig.Results().At(0).Type())
	}
	return sig.Results().Len() == 1
}

// pluginOperations returns v3's operations for which hook calls the plugin in version: its
// operations if its handler for version has engine "plugin". "*" is every operation; a mutation
// does not run on DELETE, and v3 has no CONNECT.
func pluginOperations(hooks []sdkmanifest.AdmissionHook, version string, mutate bool) []string {
	var ops []string
	add := func(op string) {
		if !slices.Contains(ops, op) && (!mutate || op != "OPERATION_DELETE") {
			ops = append(ops, op)
		}
	}
	for _, h := range hooks {
		if handler, ok := h.Handler(version); !ok || handler.Engine != "plugin" {
			continue
		}
		for _, op := range h.Operations {
			switch op {
			case sdkmanifest.AdmissionOperationAny:
				add("OPERATION_CREATE")
				add("OPERATION_UPDATE")
				add("OPERATION_DELETE")
			case sdkmanifest.AdmissionOperationCreate, sdkmanifest.AdmissionOperationUpdate, sdkmanifest.AdmissionOperationDelete:
				add("OPERATION_" + string(op))
			}
		}
	}
	slices.Sort(ops)
	return ops
}

// admissionHookFor returns the entry for an app-sdk managed kind's validator and mutator that the
// CUE declares as plugin hooks, and whether either is wired.
func (r *fileRewriter) admissionHookFor(kind, validator, mutator ast.Expr) (admissionHookEntry, bool) {
	e := admissionHookEntry{kind: r.textOf(kind)}
	call, ok := ast.Unparen(kind).(*ast.CallExpr)
	if !ok || r.groups == nil {
		return e, false
	}
	fn := typeutil.Callee(r.info, call)
	if fn == nil || fn.Pkg() == nil {
		return e, false
	}
	group, k, ok := r.groups.kindOf(fn.Pkg().Path(), fn.Name())
	version := r.groups.version[fn.Pkg().Path()]
	if !ok || version == "" {
		return e, false
	}
	hooks := r.groups.hooks[group][k]
	if mutator != nil && hooks.Mutation != nil {
		if ops := pluginOperations([]sdkmanifest.AdmissionHook{*hooks.Mutation}, version, true); len(ops) > 0 {
			if f, ok := r.admissionHook(mutator, true); ok {
				e.mutate, e.mutateOps, e.mutateField = f, ops, mutator
			}
		}
	}
	if validator != nil {
		if ops := pluginOperations(hooks.Validation, version, false); len(ops) > 0 {
			if f, ok := r.admissionHook(validator, false); ok {
				e.validate, e.validateOps, e.validateField = f, ops, validator
			}
		}
	}
	return e, e.mutate != "" || e.validate != ""
}

// admissionReview returns the AdmissionReview handler for the entries, and writes the type that
// serves it at the end of this file if no file of the package has yet.
func (r *fileRewriter) admissionReview(entries []admissionHookEntry) string {
	proto := r.ensureImport(v3Path + "/genproto/v3/plugin")
	op := func(ops []string) string {
		var b strings.Builder
		b.WriteString("[]" + proto + ".AdmissionReviewRequest_Operation{")
		for i, o := range ops {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(proto + ".AdmissionReviewRequest_" + o)
		}
		b.WriteString("}")
		return b.String()
	}
	name := r.admissionType(proto)
	var b strings.Builder
	b.WriteString(name + "{\n")
	for _, e := range entries {
		b.WriteString("{\nkind: " + e.kind + ",\n")
		if e.mutate != "" {
			b.WriteString("mutate: " + e.mutate + ",\nmutateOperations: " + op(e.mutateOps) + ",\n")
		}
		if e.validate != "" {
			b.WriteString("validate: " + e.validate + ",\nvalidateOperations: " + op(e.validateOps) + ",\n")
		}
		b.WriteString("},\n")
	}
	b.WriteString("}")
	return b.String()
}

// admissionType returns the name of the type that serves the app's admission hooks, and writes
// it at the end of this file if no file of the package has yet.
func (r *fileRewriter) admissionType(proto string) string {
	key := r.pkgPath + "\x00admission"
	h := r.sh.helpers[key]
	if h == nil {
		scope := r.info.Scopes[r.file].Parent()
		taken := func(name string) bool { return scope.Lookup(name) != nil || r.helperNameTaken(name) }
		name := "admissionHook"
		for i := 2; taken(name) || taken(name+"s"); i++ {
			name = "admissionHook" + strconv.Itoa(i)
		}
		h = &foreignHelper{name: name + "s"}
		r.sh.helpers[key] = h
	}
	if h.written {
		return h.name
	}
	h.written = true
	ctx := r.ensureImport("context")
	fmtq := r.ensureImport("fmt")
	jsonq := r.ensureImport("encoding/json/v2")
	httpq := r.ensureImport("net/http")
	slicesq := r.ensureImport("slices")
	meta := r.ensureImport(metav1Path)
	rs := r.ensureImport(v3Path + "/resource")
	hook := strings.TrimSuffix(h.name, "s")
	fnArgs := "(" + ctx + ".Context, *" + proto + ".AdmissionReviewRequest, " + meta + ".Object, " + meta + ".Object)"
	ops := "[]" + proto + ".AdmissionReviewRequest_Operation"
	r.edits = append(r.edits, edit{len(r.data), len(r.data), "\n// " + hook + " is the admission of one kind version, whose hooks plugin.cue declares with engine \"plugin\".\n" +
		"type " + hook + " struct {\n" +
		"kind " + rs + ".Kind\n" +
		"// mutate runs first, for mutateOperations. It returns the mutated object, or nil to keep it.\n" +
		"mutate func" + fnArgs + " (" + meta + ".Object, error)\n" +
		"mutateOperations " + ops + "\n" +
		"validate func" + fnArgs + " error\n" +
		"validateOperations " + ops + "\n" +
		"}\n\n" +
		"// " + h.name + " serves the app's admission hooks for Handlers.Admission. Grafana calls the plugin once for\n" +
		"// a request, for both its mutation and its validation.\n" +
		"type " + h.name + " []" + hook + "\n\n" +
		"// AdmissionReview decodes the object and old object into the kind's type, mutates the object\n" +
		"// and validates it. An error of a hook denies the request.\n" +
		"func (hooks " + h.name + ") AdmissionReview(ctx " + ctx + ".Context, req *" + proto + ".AdmissionReviewRequest) (*" + proto + ".AdmissionReviewResponse, error) {\n" +
		"k := req.GetKind()\n" +
		"for _, h := range hooks {\n" +
		"if h.kind.Group != k.GetGroup() || h.kind.Version != k.GetVersion() || h.kind.Kind != k.GetKind() {\ncontinue\n}\n" +
		"object, err := h.decode(req.GetObjectBytes())\n" +
		"if err != nil {\nreturn nil, " + fmtq + ".Errorf(\"object: %w\", err)\n}\n" +
		"oldObject, err := h.decode(req.GetOldObjectBytes())\n" +
		"if err != nil {\nreturn nil, " + fmtq + ".Errorf(\"old object: %w\", err)\n}\n" +
		"rsp := " + proto + ".AdmissionReviewResponse_builder{Allowed: new(true)}.Build()\n" +
		"if h.mutate != nil && " + slicesq + ".Contains(h.mutateOperations, req.GetOperation()) {\n" +
		"mutated, err := h.mutate(ctx, req, object, oldObject)\n" +
		"if err != nil {\nreturn hooks.deny(err), nil\n}\n" +
		"if mutated != nil {\n" +
		"raw, err := " + jsonq + ".Marshal(mutated)\n" +
		"if err != nil {\nreturn nil, err\n}\n" +
		"rsp.SetObjectBytes(raw)\n" +
		"object = mutated\n" +
		"}\n}\n" +
		"if h.validate != nil && " + slicesq + ".Contains(h.validateOperations, req.GetOperation()) {\n" +
		"if err := h.validate(ctx, req, object, oldObject); err != nil {\nreturn hooks.deny(err), nil\n}\n" +
		"}\n" +
		"return rsp, nil\n" +
		"}\n" +
		"return nil, " + fmtq + ".Errorf(\"no admission hooks for %s/%s %s\", k.GetGroup(), k.GetVersion(), k.GetKind())\n" +
		"}\n\n" +
		"// deny denies a request with err.\n" +
		"func (" + h.name + ") deny(err error) *" + proto + ".AdmissionReviewResponse {\n" +
		"return " + proto + ".AdmissionReviewResponse_builder{Allowed: new(false), Error: " + proto + ".StatusResult_builder{\n" +
		"Status: new(\"Failure\"), Reason: new(\"BadRequest\"), Message: new(err.Error()), Code: new(int32(" + httpq + ".StatusBadRequest)),\n" +
		"}.Build()}.Build()\n" +
		"}\n\n" +
		"// decode decodes raw into the kind's type, or returns nil if raw is empty.\n" +
		"func (h " + hook + ") decode(raw []byte) (" + meta + ".Object, error) {\n" +
		"if len(raw) == 0 {\nreturn nil, nil\n}\n" +
		"obj := h.kind.NewObject()\n" +
		"if err := " + jsonq + ".Unmarshal(raw, obj); err != nil {\nreturn nil, err\n}\n" +
		"m, ok := obj.(" + meta + ".Object)\n" +
		"if !ok {\nreturn nil, " + fmtq + ".Errorf(\"%T has no object metadata\", obj)\n}\n" +
		"return m, nil\n" +
		"}\n"})
	return h.name
}
