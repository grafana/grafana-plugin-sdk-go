package migrate

import (
	"fmt"
	"go/ast"
	"go/types"
	"regexp"
	"strings"
)

// fromGenerator matches the client constructors grafana-app-sdk generates for each kind and for
// custom routes, which v3 generates as New<X>ClientFromRegistry.
var fromGenerator = regexp.MustCompile(`^New(\w+)ClientFromGenerator$`)

const (
	noteFromRegistry = "The v3 generator names the constructor `…ClientFromRegistry`, and it takes a `*resourceclient.ClientRegistry`: " +
		"build one with `resourceclient.NewClientRegistry` on the client from `grafanaclient.New`."
	noteLocalManifest = "The v3 generator writes `PluginManifest()`, a `manifest.PluginManifest` with the plugin ID and every API group. " +
		"Use it for `RunOpts.Manifest`; there is no remote manifest. To read the group that `LocalManifest().ManifestData` held, " +
		"find it in `APIs` by `Group`: the settings group, named by the plugin ID, comes first."
	noteAssociator = "v3 generates no Go type associators: clients use the generated kinds and route types directly."
	noteCodec      = "v3 generates no codecs: objects are JSON."
	noteSchema     = "v3 generates no Schema: the kind function returns a `resource.Kind`, with the group, version, resource and scope as fields."
	// noteNotGenerated takes the v3 package that replaces the app-sdk package of the name.
	noteNotGenerated = "v3 generates one package per API group and version, %s, and it has no name for this one. " +
		"Status fields that app-sdk added to every kind, such as `operatorStates`, are generated only for kinds with `operatorState: true`."
)

// generatedNames renames and marks the uses of names in the plugin's generated packages, under
// prefix, that the v3 generator writes differently, in a file of package pkgPath. The generated
// packages themselves are regenerated, so only the plugin's own code changes here.
func (r *fileRewriter) generatedNames(pkgPath, prefix string) {
	if prefix == "" || pkgPath == prefix || strings.HasPrefix(pkgPath, prefix+"/") {
		return
	}
	// A constructor that is given a variable that becomes a registry needs no note.
	quiet := make(map[*ast.SelectorExpr]bool)
	ast.Inspect(r.file, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && len(call.Args) > 0 {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && (r.registry[r.argVar(call.Args[0])] || r.redirectedArg(call.Args[0])) {
				quiet[sel] = true
			}
		}
		return true
	})
	ast.Inspect(r.file, func(n ast.Node) bool {
		x, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		obj := r.info.Uses[x.Sel]
		if obj == nil || obj.Pkg() == nil {
			return true
		}
		if p := obj.Pkg().Path(); p != prefix && !strings.HasPrefix(p, prefix+"/") {
			return true
		}
		name := obj.Pkg().Name() + "." + obj.Name()
		if id, ok := x.X.(*ast.Ident); ok {
			name = id.Name + "." + obj.Name() // as the file writes it
		}
		_, isFunc := obj.(*types.Func)
		written := r.renameGenerated(x, obj, name, isFunc)
		switch {
		case isFunc && fromGenerator.MatchString(obj.Name()):
			if !quiet[x] {
				r.addTodo(x.Sel.Pos(), name, noteFromRegistry)
			}
		case obj.Name() == "Schema" && written:
			r.addTodo(x.Sel.Pos(), name, noteSchema)
		case isFunc && (obj.Name() == "LocalManifest" || obj.Name() == "RemoteManifest"):
			r.addTodo(x.Sel.Pos(), name, noteLocalManifest)
		case strings.HasSuffix(obj.Name(), "Associator"):
			r.addTodo(x.Sel.Pos(), name, noteAssociator)
		case strings.HasSuffix(obj.Name(), "JSONCodec"):
			r.addTodo(x.Sel.Pos(), name, noteCodec)
		}
		return true
	})
}

// redirectedArg reports whether e is a use of a generator that now names a registry.
func (r *fileRewriter) redirectedArg(e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	return ok && r.redirected[id]
}

// argVar returns the variable or field an argument names, or nil.
func (r *fileRewriter) argVar(e ast.Expr) types.Object {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		return r.info.Uses[e]
	case *ast.SelectorExpr:
		return r.info.Uses[e.Sel]
	}
	return nil
}

// qualified reports whether x names a package member, as in todov2.Spec, and not a field or
// method, as in obj.Spec.
func (r *fileRewriter) qualified(x *ast.SelectorExpr) bool {
	id, ok := x.X.(*ast.Ident)
	if !ok {
		return false
	}
	_, isPkg := r.info.Uses[id].(*types.PkgName)
	return isPkg
}

// renameGenerated renames x, a use of obj from a generated package, to the name v3 writes:
// client constructors take a registry, and a name from app-sdk's package per kind moves to the
// package per group, with the kind's prefix where v3 adds it. It marks a name v3 does not
// write, and reports whether the name moved to a package per group.
func (r *fileRewriter) renameGenerated(x *ast.SelectorExpr, obj types.Object, name string, isFunc bool) bool {
	to := obj.Name()
	if isFunc && fromGenerator.MatchString(to) {
		to = fromGenerator.ReplaceAllString(to, "New${1}ClientFromRegistry")
	}
	var written bool
	if r.groups != nil && r.qualified(x) {
		to, written = r.groups.rename(obj.Pkg().Path(), to)
		if !written && !strings.HasSuffix(obj.Name(), "Associator") && !strings.HasSuffix(obj.Name(), "JSONCodec") {
			r.addTodo(x.Sel.Pos(), name, fmt.Sprintf(noteNotGenerated, r.groups.moved[obj.Pkg().Path()]))
		}
	}
	if to != obj.Name() {
		r.edits = append(r.edits, edit{start: r.offset(x.Sel.Pos()), end: r.offset(x.Sel.End()), text: to})
		r.uses++
	}
	return written
}
