package migrate

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/tools/go/packages"
)

const (
	appSDKSimpleApp = appSDKPath + "/simple.App"

	noteRunnerHealth = "migrate wrote it to return nil. Report whether the runner works: `plugin.Run` calls it for /healthz " +
		"while `Run` runs."
	noteRunnerTarget = "Declare this target in the plugin manifest's runnables (`runnable` in plugin.cue): `plugin.Run` rejects a " +
		"runner whose target the manifest does not declare."
)

// runner is a type of the module that an app-sdk app runs with AddRunnable. migrate adds the
// methods it lacks to be a plugin.Runnable, and declares its target in plugin.cue.
type runner struct {
	obj    *types.TypeName
	run    *types.Func // its Run method, which the new methods follow
	pkg    string      // the name of its package
	target string
	// addTarget and addHealth say which methods migrate adds.
	addTarget, addHealth bool
}

// description is the runner's description in plugin.cue.
func (rn *runner) description() string {
	return "Runs " + rn.pkg + "." + rn.obj.Name() + "."
}

// findRunners returns the runners of the module's app-sdk apps: the types of the values given
// to simple.App's AddRunnable whose Run method the module declares, with the signature
// plugin.Runnable has. A type given more than once keeps its note, since each target names one
// runner. So does one whose Target or HealthCheck method does not match plugin.Runnable's, or
// whose Target does not return a constant.
func findRunners(pkgs []*packages.Package) []*runner {
	decls := make(map[types.Object]funcSource)
	eachModuleFile(pkgs, func(pkg *packages.Package, file *ast.File) {
		for _, d := range file.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv != nil {
				if obj := pkg.TypesInfo.Defs[fd.Name]; obj != nil {
					decls[obj] = funcSource{fd, pkg.TypesInfo}
				}
			}
		}
	})
	var runners []*runner
	seen := make(map[*types.TypeName]int)
	// A package and its test variant share files: count each call once.
	calls := make(map[token.Position]bool)
	eachModuleFile(pkgs, func(pkg *packages.Package, file *ast.File) {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !addsRunnable(pkg.TypesInfo, call) || calls[pkg.Fset.Position(call.Pos())] {
				return true
			}
			calls[pkg.Fset.Position(call.Pos())] = true
			if rn := newRunner(pkg.TypesInfo.TypeOf(call.Args[0]), decls); rn != nil {
				if seen[rn.obj]++; seen[rn.obj] == 1 {
					runners = append(runners, rn)
				}
			}
			return true
		})
	})
	// migrate names the other targets after those that runners declare.
	keep := make(map[*runner]bool)
	taken := make(map[string]bool)
	for _, add := range []bool{false, true} {
		for _, rn := range runners {
			if seen[rn.obj] > 1 || rn.addTarget != add || (!add && taken[rn.target]) {
				continue
			}
			if add {
				rn.target = runnerTarget(rn.obj.Name(), rn.pkg, taken)
			}
			taken[rn.target] = true
			keep[rn] = true
		}
	}
	return slices.DeleteFunc(runners, func(rn *runner) bool { return !keep[rn] })
}

// eachModuleFile calls f for each file of the main module's packages that Rewrite rewrites:
// not generated, and not rewritten before.
func eachModuleFile(pkgs []*packages.Package, f func(*packages.Package, *ast.File)) {
	for _, pkg := range pkgs {
		if pkg.Module == nil || !pkg.Module.Main || pkg.TypesInfo == nil {
			continue
		}
		gen := generatedFiles(pkg)
		for _, file := range pkg.Syntax {
			if !gen[file] && !rewrittenBefore(file) {
				f(pkg, file)
			}
		}
	}
}

// addsRunnable reports whether call is simple.App's AddRunnable.
func addsRunnable(info *types.Info, call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "AddRunnable" || len(call.Args) != 1 {
		return false
	}
	s, ok := info.Selections[sel]
	if !ok {
		return false
	}
	p, name, ok := namedType(s.Recv())
	return ok && p+"."+name == appSDKSimpleApp
}

// newRunner returns the runner for a value of type t given to AddRunnable, or nil if migrate
// cannot complete t as a plugin.Runnable.
func newRunner(t types.Type, decls map[types.Object]funcSource) *runner {
	if t == nil {
		return nil
	}
	base := t
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		base = p.Elem()
	}
	named, ok := types.Unalias(base).(*types.Named)
	if !ok || named.TypeParams().Len() > 0 || named.Obj().Pkg() == nil {
		return nil
	}
	if _, isIface := named.Underlying().(*types.Interface); isIface {
		return nil
	}
	pkg := named.Obj().Pkg()
	method := func(name string) (*types.Func, bool) {
		obj, index, _ := types.LookupFieldOrMethod(t, true, pkg, name)
		fn, ok := obj.(*types.Func)
		return fn, ok && len(index) == 1
	}
	run, ok := method("Run")
	if _, declared := decls[run]; !ok || !declared || !takesContext(run.Signature(), types.Universe.Lookup("error").Type()) {
		return nil
	}
	rn := &runner{obj: named.Obj(), run: run, pkg: pkg.Name()}
	if target, has := method("Target"); target != nil || has {
		src, declared := decls[target]
		if !has || !declared {
			return nil
		}
		lit, ok := constantTarget(src)
		if !ok {
			return nil
		}
		rn.target = lit
	} else {
		rn.addTarget = true
	}
	if health, has := method("HealthCheck"); health != nil || has {
		if !has || !takesContext(health.Signature(), types.Universe.Lookup("error").Type()) {
			return nil
		}
	} else {
		rn.addHealth = true
	}
	if !rn.addTarget && !rn.addHealth {
		return nil // a plugin.Runnable already
	}
	return rn
}

// takesContext reports whether sig is func(context.Context) result.
func takesContext(sig *types.Signature, result types.Type) bool {
	if sig.Params().Len() != 1 || sig.Results().Len() != 1 || sig.Variadic() {
		return false
	}
	p, name, ok := namedType(sig.Params().At(0).Type())
	return ok && p+"."+name == "context.Context" && types.Identical(sig.Results().At(0).Type(), result)
}

// constantTarget returns the string that a Target method returns, if it is func() string and
// returns one constant.
func constantTarget(src funcSource) (string, bool) {
	sig, ok := src.info.Defs[src.decl.Name].Type().(*types.Signature)
	if !ok || sig.Params().Len() != 0 || sig.Results().Len() != 1 ||
		!types.Identical(sig.Results().At(0).Type(), types.Typ[types.String]) || len(src.decl.Body.List) != 1 {
		return "", false
	}
	ret, ok := src.decl.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return "", false
	}
	if tv := src.info.Types[ret.Results[0]]; tv.Value != nil && tv.Value.Kind() == constant.String {
		return constant.StringVal(tv.Value), true
	}
	return "", false
}

// rewrittenBefore reports whether file has a TODO(v3) note, which Rewrite leaves as it is.
func rewrittenBefore(file *ast.File) bool {
	for _, g := range file.Comments {
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, todoMarker) {
				return true
			}
		}
	}
	return false
}

// runnerTarget returns a target for the runner type name of package pkg that is not taken: its
// name in lower case with hyphens between the words, without a last word "runner" or
// "runnable", or the package's name if that leaves none. Targets have at most 15 letters,
// digits or hyphens, and start and end with a letter or digit.
func runnerTarget(name, pkg string, taken map[string]bool) string {
	words := splitWords(name)
	if n := len(words); n > 0 && (words[n-1] == "runner" || words[n-1] == "runnable") {
		words = words[:n-1]
	}
	if len(words) == 0 {
		words = splitWords(pkg)
	}
	target := strings.Join(words, "-")
	if len(target) > 15 {
		target = target[:15]
		if i := strings.LastIndexByte(target, '-'); i > 0 {
			target = target[:i]
		}
	}
	target = strings.Trim(target, "-")
	if target == "" || target == "all" || target == "none" { // the launch targets
		target = "runner"
	}
	base := target
	for n := 2; taken[target]; n++ {
		suffix := "-" + strconv.Itoa(n)
		target = strings.TrimRight(base[:min(len(base), 15-len(suffix))], "-") + suffix
	}
	return target
}

// splitWords splits a Go name into lower-case words of letters and digits: apiTestJob and
// APITestJob into api, test and job.
func splitWords(name string) []string {
	var words []string
	var word []rune
	rs := []rune(name)
	for i, c := range rs {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) || c > unicode.MaxASCII {
			if len(word) > 0 {
				words = append(words, string(word))
				word = nil
			}
			continue
		}
		if unicode.IsUpper(c) && len(word) > 0 {
			prev := rs[i-1]
			next := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || next {
				words = append(words, string(word))
				word = nil
			}
		}
		word = append(word, unicode.ToLower(c))
	}
	if len(word) > 0 {
		words = append(words, string(word))
	}
	return words
}

// completeRunners adds the methods that the runners declared in the file lack to be a
// plugin.Runnable, after their Run method.
func (r *fileRewriter) completeRunners() {
	for _, d := range r.file.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv == nil || len(fd.Recv.List) != 1 {
			continue
		}
		rn := r.sh.runners[r.info.Defs[fd.Name]]
		if rn == nil {
			continue
		}
		recv := r.textOf(fd.Recv.List[0].Type)
		var b strings.Builder
		if rn.addTarget {
			b.WriteString("\n\n")
			if !r.sh.runnablesDeclared {
				b.WriteString(todoMarker + "`Target`: " + noteRunnerTarget + "\n\n")
				r.marked++
			}
			b.WriteString("// Target names the runner in the plugin manifest's runnables.\n")
			b.WriteString("func (" + recv + ") Target() string { return " + strconv.Quote(rn.target) + " }")
		}
		if rn.addHealth {
			ctx := r.ensureImport("context")
			b.WriteString("\n\n" + todoMarker + "`HealthCheck`: " + noteRunnerHealth + "\n\n")
			b.WriteString("// HealthCheck reports whether the runner is healthy.\n")
			b.WriteString("func (" + recv + ") HealthCheck(" + ctx + ".Context) error { return nil }")
			r.marked++
		}
		at := r.offset(fd.End())
		r.edits = append(r.edits, edit{at, at, b.String()})
		r.uses++
	}
}

// completed reports whether migrate completes the runner given to AddRunnable as arg.
func (r *fileRewriter) completed(arg ast.Expr) bool {
	t := r.info.TypeOf(arg)
	if t == nil {
		return false
	}
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}
	for _, rn := range r.sh.runners {
		if rn.obj == named.Obj() {
			return true
		}
	}
	return false
}
